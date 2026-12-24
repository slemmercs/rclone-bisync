package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

type mockRemoteClient struct {
	copyFileFunc          func(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error)
	copyDirFunc           func(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error)
	deleteFileFunc        func(ctx context.Context, fs, remote string) (bool, error)
	mkdirFunc             func(ctx context.Context, fs, remote string) (bool, error)
	purgeDirFunc          func(ctx context.Context, fs, remote string) (bool, error)
	listRemoteEntriesFunc func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error)
}

func (m *mockRemoteClient) CopyDir(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error) {
	if m.copyDirFunc != nil {
		return m.copyDirFunc(ctx, srcFs, dstFs, excludeRules...)
	}
	return true, nil
}

func (m *mockRemoteClient) CopyFile(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error) {
	if m.copyFileFunc != nil {
		return m.copyFileFunc(ctx, srcFs, srcRemote, dstFs, dstRemote)
	}
	return true, nil
}

func (m *mockRemoteClient) DeleteFile(ctx context.Context, fs, remote string) (bool, error) {
	if m.deleteFileFunc != nil {
		return m.deleteFileFunc(ctx, fs, remote)
	}
	return true, nil
}

func (m *mockRemoteClient) Mkdir(ctx context.Context, fs, remote string) (bool, error) {
	if m.mkdirFunc != nil {
		return m.mkdirFunc(ctx, fs, remote)
	}
	return true, nil
}

func (m *mockRemoteClient) PurgeDir(ctx context.Context, fs, remote string) (bool, error) {
	if m.purgeDirFunc != nil {
		return m.purgeDirFunc(ctx, fs, remote)
	}
	return true, nil
}

func (m *mockRemoteClient) ListRemoteEntries(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
	if m.listRemoteEntriesFunc != nil {
		return m.listRemoteEntriesFunc(ctx, remote, path)
	}
	return nil, nil
}

func TestBackup_CheckFreeDiskSpace(t *testing.T) {
	// Zero bytes should always succeed
	if err := CheckFreeDiskSpace(t.TempDir(), 0); err != nil {
		t.Fatalf("expected nil for 0 bytes required, got %v", err)
	}

	// Normal check on temp dir
	if err := CheckFreeDiskSpace(t.TempDir(), 1024); err != nil {
		t.Fatalf("expected sufficient space for 1KB, got %v", err)
	}

	// Unreasonable disk space (100 Petabytes) should fail
	hugeBytes := int64(100) * 1024 * 1024 * 1024 * 1024 * 1024
	if err := CheckFreeDiskSpace(t.TempDir(), hugeBytes); err == nil {
		t.Fatal("expected error for 100 Petabytes required")
	}
}

func TestBackup_ResolveSafePath(t *testing.T) {
	root := t.TempDir()

	// Valid path
	safe, err := ResolveSafePath(root, "docs/sub/report.pdf")
	if err != nil || safe == "" {
		t.Fatalf("expected valid safe path, got %v, err: %v", safe, err)
	}

	// Path traversal
	if _, err := ResolveSafePath(root, "../secret.txt"); err == nil {
		t.Fatal("expected traversal error for ../secret.txt")
	}
	if _, err := ResolveSafePath(root, "/etc/passwd"); err == nil {
		t.Fatal("expected error for absolute path traversal")
	}

	// Canary protection
	if _, err := ResolveSafePath(root, "RCLONE_TEST_file.txt"); err == nil {
		t.Fatal("expected canary safety violation error")
	}

	// Empty root
	if _, err := ResolveSafePath("", "file.txt"); err == nil {
		t.Fatal("expected error for empty root")
	}
}

