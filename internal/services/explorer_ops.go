package services

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// MaxUploadFileSize defines the hard 64 MB ceiling for a single streamed file upload.
const MaxUploadFileSize int64 = 64 * 1024 * 1024

// DeleteItem removes a file or directory, safeguarding RCLONE_TEST canary and enforcing path jail.
func (e *ExplorerService) DeleteItem(ctx context.Context, remote, path string, isDir bool, localBase ...string) (models.DeleteResponse, error) {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	if cleanPath == "" {
		return models.DeleteResponse{Status: "error", Error: "Root directory cannot be deleted"}, nil
	}

	// Canary protection
	if filepath.Base(cleanPath) == "RCLONE_TEST" {
		return models.DeleteResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be deleted"}, nil
	}

	remoteClean := strings.TrimSpace(remote)
	isLocal := strings.ToLower(remoteClean) == "local" || remoteClean == ""

	if isLocal {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if e.Config != nil {
			rawBase = e.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}

		root, _, normRel, err := OpenJailedRoot(rawBase, cleanPath)
		if err != nil {
			return models.DeleteResponse{Status: "error", Error: "Path traversal or root deletion forbidden"}, nil
		}
		defer root.Close()

		if normRel == "" || normRel == "." {
			return models.DeleteResponse{Status: "error", Error: "Path traversal or root deletion forbidden"}, nil
		}

		if _, err := root.Stat(normRel); err != nil {
			if os.IsNotExist(err) {
				return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Target does not exist: %s", cleanPath)}, nil
			}
			return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Failed to access local item: %v", err)}, nil
		}

		if isDir {
			// Recursive canary protection: refuse to delete directory containing RCLONE_TEST
			if e.Canary != nil {
				hasCanary, cErr := e.Canary.CheckCanaryInDir(ctx, remoteClean, cleanPath, rawBase)
				if cErr != nil {
					return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Canary check failed: %v", cErr)}, nil
				}
				if hasCanary {
					return models.DeleteResponse{Status: "error", Error: "Directory contains canary test file (RCLONE_TEST) and cannot be deleted"}, nil
				}
			} else {
				canaryBlocked := false
				_ = fs.WalkDir(root.FS(), normRel, func(p string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !d.IsDir() && d.Name() == CanaryFilename {
						canaryBlocked = true
						return fs.SkipAll
					}
					return nil
				})
				if canaryBlocked {
					return models.DeleteResponse{Status: "error", Error: "Directory contains canary test file (RCLONE_TEST) and cannot be deleted"}, nil
				}
			}

			if err := root.RemoveAll(normRel); err != nil {
				return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Failed to delete local directory: %v", err)}, nil
			}
		} else {
			if err := root.Remove(normRel); err != nil {
				return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Failed to delete local file: %v", err)}, nil
			}
		}

		return models.DeleteResponse{
			Status: "success",
			Msg:    fmt.Sprintf("Deleted %s", cleanPath),
			Remote: "local",
			Path:   cleanPath,
		}, nil
	}

	if e.Client == nil {
		return models.DeleteResponse{Status: "error", Error: "client not configured"}, nil
	}

	remoteName := strings.TrimRight(remoteClean, ":") + ":"
	if isDir {
		if e.Canary != nil {
			hasCanary, err := e.Canary.CheckCanaryInDir(ctx, remoteClean, cleanPath)
			if err != nil {
				return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Canary check failed: %v", err)}, nil
			}
			if hasCanary {
				return models.DeleteResponse{Status: "error", Error: "Directory contains canary test file (RCLONE_TEST) and cannot be deleted"}, nil
			}
		}
		ok, err := e.Client.PurgeDir(ctx, remoteName, cleanPath)
		if err != nil || !ok {
			return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Purge failed: %v", err)}, nil
		}
		return models.DeleteResponse{Status: "success", Fs: remoteName, Remote: cleanPath, Path: cleanPath}, nil
	}

	ok, err := e.Client.DeleteFile(ctx, remoteName, cleanPath)
	if err != nil || !ok {
		return models.DeleteResponse{Status: "error", Error: fmt.Sprintf("Delete file failed: %v", err)}, nil
	}
	return models.DeleteResponse{Status: "success", Fs: remoteName, Remote: cleanPath, Path: cleanPath}, nil
}

