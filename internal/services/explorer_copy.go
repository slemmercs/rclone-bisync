package services

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func mergeCanaryExcludeRules(rules []string) []string {
	hasDirect, hasGlob := false, false
	for _, r := range rules {
		if r == CanaryFilename {
			hasDirect = true
		}
		if r == "**/"+CanaryFilename {
			hasGlob = true
		}
	}
	out := make([]string, len(rules), len(rules)+2)
	copy(out, rules)
	if !hasDirect {
		out = append(out, CanaryFilename)
	}
	if !hasGlob {
		out = append(out, "**/"+CanaryFilename)
	}
	return out
}

func copyLocalDirRecursive(srcDir, dstDir string) error {
	cleanSrc := filepath.Clean(srcDir)
	cleanDst := filepath.Clean(dstDir)
	return filepath.Walk(cleanSrc, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.Name() == CanaryFilename {
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(cleanSrc, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return err
		}
		if rel == "." {
			safeDst := filepath.Join(filepath.Dir(cleanDst), filepath.Base(cleanDst))
			return os.MkdirAll(safeDst, 0750)
		}
		safeTarget := filepath.Join(cleanDst, rel)
		targetRel, err := filepath.Rel(cleanDst, safeTarget)
		if err != nil || strings.HasPrefix(targetRel, "..") {
			return fmt.Errorf("target path escapes destination directory")
		}
		safeTarget = filepath.Join(cleanDst, targetRel)
		if fi.IsDir() {
			return os.MkdirAll(safeTarget, 0750)
		}
		safeSrc := filepath.Join(cleanSrc, rel)
		return copyLocalFile(safeSrc, safeTarget)
	})
}