func TestBackup_LocalAndRemoteBackup(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "local")
	backupDir := filepath.Join(tmpDir, "backups")
	_ = os.MkdirAll(localRoot, 0755)

	srcFile := filepath.Join(localRoot, "test.txt")
	_ = os.WriteFile(srcFile, []byte("hello backup"), 0644)

	// Local backup
	backupPath, err := LocalBackup(srcFile, backupDir, "sess-1", "test.txt")
	if err != nil {
		t.Fatalf("LocalBackup failed: %v", err)
	}
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("expected backup file %s to exist: %v", backupPath, err)
	}

	// Restore local backup
	restoredPath := filepath.Join(localRoot, "restored.txt")
	if err := RestoreLocalBackup(backupPath, restoredPath); err != nil {
		t.Fatalf("RestoreLocalBackup failed: %v", err)
	}
	data, _ := os.ReadFile(restoredPath)
	if string(data) != "hello backup" {
		t.Fatalf("restored data mismatch: %s", string(data))
	}

	// Non-existent source error
	if _, err := LocalBackup(filepath.Join(localRoot, "missing.txt"), backupDir, "sess-1", "missing.txt"); err == nil {
		t.Fatal("expected error backing up non-existent file")
	}

	// Missing backup restore error
	if err := RestoreLocalBackup(filepath.Join(backupDir, "no-backup.txt"), restoredPath); err == nil {
		t.Fatal("expected error restoring missing backup")
	}

	// Remote backup with mock client
	mock := &mockRemoteClient{
		copyFileFunc: func(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error) {
			if srcRemote != "remote.txt" {
				t.Fatalf("unexpected srcRemote: %s", srcRemote)
			}
			return true, nil
		},
	}

	remoteBackupPath, err := RemoteBackup(context.Background(), mock, "gdrive:", "remote.txt", "sess-1")
	if err != nil {
		t.Fatalf("RemoteBackup failed: %v", err)
	}
	expectedRemote := ".review_backups/sess-1/remote.txt"
	if remoteBackupPath != expectedRemote {
		t.Fatalf("expected %s, got %s", expectedRemote, remoteBackupPath)
	}

	// Nil remote client error
	if _, err := RemoteBackup(context.Background(), nil, "gdrive:", "remote.txt", "sess-1"); err == nil {
		t.Fatal("expected error with nil client")
	}
}

func TestBackup_PruneExpiredBackups(t *testing.T) {
	tmpDir := t.TempDir()
	backupsDir := filepath.Join(tmpDir, "backups")
	oldDir := filepath.Join(backupsDir, "sess-old")
	newDir := filepath.Join(backupsDir, "sess-new")
	_ = os.MkdirAll(oldDir, 0755)
	_ = os.MkdirAll(newDir, 0755)

	oldFile := filepath.Join(oldDir, "old.txt")
	_ = os.WriteFile(oldFile, []byte("old"), 0644)
	// Set old modtime (48 hours ago)
	past := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(oldDir, past, past)

	pruned, err := PruneExpiredBackups(backupsDir, 24*time.Hour)
	if err != nil {
		t.Fatalf("PruneExpiredBackups failed: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned backup dir, got %d", pruned)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("expected oldDir to be removed")
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("expected newDir to be retained")
	}
}

func TestBackup_RestoreLocalBackup_CopyFallback(t *testing.T) {
	tmpDir := t.TempDir()
	backupPath := filepath.Join(tmpDir, "backup.txt")
	_ = os.WriteFile(backupPath, []byte("content to restore"), 0644)

	targetPath := filepath.Join(tmpDir, "target.txt")
	if err := RestoreLocalBackup(backupPath, targetPath); err != nil {
		t.Fatalf("RestoreLocalBackup failed: %v", err)
	}

	data, err := os.ReadFile(targetPath)
	if err != nil || string(data) != "content to restore" {
		t.Fatalf("unexpected content: %s, err: %v", string(data), err)
	}
}

