package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// MoveItem moves a file or directory between paths/remotes with jail and canary safety.
func (e *ExplorerService) MoveItem(ctx context.Context, req models.MoveRequest, localBase ...string) (models.MoveResponse, error) {
	if hasPathTraversal(req.SrcPath) || hasPathTraversal(req.DstPath) {
		return models.MoveResponse{Status: "error", Error: "Path traversal forbidden"}, nil
	}

	cleanSrcPath := strings.Trim(strings.TrimSpace(req.SrcPath), "/")
	cleanDstPath := strings.Trim(strings.TrimSpace(req.DstPath), "/")

	if hasPathTraversal(cleanSrcPath) || hasPathTraversal(cleanDstPath) {
		return models.MoveResponse{Status: "error", Error: "Path traversal forbidden"}, nil
	}

	if req.SrcRemote == "" && req.Remote != "" {
		req.SrcRemote = req.Remote
	}
	if req.DstRemote == "" {
		if req.Remote != "" {
			req.DstRemote = req.Remote
		} else {
			req.DstRemote = req.SrcRemote
		}
	}

	if cleanSrcPath == "" {
		return models.MoveResponse{Status: "error", Error: "Root directory cannot be moved"}, nil
	}

	// Canary protection
	if filepath.Base(cleanSrcPath) == CanaryFilename || filepath.Base(cleanDstPath) == CanaryFilename {
		return models.MoveResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be moved or overwritten"}, nil
	}

	srcIsLocal := IsLocalRemote(req.SrcRemote)
	dstIsLocal := IsLocalRemote(req.DstRemote)

	if !srcIsLocal && (hasPathTraversal(req.SrcRemote) || hasPathTraversal(req.SrcPath) || strings.HasPrefix(strings.TrimSpace(req.SrcRemote), ":")) {
		return models.MoveResponse{Status: "error", Error: "Path traversal forbidden"}, nil
	}
	if !dstIsLocal && (hasPathTraversal(req.DstRemote) || hasPathTraversal(req.DstPath) || strings.HasPrefix(strings.TrimSpace(req.DstRemote), ":")) {
		return models.MoveResponse{Status: "error", Error: "Path traversal forbidden"}, nil
	}

	canonSrc := strings.TrimSuffix(strings.TrimSpace(req.SrcRemote), ":")
	canonDst := strings.TrimSuffix(strings.TrimSpace(req.DstRemote), ":")
	if (srcIsLocal && dstIsLocal) || strings.EqualFold(canonSrc, canonDst) {
		if cleanSrcPath == cleanDstPath {
			return models.MoveResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
		}
	}

	rawBase := ""
	if len(localBase) > 0 && localBase[0] != "" {
		rawBase = localBase[0]
	} else if e.Config != nil {
		rawBase = e.Config.LocalPath
	}
	if rawBase == "" {
		rawBase = "~/gdrive"
	}

	if req.IsDir && e.Canary != nil {
		hasCanary, err := e.Canary.CheckCanaryInDir(ctx, req.SrcRemote, cleanSrcPath, rawBase)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Canary check failed: %v", err)}, nil
		}
		if hasCanary {
			return models.MoveResponse{Status: "error", Error: "Directory contains canary test file (RCLONE_TEST) and cannot be moved"}, nil
		}
	}

	var srcFs, srcFile string
	var targetSrc string

	if srcIsLocal {
		resolvedSrc, err := ResolveLocalJailPath(rawBase, req.SrcRemote, cleanSrcPath)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		srcRoot, _, normSrc, err := OpenJailedRoot(rawBase, resolvedSrc)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		defer srcRoot.Close()
		if _, err := srcRoot.Stat(normSrc); os.IsNotExist(err) {
			return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Source does not exist: %s", cleanSrcPath)}, nil
		}
		baseSrc, tSrc, ok := isLocalPathJailed(rawBase, resolvedSrc)
		if !ok {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		cleanBaseSrc := filepath.Clean(baseSrc)
		srcPrefix := cleanBaseSrc + string(filepath.Separator)
		if tSrc != cleanBaseSrc && !strings.HasPrefix(tSrc, srcPrefix) {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		targetSrc = tSrc
		if req.IsDir {
			srcFs = targetSrc
		} else {
			srcFs = filepath.Dir(targetSrc)
			srcFile = filepath.Base(targetSrc)
		}
	} else {
		remoteName := strings.TrimRight(req.SrcRemote, ":") + ":"
		if req.IsDir {
			srcFs = fmt.Sprintf("%s%s", remoteName, cleanSrcPath)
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
	return e.executeMove(ctx, req, rawBase, cleanSrcPath, cleanDstPath, srcIsLocal, dstIsLocal, srcFs, srcFile, targetSrc)
}
func (e *ExplorerService) executeMove(ctx context.Context, req models.MoveRequest, rawBase, cleanSrcPath, cleanDstPath string, srcIsLocal, dstIsLocal bool, srcFs, srcFile, targetSrc string) (models.MoveResponse, error) {
	var dstFs, dstFile, targetDst, cleanBaseDst string
	if dstIsLocal {
		resolvedDst, err := ResolveLocalJailPath(rawBase, req.DstRemote, cleanDstPath)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		dstRoot, _, normDst, err := OpenJailedRoot(rawBase, resolvedDst)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		defer dstRoot.Close()

		baseDst, tDst, ok := isLocalPathJailed(rawBase, resolvedDst)
		if !ok {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		cleanBaseDst = filepath.Clean(baseDst)
		dstPrefix := cleanBaseDst + string(filepath.Separator)
		if tDst != cleanBaseDst && !strings.HasPrefix(tDst, dstPrefix) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		targetDst = tDst
		if req.IsDir {
			dstFs = targetDst
		} else {
			fi, err := dstRoot.Stat(normDst)
			if (err == nil && fi.IsDir()) || strings.HasSuffix(req.DstPath, "/") {
				targetDst = filepath.Join(targetDst, srcFile)
				dstFs = filepath.Dir(targetDst)
				dstFile = filepath.Base(targetDst)
			} else {
				dstFs = filepath.Dir(targetDst)
				dstFile = filepath.Base(targetDst)
				if dstFile == "" || dstFile == "." {
					dstFile = srcFile
					targetDst = filepath.Join(targetDst, srcFile)
				}
			}
		}

		targetDst = filepath.Clean(targetDst)
		relDst, err := filepath.Rel(cleanBaseDst, targetDst)
		if err != nil || strings.HasPrefix(relDst, "..") || filepath.IsAbs(relDst) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		if targetDst != cleanBaseDst && !strings.HasPrefix(targetDst, dstPrefix) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		targetDst = filepath.Join(cleanBaseDst, relDst)
	} else {
		remoteName := strings.TrimRight(req.DstRemote, ":") + ":"
		if req.IsDir {
			dstFs = fmt.Sprintf("%s%s", remoteName, cleanDstPath)
		} else {
			if cleanDstPath == "" {
				dstFs = remoteName
				dstFile = srcFile
			} else if strings.HasSuffix(req.DstPath, "/") {
				dstFs = fmt.Sprintf("%s%s", remoteName, cleanDstPath)
				dstFile = srcFile
			} else {
				parentDir := filepath.Dir(cleanDstPath)
				dstFile = filepath.Base(cleanDstPath)
				if dstFile == "" || dstFile == "." || dstFile == "/" {
					dstFile = srcFile
				}
				if parentDir == "." || parentDir == "/" || parentDir == "" {
					dstFs = remoteName
				} else {
					dstFs = fmt.Sprintf("%s%s", remoteName, parentDir)
				}
			}
		}
	}

	canonSrc := strings.TrimSuffix(strings.TrimSpace(req.SrcRemote), ":")
	canonDst := strings.TrimSuffix(strings.TrimSpace(req.DstRemote), ":")
	if (srcIsLocal && dstIsLocal) || strings.EqualFold(canonSrc, canonDst) {
		if req.IsDir {
			if srcFs == dstFs {
				return models.MoveResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
			}
		} else {
			srcFull := fmt.Sprintf("%s/%s", strings.TrimRight(srcFs, "/"), srcFile)
			dstFull := fmt.Sprintf("%s/%s", strings.TrimRight(dstFs, "/"), dstFile)
			if srcFull == dstFull {
				return models.MoveResponse{Status: "error", Error: "Source and destination paths are identical"}, nil
			}
		}
	}

	if srcIsLocal && dstIsLocal {
		baseSrc, _, ok := isLocalPathJailed(rawBase, cleanSrcPath)
		if !ok {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		cleanBaseSrc := filepath.Clean(baseSrc)
		srcPrefix := cleanBaseSrc + string(filepath.Separator)
		relSrc, err := filepath.Rel(cleanBaseSrc, targetSrc)
		if err != nil || strings.HasPrefix(relSrc, "..") || filepath.IsAbs(relSrc) {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}
		cleanTargetSrc := filepath.Join(cleanBaseSrc, relSrc)
		if !strings.HasPrefix(cleanTargetSrc, srcPrefix) {
			return models.MoveResponse{Status: "error", Error: "Source path traversal forbidden"}, nil
		}

		dstDir := filepath.Clean(filepath.Dir(targetDst))
		relDir, err := filepath.Rel(cleanBaseDst, dstDir)
		if err != nil || strings.HasPrefix(relDir, "..") || filepath.IsAbs(relDir) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		cleanDstDir := filepath.Join(cleanBaseDst, relDir)
		dstPrefix := cleanBaseDst + string(filepath.Separator)
		if cleanDstDir != cleanBaseDst && !strings.HasPrefix(cleanDstDir, dstPrefix) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}

		relFinalDst, err := filepath.Rel(cleanBaseDst, targetDst)
		if err != nil || strings.HasPrefix(relFinalDst, "..") || filepath.IsAbs(relFinalDst) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}
		cleanTargetDst := filepath.Join(cleanBaseDst, relFinalDst)
		if cleanTargetDst == cleanBaseDst || !strings.HasPrefix(cleanTargetDst, dstPrefix) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}

		if hasPathTraversal(cleanDstDir) || hasPathTraversal(cleanTargetDst) || hasPathTraversal(cleanTargetSrc) {
			return models.MoveResponse{Status: "error", Error: "Destination path traversal forbidden"}, nil
		}

		dstRoot, err := os.OpenRoot(cleanBaseDst)
		if err != nil {
			return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Failed to open safe destination root: %v", err)}, nil
		}
		defer dstRoot.Close()

		normRelDir := filepath.ToSlash(relDir)
		if normRelDir != "." && normRelDir != "" && normRelDir != "/" {
			if err := dstRoot.MkdirAll(normRelDir, 0750); err != nil {
				return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Failed to prepare destination: %v", err)}, nil
			}
		}

		normSrc := filepath.ToSlash(relSrc)
		normFinalDst := filepath.ToSlash(relFinalDst)
		renameErr := error(nil)
		if cleanBaseSrc == cleanBaseDst {
			renameErr = dstRoot.Rename(normSrc, normFinalDst)
		} else {
			renameErr = os.Rename(cleanTargetSrc, cleanTargetDst)
		}
		if renameErr != nil {
			if e.Client != nil {
				if req.IsDir {
					if err := e.Client.MoveDir(ctx, srcFs, dstFs); err != nil {
						return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Move directory failed: %v", err)}, nil
					}
				} else {
					if err := e.Client.MoveFile(ctx, srcFs, srcFile, dstFs, dstFile); err != nil {
						return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Move file failed: %v", err)}, nil
					}
				}
			} else {
				return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Failed to move: %v", renameErr)}, nil
			}
		}
		return models.MoveResponse{
			Status: "success",
			Msg:    fmt.Sprintf("Moved %s to %s", cleanSrcPath, cleanDstPath),
			Src:    cleanSrcPath,
			Dst:    cleanDstPath,
		}, nil
	}

	if e.Client == nil {
		return models.MoveResponse{Status: "error", Error: "client not configured"}, nil
	}
	if req.IsDir {
		if err := e.Client.MoveDir(ctx, srcFs, dstFs); err != nil {
			return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Move directory failed: %v", err)}, nil
		}
		return models.MoveResponse{Status: "success", Msg: fmt.Sprintf("Moved directory from %s to %s", cleanSrcPath, cleanDstPath), Src: srcFs, Dst: dstFs}, nil
	}
	if err := e.Client.MoveFile(ctx, srcFs, srcFile, dstFs, dstFile); err != nil {
		return models.MoveResponse{Status: "error", Error: fmt.Sprintf("Move file failed: %v", err)}, nil
	}
	return models.MoveResponse{Status: "success", Msg: fmt.Sprintf("Moved %s to %s", srcFile, dstFile), Src: fmt.Sprintf("%s/%s", srcFs, srcFile), Dst: fmt.Sprintf("%s/%s", dstFs, dstFile)}, nil
}
