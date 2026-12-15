package review

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// RemoteDirCopier defines an optional interface for recursive remote directory copying.
type RemoteDirCopier interface {
	CopyDir(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error)
}

// FormatRemoteFs formats a remote identifier or local path into a valid rclone fs string.
// Local absolute or relative paths are preserved without a trailing colon.
// Remote identifiers are given a trailing colon (e.g., "gdrive:").
func FormatRemoteFs(remote string) string {
	clean := strings.TrimSpace(remote)
	if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, ".") {
		return strings.TrimSuffix(clean, ":")
	}
	if !strings.Contains(clean, ":") {
		return clean + ":"
	}
	return clean
}

func joinRemoteFs(remoteFs, path string) string {
	cleanPath := strings.Trim(filepath.ToSlash(filepath.Clean(path)), "/")
	if cleanPath == "" || cleanPath == "." {
		return remoteFs
	}
	if strings.Contains(remoteFs, ":") {
		if strings.HasSuffix(remoteFs, ":") || strings.HasSuffix(remoteFs, "/") {
			return remoteFs + cleanPath
		}
		return remoteFs + "/" + cleanPath
	}
	return filepath.Join(remoteFs, cleanPath)
}

// RemoteBackupItem initiates a cloud server-side copy for backup of a file or directory.
func RemoteBackupItem(ctx context.Context, client RemoteClient, remoteName, remotePath, sessionID string, isDir bool) (string, error) {
	if client == nil {
		return "", fmt.Errorf("remote client is nil")
	}
	if !IsValidSessionID(sessionID) {
		return "", fmt.Errorf("invalid session ID for remote backup: %q", sessionID)
	}

	remoteFs := FormatRemoteFs(remoteName)
	backupRemotePath := fmt.Sprintf(".review_backups/%s/%s", sessionID, filepath.Clean(remotePath))

	if isDir {
		if dirCopier, ok := client.(RemoteDirCopier); ok {
			srcFs := joinRemoteFs(remoteFs, remotePath)
			dstFs := joinRemoteFs(remoteFs, backupRemotePath)
			ok, err := dirCopier.CopyDir(ctx, srcFs, dstFs)
			if err != nil || !ok {
				return "", fmt.Errorf("server-side remote directory backup failed: %w", err)
			}
			return backupRemotePath, nil
		}
		return "", fmt.Errorf("remote directory backup not supported: client does not implement RemoteDirCopier")
	}

	ok, err := client.CopyFile(ctx, remoteFs, remotePath, remoteFs, backupRemotePath)
	if err != nil || !ok {
		return "", fmt.Errorf("server-side remote backup failed: %w", err)
	}

	return backupRemotePath, nil
}

// RemoteBackup initiates a cloud server-side copy for backup with zero local bandwidth.
func RemoteBackup(ctx context.Context, client RemoteClient, remoteName, remotePath, sessionID string) (string, error) {
	return RemoteBackupItem(ctx, client, remoteName, remotePath, sessionID, false)
}

// RestoreRemoteBackup restores a remote file or directory from its backup copy.
func RestoreRemoteBackup(ctx context.Context, client RemoteClient, remoteName, backupRemotePath, targetRemotePath string, isDir bool) error {
	if client == nil {
		return fmt.Errorf("remote client is nil")
	}
	remoteFs := FormatRemoteFs(remoteName)
	if isDir {
		if dirCopier, ok := client.(RemoteDirCopier); ok {
			srcFs := joinRemoteFs(remoteFs, backupRemotePath)
			dstFs := joinRemoteFs(remoteFs, targetRemotePath)
			ok, err := dirCopier.CopyDir(ctx, srcFs, dstFs)
			if err != nil || !ok {
				return fmt.Errorf("failed restoring remote directory backup %s: %w", backupRemotePath, err)
			}
			return nil
		}
		return fmt.Errorf("remote directory restore not supported: client does not implement RemoteDirCopier")
	}

	ok, err := client.CopyFile(ctx, remoteFs, backupRemotePath, remoteFs, targetRemotePath)
	if err != nil || !ok {
		return fmt.Errorf("failed restoring remote backup %s: %w", backupRemotePath, err)
	}
	return nil
}