func TestBackup_CrossDeviceCopyFallback(t *testing.T) {
	// If /dev/shm is available, it provides a distinct mount point to test hardlink failure and fallback copy
	shmDir, err := os.MkdirTemp("/dev/shm", "bisync-shm-test")
	if err != nil {
		t.Skip("/dev/shm not available for cross-device copy test")
	}
	defer os.RemoveAll(shmDir)

	tmpDir := t.TempDir()
	srcFile := filepath.Join(tmpDir, "cross_dev_src.txt")
	if err := os.WriteFile(srcFile, []byte("cross device content"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. LocalBackup fallback to copy across devices
	destBackup, err := LocalBackup(srcFile, shmDir, "sess-cross", "file.txt")
	if err != nil {
		t.Fatalf("cross-device LocalBackup failed: %v", err)
	}
	data, err := os.ReadFile(destBackup)
	if err != nil || string(data) != "cross device content" {
		t.Fatalf("cross-device LocalBackup content mismatch: %s, err: %v", string(data), err)
	}

	// 2. RestoreLocalBackup fallback to copy across devices
	restoredFile := filepath.Join(tmpDir, "cross_dev_restored.txt")
	if err := RestoreLocalBackup(destBackup, restoredFile); err != nil {
		t.Fatalf("cross-device RestoreLocalBackup failed: %v", err)
	}
	restoredData, err := os.ReadFile(restoredFile)
	if err != nil || string(restoredData) != "cross device content" {
		t.Fatalf("cross-device RestoreLocalBackup content mismatch: %s, err: %v", string(restoredData), err)
	}

	// 3. copyLocalFile non-existent source error
	if err := copyLocalFile(filepath.Join(tmpDir, "nonexistent.txt"), filepath.Join(tmpDir, "out.txt")); err == nil {
		t.Fatal("expected error copying non-existent file")
	}
}

func TestBackup_PruneExpiredBackups_EdgeCases(t *testing.T) {
	// Empty backups dir or zero TTL
	pruned, err := PruneExpiredBackups("", 10*time.Hour)
	if err != nil || pruned != 0 {
		t.Fatalf("expected 0 for empty dir, got %d, %v", pruned, err)
	}
	pruned, err = PruneExpiredBackups("/tmp", 0)
	if err != nil || pruned != 0 {
		t.Fatalf("expected 0 for 0 TTL, got %d, %v", pruned, err)
	}
	pruned, err = PruneExpiredBackups("/nonexistent/path/for/backups", 10*time.Hour)
	if err != nil || pruned != 0 {
		t.Fatalf("expected 0 for missing path, got %d, %v", pruned, err)
	}
}

func TestBackup_PruneExpiredRemoteBackups(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	expiredTime := now.Add(-48 * time.Hour)
	recentTime := now.Add(-1 * time.Hour)

	t.Run("prunes expired remote sessions and purges parent when empty", func(t *testing.T) {
		purgedPaths := make([]string, 0)
		mock := &mockRemoteClient{
			listRemoteEntriesFunc: func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
				if path == ".review_backups" {
					return []models.RemoteDirEntry{
						{Name: "rev-expired1", IsDir: true, ModTime: expiredTime},
						{Name: "rev-expired2", IsDir: true, ModTime: expiredTime},
					}, nil
				}
				return nil, nil
			},
			purgeDirFunc: func(ctx context.Context, fs, remote string) (bool, error) {
				purgedPaths = append(purgedPaths, remote)
				return true, nil
			},
		}

		pruned, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 24*time.Hour)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pruned != 2 {
			t.Errorf("expected 2 pruned sessions, got %d", pruned)
		}
		// Since both sessions were pruned and none remained, .review_backups should also be purged
		expectedPurges := []string{
			".review_backups/rev-expired1",
			".review_backups/rev-expired2",
			".review_backups",
		}
		if len(purgedPaths) != len(expectedPurges) {
			t.Fatalf("expected purges %v, got %v", expectedPurges, purgedPaths)
		}
		for i, p := range expectedPurges {
			if purgedPaths[i] != p {
				t.Errorf("expected purge[%d]=%s, got %s", i, p, purgedPaths[i])
			}
		}
	})

	t.Run("retains active sessions and does not purge parent", func(t *testing.T) {
		purgedPaths := make([]string, 0)
		mock := &mockRemoteClient{
			listRemoteEntriesFunc: func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
				if path == ".review_backups" {
					return []models.RemoteDirEntry{
						{Name: "rev-expired", IsDir: true, ModTime: expiredTime},
						{Name: "rev-active", IsDir: true, ModTime: recentTime},
					}, nil
				}
				return nil, nil
			},
			purgeDirFunc: func(ctx context.Context, fs, remote string) (bool, error) {
				purgedPaths = append(purgedPaths, remote)
				return true, nil
			},
		}

		pruned, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 24*time.Hour)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pruned != 1 {
			t.Errorf("expected 1 pruned session, got %d", pruned)
		}
		if len(purgedPaths) != 1 || purgedPaths[0] != ".review_backups/rev-expired" {
			t.Errorf("expected only expired session purged, got %v", purgedPaths)
		}
	})

	t.Run("inspects sub-items when directory modtime is zero", func(t *testing.T) {
		purgedPaths := make([]string, 0)
		mock := &mockRemoteClient{
			listRemoteEntriesFunc: func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
				if path == ".review_backups" {
					return []models.RemoteDirEntry{
						{Name: "rev-nodirtime", IsDir: true, ModTime: time.Time{}},
					}, nil
				}
				if path == ".review_backups/rev-nodirtime" {
					return []models.RemoteDirEntry{
						{Name: "file.txt", IsDir: false, ModTime: expiredTime},
					}, nil
				}
				return nil, nil
			},
			purgeDirFunc: func(ctx context.Context, fs, remote string) (bool, error) {
				purgedPaths = append(purgedPaths, remote)
				return true, nil
			},
		}

		pruned, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 24*time.Hour)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pruned != 1 {
			t.Errorf("expected 1 pruned session, got %d", pruned)
		}
	})

	t.Run("skips invalid or traversal session IDs", func(t *testing.T) {
		purgedPaths := make([]string, 0)
		mock := &mockRemoteClient{
			listRemoteEntriesFunc: func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
				if path == ".review_backups" {
					return []models.RemoteDirEntry{
						{Name: "../escaped", IsDir: true, ModTime: expiredTime},
						{Name: "RCLONE_TEST", IsDir: true, ModTime: expiredTime},
						{Name: "valid_id-123", IsDir: true, ModTime: expiredTime},
					}, nil
				}
				return nil, nil
			},
			purgeDirFunc: func(ctx context.Context, fs, remote string) (bool, error) {
				purgedPaths = append(purgedPaths, remote)
				return true, nil
			},
		}

		pruned, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 24*time.Hour)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pruned != 1 {
			t.Errorf("expected exactly 1 valid pruned session, got %d", pruned)
		}
		if len(purgedPaths) != 1 || purgedPaths[0] != ".review_backups/valid_id-123" {
			t.Errorf("expected only valid_id-123 purged, got %v", purgedPaths)
		}
	})

	t.Run("edge cases: nil client, empty remote, zero ttl, listing error", func(t *testing.T) {
		mock := &mockRemoteClient{
			listRemoteEntriesFunc: func(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
				return nil, fmt.Errorf("remote network timeout")
			},
		}

		if p, err := PruneExpiredRemoteBackups(ctx, nil, "gdrive:", 24*time.Hour); err != nil || p != 0 {
			t.Errorf("expected 0, nil for nil client, got %d, %v", p, err)
		}
		if p, err := PruneExpiredRemoteBackups(ctx, mock, "", 24*time.Hour); err != nil || p != 0 {
			t.Errorf("expected 0, nil for empty remote, got %d, %v", p, err)
		}
		if p, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 0); err != nil || p != 0 {
			t.Errorf("expected 0, nil for zero ttl, got %d, %v", p, err)
		}
		if p, err := PruneExpiredRemoteBackups(ctx, mock, "gdrive:", 24*time.Hour); err != nil || p != 0 {
			t.Errorf("expected 0, nil for listing error, got %d, %v", p, err)
		}
	})
}