func copyLocalFile(src, dst string) error {
	cleanSrc := filepath.Clean(src)
	cleanDst := filepath.Clean(dst)

	srcBase := filepath.Dir(cleanSrc)
	relSrc, err := filepath.Rel(srcBase, cleanSrc)
	if err != nil || strings.HasPrefix(relSrc, "..") {
		return fmt.Errorf("source path traversal forbidden")
	}
	safeSrc := filepath.Join(srcBase, relSrc)

	// #nosec G304 - internal caller within jailed path
	sf, err := os.Open(safeSrc)
	if err != nil {
		return err
	}
	defer sf.Close()

	dstDir := filepath.Dir(cleanDst)
	cleanDstDir := filepath.Clean(dstDir)
	relDstDir, err := filepath.Rel(filepath.Dir(cleanDstDir), cleanDstDir)
	if err != nil || strings.HasPrefix(relDstDir, "..") {
		return fmt.Errorf("destination path traversal forbidden")
	}
	safeDstDir := filepath.Join(filepath.Dir(cleanDstDir), relDstDir)

	if err := os.MkdirAll(safeDstDir, 0750); err != nil {
		return err
	}

	relDst, err := filepath.Rel(safeDstDir, cleanDst)
	if err != nil || strings.HasPrefix(relDst, "..") {
		return fmt.Errorf("destination path traversal forbidden")
	}
	safeDst := filepath.Join(safeDstDir, relDst)

	// #nosec G304 - internal caller within jailed path
	df, err := os.OpenFile(safeDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer df.Close()
	if _, err := io.Copy(df, sf); err != nil {
		return err
	}
	return nil
}

// CopyItem transfers a file or directory with path jail enforcement.
func (e *ExplorerService) CopyItem(ctx context.Context, srcRemote, srcPath, dstRemote, dstPath string, isDir bool, localBase ...string) (models.CopyResponse, error) {
	base := ""
	if len(localBase) > 0 {
		base = localBase[0]
	}
	return e.CopyItemWithOptions(ctx, srcRemote, srcPath, dstRemote, dstPath, isDir, base, nil)
}

// CopyItemWithOptions transfers a file or directory with path jail enforcement and optional exclude filter rules.
func (e *ExplorerService) CopyItemWithOptions(ctx context.Context, srcRemote, srcPath, dstRemote, dstPath string, isDir bool, localBase string, excludeRules []string) (models.CopyResponse, error) {
	cleanSrcPath := strings.Trim(strings.TrimSpace(srcPath), "/")
	cleanDstPath := strings.Trim(strings.TrimSpace(dstPath), "/")

	if !isDir {
		if cleanSrcPath == CanaryFilename || filepath.Base(cleanSrcPath) == CanaryFilename ||
			cleanDstPath == CanaryFilename || filepath.Base(cleanDstPath) == CanaryFilename {
			return models.CopyResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be copied or overwritten"}, nil
		}
	} else {
		excludeRules = mergeCanaryExcludeRules(excludeRules)
	}
	srcIsLocal := strings.ToLower(strings.TrimSpace(srcRemote)) == "local" || strings.TrimSpace(srcRemote) == ""
	dstIsLocal := strings.ToLower(strings.TrimSpace(dstRemote)) == "local" || strings.TrimSpace(dstRemote) == ""

	canonSrc := strings.TrimSuffix(strings.TrimSpace(srcRemote), ":")
	canonDst := strings.TrimSuffix(strings.TrimSpace(dstRemote), ":")
	if (srcIsLocal && dstIsLocal) || strings.EqualFold(canonSrc, canonDst) {
		if cleanSrcPath == cleanDstPath {
			return models.CopyResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
		}
	}

	rawBase := localBase
	if rawBase == "" && e.Config != nil {
		rawBase = e.Config.LocalPath
	}
	if rawBase == "" {
		rawBase = "~/gdrive"
	}

	var srcFs, srcFile, dstFs, dstFile string
	var cleanBaseSrc, cleanBaseDst string

	if srcIsLocal {
		baseSrc, targetSrc, ok := isLocalPathJailed(rawBase, cleanSrcPath)
		if !ok {
			return models.CopyResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		cleanBaseSrc = filepath.Clean(baseSrc)
		relSrc, err := filepath.Rel(cleanBaseSrc, targetSrc)
		if err != nil || strings.HasPrefix(relSrc, "..") {
			return models.CopyResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		safeTargetSrc := filepath.Join(cleanBaseSrc, relSrc)
		srcPrefix := cleanBaseSrc + string(filepath.Separator)
		if safeTargetSrc != cleanBaseSrc && !strings.HasPrefix(safeTargetSrc, srcPrefix) {
			return models.CopyResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}

		if _, err := os.Stat(safeTargetSrc); os.IsNotExist(err) {
			return models.CopyResponse{Status: "error", Error: fmt.Sprintf("Source does not exist: %s", cleanSrcPath)}, nil
		}

		if isDir {
			srcFs = safeTargetSrc
			srcFile = ""
		} else {
			srcFs = filepath.Dir(safeTargetSrc)
			srcFile = filepath.Base(safeTargetSrc)
		}
	} else {
		remoteName := strings.TrimRight(srcRemote, ":") + ":"
		if isDir {
			if cleanSrcPath != "" {
				srcFs = fmt.Sprintf("%s%s", remoteName, cleanSrcPath)
			} else {
				srcFs = remoteName
			}
			srcFile = ""
		} else {
			parentDir := filepath.Dir(cleanSrcPath)
			if parentDir == "." || parentDir == "/" {
				srcFs = remoteName
			} else {
				srcFs = fmt.Sprintf("%s%s", remoteName, parentDir)
			}
			srcFile = filepath.Base(cleanSrcPath)
		}
	}

	if dstIsLocal {
		targetDstPath := cleanDstPath
		if isDir && cleanSrcPath != "" {
			srcDirName := filepath.Base(cleanSrcPath)
			if filepath.Base(cleanDstPath) != srcDirName {
				targetDstPath = filepath.Join(cleanDstPath, srcDirName)
			}
		}

		baseDst, targetDst, ok := isLocalPathJailed(rawBase, targetDstPath)
		if !ok {
			return models.CopyResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		cleanBaseDst = filepath.Clean(baseDst)
		relDst, err := filepath.Rel(cleanBaseDst, targetDst)
		if err != nil || strings.HasPrefix(relDst, "..") {
			return models.CopyResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		safeTargetDst := filepath.Join(cleanBaseDst, relDst)
		dstPrefix := cleanBaseDst + string(filepath.Separator)
		if safeTargetDst != cleanBaseDst && !strings.HasPrefix(safeTargetDst, dstPrefix) {
			return models.CopyResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}

		if isDir {
			dstFs = safeTargetDst
			dstFile = ""
		} else {
			fi, err := os.Stat(safeTargetDst)
			if (err == nil && fi.IsDir()) || strings.HasSuffix(dstPath, "/") {
				dstFs = safeTargetDst
				dstFile = srcFile
			} else {
				dstFs = filepath.Dir(safeTargetDst)
				dstFile = filepath.Base(safeTargetDst)
				if dstFile == "" || dstFile == "." {
					dstFile = srcFile
				}
			}
		}
	} else {
		remoteName := strings.TrimRight(dstRemote, ":") + ":"
		if isDir {
			targetDst := cleanDstPath
			if cleanSrcPath != "" {
				srcDirName := filepath.Base(cleanSrcPath)
				if filepath.Base(cleanDstPath) != srcDirName {
					if cleanDstPath != "" {
						targetDst = fmt.Sprintf("%s/%s", cleanDstPath, srcDirName)
					} else {
						targetDst = srcDirName
					}
				}
			}
			if targetDst != "" {
				dstFs = fmt.Sprintf("%s%s", remoteName, targetDst)
			} else {
				dstFs = remoteName
			}
			dstFile = ""
		} else {
			dstFs = remoteName
			if cleanDstPath != "" {
				dstFs = fmt.Sprintf("%s%s", remoteName, cleanDstPath)
			}
			dstFile = srcFile
		}
	}

	if !isDir && (srcFile == CanaryFilename || dstFile == CanaryFilename) {
		return models.CopyResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be copied or overwritten"}, nil
	}

	if (srcIsLocal && dstIsLocal) || strings.EqualFold(canonSrc, canonDst) {
		if isDir {
			if srcFs == dstFs {
				return models.CopyResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
			}
		} else {
			if fmt.Sprintf("%s/%s", strings.TrimRight(srcFs, "/"), srcFile) == fmt.Sprintf("%s/%s", strings.TrimRight(dstFs, "/"), dstFile) {
				return models.CopyResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
			}
		}
	}

	if srcIsLocal && dstIsLocal && e.Client == nil {
		if isDir {
			relSrcDir, err := filepath.Rel(cleanBaseSrc, srcFs)
			if err != nil || strings.HasPrefix(relSrcDir, "..") {
				return models.CopyResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
			}
			safeSrcFs := filepath.Join(cleanBaseSrc, relSrcDir)
			relDstDir, err := filepath.Rel(cleanBaseDst, dstFs)
			if err != nil || strings.HasPrefix(relDstDir, "..") {
				return models.CopyResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
			}
			safeDstFs := filepath.Join(cleanBaseDst, relDstDir)
			if err := copyLocalDirRecursive(safeSrcFs, safeDstFs); err != nil {
				return models.CopyResponse{Status: "error", Error: fmt.Sprintf("copy dir failed: %v", err)}, nil
			}
			return models.CopyResponse{Status: "success", Src: safeSrcFs, Dst: safeDstFs}, nil
		}
		srcJoined := filepath.Join(srcFs, srcFile)
		relSrcJoined, err := filepath.Rel(cleanBaseSrc, srcJoined)
		if err != nil || strings.HasPrefix(relSrcJoined, "..") {
			return models.CopyResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		safeSrcJoined := filepath.Join(cleanBaseSrc, relSrcJoined)
		dstJoined := filepath.Join(dstFs, dstFile)
		relDstJoined, err := filepath.Rel(cleanBaseDst, dstJoined)
		if err != nil || strings.HasPrefix(relDstJoined, "..") {
			return models.CopyResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		safeDstJoined := filepath.Join(cleanBaseDst, relDstJoined)
		if err := copyLocalFile(safeSrcJoined, safeDstJoined); err != nil {
			return models.CopyResponse{Status: "error", Error: fmt.Sprintf("copy file failed: %v", err)}, nil
		}
		return models.CopyResponse{Status: "success", Src: fmt.Sprintf("%s/%s", srcFs, srcFile), Dst: fmt.Sprintf("%s/%s", dstFs, dstFile)}, nil
	}

	if e.Client == nil {
		return models.CopyResponse{Status: "error", Error: "client not configured"}, nil
	}

	if isDir {
		ok, err := e.Client.CopyDir(ctx, srcFs, dstFs, excludeRules)
		if err != nil || !ok {
			return models.CopyResponse{Status: "error", Error: fmt.Sprintf("copy dir failed: %v", err)}, nil
		}
		return models.CopyResponse{Status: "success", Src: srcFs, Dst: dstFs}, nil
	}

	ok, err := e.Client.CopyFile(ctx, srcFs, srcFile, dstFs, dstFile)
	if err != nil || !ok {
		return models.CopyResponse{Status: "error", Error: fmt.Sprintf("copy file failed: %v", err)}, nil
	}
	return models.CopyResponse{Status: "success", Src: fmt.Sprintf("%s/%s", srcFs, srcFile), Dst: fmt.Sprintf("%s/%s", dstFs, dstFile)}, nil
}