// UploadFile saves a streamed file to the specified remote directory, enforcing path jails and canary protection.
func (e *ExplorerService) UploadFile(ctx context.Context, remote, dirPath, fileName string, reader io.Reader, size int64, localBase ...string) (models.UploadResponse, error) {
	cleanDirPath := strings.Trim(strings.TrimSpace(dirPath), "/")
	cleanFileName := filepath.Base(strings.TrimSpace(fileName))

	if cleanFileName == "" || cleanFileName == "." || cleanFileName == ".." || hasPathTraversal(fileName) || strings.Contains(fileName, "/") || strings.Contains(fileName, "\\") {
		return models.UploadResponse{Status: "error", Error: "Invalid filename or path traversal detected"}, nil
	}

	if cleanFileName == CanaryFilename {
		return models.UploadResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be uploaded or overwritten"}, nil
	}

	if size > MaxUploadFileSize {
		return models.UploadResponse{Status: "error", Error: "Upload exceeds maximum allowed file size of 64MB"}, nil
	}

	remoteClean := strings.TrimSpace(remote)
	isLocal := strings.ToLower(remoteClean) == "local" || remoteClean == ""

	if isLocal {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if e.Config != nil {
			rawBase = e.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}

		baseDir, targetDir, ok := isLocalPathJailed(rawBase, cleanDirPath)
		if !ok {
			return models.UploadResponse{Status: "error", Error: "Directory traversal forbidden"}, nil
		}
		cleanBase := filepath.Clean(baseDir)
		basePrefix := cleanBase + string(filepath.Separator)
		if targetDir != cleanBase && !strings.HasPrefix(targetDir, basePrefix) {
			return models.UploadResponse{Status: "error", Error: "Directory traversal forbidden"}, nil
		}

		destRel := cleanFileName
		if cleanDirPath != "" {
			destRel = filepath.Join(cleanDirPath, cleanFileName)
		}
		_, _, fileSafe := isLocalPathJailed(rawBase, destRel)
		if !fileSafe {
			return models.UploadResponse{Status: "error", Error: "Directory traversal forbidden"}, nil
		}

		fi, err := os.Stat(targetDir)
		if err != nil || !fi.IsDir() {
			return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Target directory does not exist: %s", cleanDirPath)}, nil
		}

		destPath := filepath.Join(targetDir, cleanFileName)
		if lfi, lErr := os.Lstat(destPath); lErr == nil {
			if lfi.IsDir() || lfi.Mode()&os.ModeSymlink != 0 {
				return models.UploadResponse{Status: "error", Error: "Cannot overwrite directory or symlink"}, nil
			}
		}

		tmpFile, err := os.CreateTemp(targetDir, fmt.Sprintf(".upload-%d-*.tmp", os.Getpid()))
		if err != nil {
			return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to create temporary file: %v", err)}, nil
		}
		tmpPath := tmpFile.Name()
		defer func() {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}()

		written, err := io.Copy(tmpFile, io.LimitReader(reader, MaxUploadFileSize+1))
		if err != nil {
			return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to write uploaded content: %v", err)}, nil
		}
		_ = tmpFile.Close()
		if written > MaxUploadFileSize {
			return models.UploadResponse{Status: "error", Error: "Upload exceeds maximum allowed file size of 64MB"}, nil
		}

		if err := os.Chmod(tmpPath, 0600); err != nil {
			return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to set file permissions: %v", err)}, nil
		}

		if err := os.Rename(tmpPath, destPath); err != nil {
			return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to commit uploaded file: %v", err)}, nil
		}

		relPath := cleanFileName
		if cleanDirPath != "" {
			relPath = fmt.Sprintf("%s/%s", cleanDirPath, cleanFileName)
		}

		return models.UploadResponse{
			Status: "success",
			Msg:    fmt.Sprintf("Uploaded %s", cleanFileName),
			Remote: "local",
			Path:   relPath,
			Size:   written,
		}, nil
	}

	// Remote destination
	if hasPathTraversal(cleanDirPath) {
		return models.UploadResponse{Status: "error", Error: "Invalid directory path or path traversal detected"}, nil
	}
	if e.Client == nil {
		return models.UploadResponse{Status: "error", Error: "client not configured"}, nil
	}

	tmpDir, err := os.MkdirTemp("", "rclone-upload-*")
	if err != nil {
		return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to create temporary staging directory: %v", err)}, nil
	}
	defer os.RemoveAll(tmpDir)

	tmpFilePath := filepath.Join(tmpDir, cleanFileName)
	// #nosec G304 - staged file created in isolated temporary directory
	tmpFile, err := os.OpenFile(tmpFilePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to create staged upload file: %v", err)}, nil
	}
	written, err := io.Copy(tmpFile, io.LimitReader(reader, MaxUploadFileSize+1))
	_ = tmpFile.Close()
	if err != nil {
		return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Failed to write staged content: %v", err)}, nil
	}
	if written > MaxUploadFileSize {
		return models.UploadResponse{Status: "error", Error: "Upload exceeds maximum allowed file size of 64MB"}, nil
	}

	remoteName := strings.TrimRight(remoteClean, ":") + ":"
	var dstFs string
	if cleanDirPath != "" {
		dstFs = fmt.Sprintf("%s%s", remoteName, cleanDirPath)
	} else {
		dstFs = remoteName
	}

	ok, err := e.Client.CopyFile(ctx, tmpDir, cleanFileName, dstFs, cleanFileName)
	if err != nil || !ok {
		return models.UploadResponse{Status: "error", Error: fmt.Sprintf("Remote upload failed: %v", err)}, nil
	}

	relPath := cleanFileName
	if cleanDirPath != "" {
		relPath = fmt.Sprintf("%s/%s", cleanDirPath, cleanFileName)
	}

	return models.UploadResponse{
		Status: "success",
		Msg:    fmt.Sprintf("Uploaded %s", cleanFileName),
		Remote: remoteClean,
		Path:   relPath,
		Size:   written,
	}, nil
}