func TestBackup_DirectoryRecursion(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "source_folder")
	_ = os.MkdirAll(filepath.Join(srcDir, "subfolder"), 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "file1.txt"), []byte("hello 1"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "subfolder", "file2.txt"), []byte("hello 2"), 0644)

	backupDir := filepath.Join(tmpDir, "backups")
	sessionID := "sess-rec-1"

	destPath, err := LocalBackup(srcDir, backupDir, sessionID, "source_folder")
	if err != nil {
		t.Fatalf("LocalBackup directory failed: %v", err)
	}

	// Verify nested files exist in backup
	f1Data, err := os.ReadFile(filepath.Join(destPath, "file1.txt"))
	if err != nil || string(f1Data) != "hello 1" {
		t.Fatalf("expected file1.txt backed up, got: %v", err)
	}
	f2Data, err := os.ReadFile(filepath.Join(destPath, "subfolder", "file2.txt"))
	if err != nil || string(f2Data) != "hello 2" {
		t.Fatalf("expected file2.txt backed up, got: %v", err)
	}

	// Test recursive restore
	restoreTarget := filepath.Join(tmpDir, "restored_folder")
	if err := RestoreLocalBackup(destPath, restoreTarget); err != nil {
		t.Fatalf("RestoreLocalBackup directory failed: %v", err)
	}

	r2Data, err := os.ReadFile(filepath.Join(restoreTarget, "subfolder", "file2.txt"))
	if err != nil || string(r2Data) != "hello 2" {
		t.Fatalf("expected restored file2.txt, got: %v", err)
	}
}

func TestBackup_SymlinkConfinement(t *testing.T) {
	tmpDir := t.TempDir()
	jailRoot := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailRoot, 0755)

	outsideFile := filepath.Join(tmpDir, "outside_secret.txt")
	_ = os.WriteFile(outsideFile, []byte("super secret"), 0600)

	symlinkPath := filepath.Join(jailRoot, "symlink_escape")
	_ = os.Symlink(outsideFile, symlinkPath)

	// ResolveSafePath must reject symlink pointing outside jailRoot
	_, err := ResolveSafePath(jailRoot, "symlink_escape")
	if err == nil {
		t.Fatal("expected symlink escape outside root to be rejected, got nil")
	}
}

