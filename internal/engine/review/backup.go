package review

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"golang.org/x/sys/unix"
)

// RemoteClient defines the minimal interface required for remote cloud file operations.
type RemoteClient interface {
	CopyFile(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error)
	DeleteFile(ctx context.Context, fs, remote string) (bool, error)
	Mkdir(ctx context.Context, fs, remote string) (bool, error)
	PurgeDir(ctx context.Context, fs, remote string) (bool, error)
}

// RemoteListingClient defines operations required to inspect and purge remote backup sessions.
type RemoteListingClient interface {
	RemoteClient
	ListRemoteEntries(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error)
}

const (
	// MinFreeDiskSafetyBuffer is the required reserve disk space (10MB).
	MinFreeDiskSafetyBuffer = 10 * 1024 * 1024
)

// CheckFreeDiskSpace verifies that the filesystem hosting dir has sufficient free space.
func CheckFreeDiskSpace(dir string, requiredBytes int64) error {
	if requiredBytes <= 0 {
		return nil
	}

	targetDir := dir
	for targetDir != "" && targetDir != "/" && targetDir != "." {
		if fi, err := os.Stat(targetDir); err == nil && fi.IsDir() {
			break
		}
		targetDir = filepath.Dir(targetDir)
	}
	if targetDir == "" || targetDir == "." {
		targetDir = "/"
	}

	var stat unix.Statfs_t
	if err := unix.Statfs(targetDir, &stat); err != nil {
		return fmt.Errorf("failed to check filesystem disk space: %w", err)
	}

	if stat.Bsize <= 0 {
		return fmt.Errorf("invalid disk block size reported by filesystem")
	}
	if requiredBytes < 0 {
		requiredBytes = 0
	}
	availableBytes := stat.Bavail * uint64(stat.Bsize)
	needed := uint64(requiredBytes) + MinFreeDiskSafetyBuffer
	if availableBytes < needed {
		return fmt.Errorf("insufficient disk space: need %d bytes (incl 10MB safety margin), available %d bytes", needed, availableBytes)
	}

	return nil
}

// ResolveSafePath confines relPath strictly within root, blocking traversal and canary files.
// It also evaluates symlinks on existing paths to prevent symlink confinement escapes.
func ResolveSafePath(root, relPath string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("root path is empty")
	}
	cleanRel := filepath.Clean(relPath)
	if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return "", fmt.Errorf("path traversal rejected: %q", relPath)
	}

	for _, seg := range strings.Split(cleanRel, string(filepath.Separator)) {
		if seg == ".." {
			return "", fmt.Errorf("path traversal rejected: %q", relPath)
		}
	}

	if strings.Contains(strings.ToUpper(cleanRel), "RCLONE_TEST") {
		return "", fmt.Errorf("safety violation: forbidden modification of canary item %q", relPath)
	}

	cleanRoot := filepath.Clean(root)
	full := filepath.Join(cleanRoot, cleanRel)
	rel, err := filepath.Rel(cleanRoot, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path traversal rejected: %q", relPath)
	}

	// Symlink evaluation check: ensure symlinks along the path do not escape root
	realRoot, rErr := filepath.EvalSymlinks(cleanRoot)
	if rErr == nil {
		realRootPrefix := realRoot + string(filepath.Separator)
		curr := cleanRoot
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" || part == "." {
				continue
			}
			curr = filepath.Join(curr, part)
			fi, lstatErr := os.Lstat(curr)
			if lstatErr == nil {
				if fi.Mode()&os.ModeSymlink != 0 {
					realDest, evalErr := filepath.EvalSymlinks(curr)
					if evalErr == nil {
						if realDest != realRoot && !strings.HasPrefix(realDest, realRootPrefix) {
							return "", fmt.Errorf("symlink traversal escapes root: %q points to %q", relPath, realDest)
						}
					} else {
						// Link target doesn't exist yet; resolve target and check nearest existing ancestor.
						target, linkErr := os.Readlink(curr)
						if linkErr != nil {
							return "", fmt.Errorf("failed to read symlink %q: %w", relPath, linkErr)
						}
						if !filepath.IsAbs(target) {
							target = filepath.Join(filepath.Dir(curr), target)
						}
						target = filepath.Clean(target)
						ancestor := target
						for {
							if realAnc, aErr := filepath.EvalSymlinks(ancestor); aErr == nil {
								relSuffix, sErr := filepath.Rel(ancestor, target)
								if sErr != nil {
									return "", fmt.Errorf("symlink traversal escapes root: %q points to %q", relPath, target)
								}
								resolved := filepath.Clean(filepath.Join(realAnc, relSuffix))
								if resolved != realRoot && !strings.HasPrefix(resolved, realRootPrefix) {
									return "", fmt.Errorf("symlink traversal escapes root: %q points to %q", relPath, resolved)
								}
								break
							}
							next := filepath.Dir(ancestor)
							if next == ancestor {
								return "", fmt.Errorf("symlink traversal escapes root: %q points to %q", relPath, target)
							}
							ancestor = next
						}
					}
				}
			} else {
				// curr doesn't exist yet on disk; break intermediate inspection
				break
			}
		}
	}

	return full, nil
}

func copyLocalFile(src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0700); err != nil {
		return err
	}
	_ = os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
	}

	srcFile, err := os.Open(filepath.Clean(src))
	if err != nil {
		return err
	}
	defer srcFile.Close()

	destFile, err := os.OpenFile(filepath.Clean(dst), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer destFile.Close()

	if _, err := io.Copy(destFile, srcFile); err != nil {
		return err
	}
	_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
	return nil
}

// LocalBackup creates a zero-byte hardlink or fallbacks to a copy under backupDir.
// If srcPath is a directory, it recursively copies directory contents.
func LocalBackup(srcPath, backupDir, sessionID, relPath string) (string, error) {
	if !IsValidSessionID(sessionID) {
		return "", fmt.Errorf("invalid session ID for local backup: %q", sessionID)
	}

	fi, err := os.Stat(srcPath)
	if err != nil {
		return "", fmt.Errorf("cannot backup non-existent file %s: %w", srcPath, err)
	}

	sessionBackupDir := filepath.Join(backupDir, sessionID)
	destPath := filepath.Join(sessionBackupDir, filepath.Clean(relPath))
	destDir := filepath.Dir(destPath)

	if fi.IsDir() {
		if err := os.MkdirAll(destPath, 0700); err != nil {
			return "", fmt.Errorf("failed to create backup directory %s: %w", destPath, err)
		}
		walkErr := filepath.Walk(srcPath, func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil {
				return err
			}
			rel, rErr := filepath.Rel(srcPath, p)
			if rErr != nil || rel == "." {
				return nil
			}
			if info.Mode()&os.ModeSymlink != 0 {
				evalPath, evalErr := filepath.EvalSymlinks(p)
				if evalErr != nil {
					return fmt.Errorf("failed to evaluate symlink %s: %w", p, evalErr)
				}
				realSrc, srcErr := filepath.EvalSymlinks(srcPath)
				if srcErr == nil {
					relDest, relErr := filepath.Rel(realSrc, evalPath)
					if relErr != nil || strings.HasPrefix(relDest, "..") {
						return fmt.Errorf("symlink traversal escapes backup directory: %q points to %q", p, evalPath)
					}
				}
			}
			nestedDest := filepath.Join(destPath, rel)
			if info.IsDir() {
				return os.MkdirAll(nestedDest, 0700)
			}
			return copyLocalFile(p, nestedDest)
		})
		if walkErr != nil {
			return "", fmt.Errorf("failed to recursively backup directory %s: %w", srcPath, walkErr)
		}
		return destPath, nil
	}

	if err := os.MkdirAll(destDir, 0700); err != nil {
		return "", fmt.Errorf("failed to create backup directory %s: %w", destDir, err)
	}

	_ = os.Remove(destPath)

	// Attempt 1: Zero-byte POSIX Hardlink
	if err := os.Link(srcPath, destPath); err == nil {
		return destPath, nil
	}

	// Attempt 2: Fallback copy with disk space safety check
	if err := CheckFreeDiskSpace(destDir, fi.Size()); err != nil {
		return "", fmt.Errorf("backup copy aborted: %w", err)
	}

	// #nosec G304 - srcPath is strictly confined via ResolveSafePath
	srcFile, err := os.Open(filepath.Clean(srcPath))
	if err != nil {
		return "", fmt.Errorf("failed to open source for backup: %w", err)
	}
	defer srcFile.Close()

	// #nosec G304 - destPath is strictly confined via ResolveSafePath
	destFile, err := os.OpenFile(filepath.Clean(destPath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", fmt.Errorf("failed to create backup file: %w", err)
	}
	defer destFile.Close()

	if _, err := io.Copy(destFile, srcFile); err != nil {
		return "", fmt.Errorf("failed to copy data for backup: %w", err)
	}

	return destPath, nil
}

// RestoreLocalBackup restores a local file or directory from its backup copy.
func RestoreLocalBackup(backupPath, targetPath string) error {
	fi, err := os.Stat(backupPath)
	if err != nil {
		return fmt.Errorf("backup file missing: %w", err)
	}

	if fi.IsDir() {
		if err := os.MkdirAll(targetPath, 0750); err != nil {
			return err
		}
		return filepath.Walk(backupPath, func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil {
				return err
			}
			rel, rErr := filepath.Rel(backupPath, p)
			if rErr != nil || rel == "." {
				return nil
			}
			if info.Mode()&os.ModeSymlink != 0 {
				evalPath, evalErr := filepath.EvalSymlinks(p)
				if evalErr != nil {
					return fmt.Errorf("failed to evaluate symlink %s: %w", p, evalErr)
				}
				realBackup, bErr := filepath.EvalSymlinks(backupPath)
				if bErr == nil {
					relDest, relErr := filepath.Rel(realBackup, evalPath)
					if relErr != nil || strings.HasPrefix(relDest, "..") {
						return fmt.Errorf("symlink traversal escapes backup directory: %q points to %q", p, evalPath)
					}
				}
			}
			nestedTarget := filepath.Join(targetPath, rel)
			if info.IsDir() {
				return os.MkdirAll(nestedTarget, 0750)
			}
			return copyLocalFile(p, nestedTarget)
		})
	}

	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0700); err != nil {
		return fmt.Errorf("failed to create target directory: %w", err)
	}

	_ = os.Remove(targetPath)

	// Attempt hardlink first
	if err := os.Link(backupPath, targetPath); err == nil {
		return nil
	}

	// Fallback to copy
	// #nosec G304 - backupPath is strictly confined via ResolveSafePath
	src, err := os.Open(filepath.Clean(backupPath))
	if err != nil {
		return fmt.Errorf("failed to read backup: %w", err)
	}
	defer src.Close()

	// #nosec G304 - targetPath is strictly confined via ResolveSafePath
	dst, err := os.OpenFile(filepath.Clean(targetPath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("failed to create restored target: %w", err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("failed to copy restore bytes: %w", err)
	}

	// Preserve mod time
	_ = os.Chtimes(targetPath, fi.ModTime(), fi.ModTime())
	return nil
}