func TestBackup_LocalBackup_SymlinkEscape(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "source")
	backupDir := filepath.Join(tmpDir, "backups")
	outsideDir := filepath.Join(tmpDir, "outside")
	_ = os.MkdirAll(srcDir, 0755)
	_ = os.MkdirAll(outsideDir, 0755)

	secretFile := filepath.Join(outsideDir, "secret.txt")
	_ = os.WriteFile(secretFile, []byte("forbidden data"), 0600)

	// Symlink inside srcDir pointing to outsideDir
	symlinkPath := filepath.Join(srcDir, "bad_link")
	_ = os.Symlink(secretFile, symlinkPath)

	_, err := LocalBackup(srcDir, backupDir, "sess-symlink", "source")
	if err == nil {
		t.Fatal("expected LocalBackup to reject directory containing escaping symlink")
	}
}

func TestBackup_RemoteDirectory_BackupAndRestore(t *testing.T) {
	ctx := context.Background()
	var copiedDirSrc, copiedDirDst string
	mock := &mockRemoteClient{
		copyDirFunc: func(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error) {
			copiedDirSrc = srcFs
			copiedDirDst = dstFs
			return true, nil
		},
	}

	backupPath, err := RemoteBackupItem(ctx, mock, "gdrive:", "data/subfolder", "sess-dir-1", true)
	if err != nil {
		t.Fatalf("RemoteBackupItem dir failed: %v", err)
	}
	expectedBackup := ".review_backups/sess-dir-1/data/subfolder"
	if backupPath != expectedBackup {
		t.Fatalf("expected backupPath %s, got %s", expectedBackup, backupPath)
	}
	if copiedDirSrc != "gdrive:data/subfolder" || copiedDirDst != "gdrive:"+expectedBackup {
		t.Fatalf("unexpected copy dir arguments: src=%s, dst=%s", copiedDirSrc, copiedDirDst)
	}

	// Test Restore
	if err := RestoreRemoteBackup(ctx, mock, "gdrive:", expectedBackup, "data/subfolder", true); err != nil {
		t.Fatalf("RestoreRemoteBackup dir failed: %v", err)
	}
	if copiedDirSrc != "gdrive:"+expectedBackup || copiedDirDst != "gdrive:data/subfolder" {
		t.Fatalf("unexpected restore dir arguments: src=%s, dst=%s", copiedDirSrc, copiedDirDst)
	}
}

func TestFormatRemoteFs_Subpaths(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"gdrive", "gdrive:"},
		{"gdrive:", "gdrive:"},
		{"gdrive:bucket/subpath", "gdrive:bucket/subpath"},
		{"myremote:path/to/folder", "myremote:path/to/folder"},
		{"/var/local/dir", "/var/local/dir"},
		{"./relative/dir", "./relative/dir"},
	}
	for _, tc := range cases {
		got := FormatRemoteFs(tc.input)
		if got != tc.expected {
			t.Errorf("FormatRemoteFs(%q) = %q, want %q", tc.input, got, tc.expected)
		}
	}
}

func TestJoinRemoteFs_Conventions(t *testing.T) {
	cases := []struct {
		remoteFs string
		relPath  string
		expected string
	}{
		{"gdrive:", "folder/file.txt", "gdrive:folder/file.txt"},
		{"gdrive:bucket", "folder/file.txt", "gdrive:bucket/folder/file.txt"},
		{"gdrive:bucket/", "folder/file.txt", "gdrive:bucket/folder/file.txt"},
		{"gdrive:", "", "gdrive:"},
		{"gdrive:", ".", "gdrive:"},
		{"/var/tmp", "file.txt", filepath.Join("/var/tmp", "file.txt")},
	}
	for _, tc := range cases {
		got := joinRemoteFs(tc.remoteFs, tc.relPath)
		if got != tc.expected {
			t.Errorf("joinRemoteFs(%q, %q) = %q, want %q", tc.remoteFs, tc.relPath, got, tc.expected)
		}
	}
}

func TestCopyLocalFile(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Missing src returns error
	err := copyLocalFile(filepath.Join(tmpDir, "missing.txt"), filepath.Join(tmpDir, "dst.txt"))
	if err == nil {
		t.Fatal("expected error copying missing file")
	}

	// 2. Normal copy
	src := filepath.Join(tmpDir, "src.txt")
	_ = os.WriteFile(src, []byte("content"), 0644)
	dst := filepath.Join(tmpDir, "sub", "dst.txt")
	if err := copyLocalFile(src, dst); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(dst)
	if string(data) != "content" {
		t.Fatalf("expected 'content', got %s", string(data))
	}
}

func TestBackup_CheckFreeDiskSpace_AndEdgePaths(t *testing.T) {
	// Zero or negative required bytes return nil immediately.
	if err := CheckFreeDiskSpace(t.TempDir(), 0); err != nil {
		t.Fatalf("expected nil for 0 bytes, got %v", err)
	}
	if err := CheckFreeDiskSpace(t.TempDir(), -10); err != nil {
		t.Fatalf("expected nil for negative bytes, got %v", err)
	}
	// Missing nested directory walks up to an existing parent.
	if err := CheckFreeDiskSpace(filepath.Join(t.TempDir(), "a", "b", "c"), 1024); err != nil {
		t.Fatalf("expected nil walking up to existing parent, got %v", err)
	}
	// Empty dir falls back to "/".
	if err := CheckFreeDiskSpace("", 1024); err != nil {
		t.Fatalf("expected nil for empty dir fallback, got %v", err)
	}
	// Absurdly large size triggers insufficient disk space error.
	const exabyte = int64(1 << 60)
	if err := CheckFreeDiskSpace(t.TempDir(), exabyte); err == nil {
		t.Fatal("expected insufficient disk space error for 1 EiB request")
	}

	// ResolveSafePath rejects empty root and dangling symlink escaping root.
	if _, err := ResolveSafePath("", "file.txt"); err == nil {
		t.Fatal("expected error for empty root")
	}
	root := t.TempDir()
	outsideParent := t.TempDir()
	danglingInside := filepath.Join(root, "dangling_inside")
	if err := os.Symlink(filepath.Join(root, "does_not_exist.txt"), danglingInside); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := ResolveSafePath(root, "dangling_inside"); err != nil {
		t.Fatalf("expected dangling symlink within root to pass, got %v", err)
	}
	danglingOutside := filepath.Join(root, "dangling_outside")
	if err := os.Symlink(filepath.Join(outsideParent, "nested", "does_not_exist.txt"), danglingOutside); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := ResolveSafePath(root, "dangling_outside"); err == nil {
		t.Fatal("expected dangling symlink escaping root to be rejected")
	}
	danglingRelEscape := filepath.Join(root, "dangling_rel_escape")
	if err := os.Symlink(filepath.Join("..", "does_not_exist.txt"), danglingRelEscape); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := ResolveSafePath(root, "dangling_rel_escape"); err == nil {
		t.Fatal("expected relative dangling symlink escaping root to be rejected")
	}

	// RestoreLocalBackup rejects missing backup file and escaping symlink in dir.
	if err := RestoreLocalBackup(filepath.Join(root, "missing"), filepath.Join(root, "out")); err == nil {
		t.Fatal("expected error restoring missing backup")
	}
	outsideFile := filepath.Join(outsideParent, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0600)
	badBackupDir := filepath.Join(root, "bad_backup_dir")
	_ = os.MkdirAll(badBackupDir, 0700)
	_ = os.Symlink(outsideFile, filepath.Join(badBackupDir, "escape"))
	if err := RestoreLocalBackup(badBackupDir, filepath.Join(root, "restore_dst")); err == nil {
		t.Fatal("expected RestoreLocalBackup to reject escaping symlink inside directory")
	}

	// LocalBackup rejects invalid session ID and non-existent source.
	if _, err := LocalBackup(outsideFile, root, "../bad", "f.txt"); err == nil {
		t.Fatal("expected error for invalid session ID")
	}
	if _, err := LocalBackup(filepath.Join(root, "nope"), root, "sess-ok", "f.txt"); err == nil {
		t.Fatal("expected error for non-existent source")
	}
}

func TestCopyLocalFile_CrossDeviceFallback(t *testing.T) {
	shmDir, err := os.MkdirTemp("/dev/shm", "bisync-copy-test")
	if err != nil {
		t.Skip("/dev/shm not available")
	}
	defer os.RemoveAll(shmDir)

	src := filepath.Join(t.TempDir(), "src.txt")
	if err := os.WriteFile(src, []byte("fallback copy"), 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(shmDir, "nested", "dst.txt")
	if err := copyLocalFile(src, dst); err != nil {
		t.Fatalf("copyLocalFile cross-device fallback: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "fallback copy" {
		t.Fatalf("unexpected copied content: %q (err=%v)", string(got), err)
	}
}
