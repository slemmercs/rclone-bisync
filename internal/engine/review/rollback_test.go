package review

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestRollbackSession_NilChecks(t *testing.T) {
	if err := RollbackSession(context.Background(), nil, &ResolutionExecutor{}); err == nil {
		t.Fatal("expected error for nil session")
	}
	sess := &models.ReviewSession{}
	if err := RollbackSession(context.Background(), sess, nil); err == nil {
		t.Fatal("expected error for nil executor")
	}
}

func TestRollbackSession_LocalBackupRestore(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "local")
	backupDir := filepath.Join(tmpDir, "backups")
	walPath := filepath.Join(tmpDir, "review.wal")
	_ = os.MkdirAll(localRoot, 0755)
	_ = os.MkdirAll(backupDir, 0755)

	backupFile := filepath.Join(backupDir, "doc.txt.bak")
	_ = os.WriteFile(backupFile, []byte("backup-content"), 0644)

	destFile := filepath.Join(localRoot, "doc.txt")

	sess := &models.ReviewSession{
		ID:     "sess-local-rb",
		Status: models.ReviewStatusApplying,
		Actions: []models.ResolutionAction{
			{
				ID:         "act-1",
				ItemPath:   "doc.txt",
				Status:     "completed",
				BackupPath: backupFile,
			},
		},
	}

	exec := NewResolutionExecutor(localRoot, "gdrive", backupDir, walPath, nil)
	if err := RollbackSession(context.Background(), sess, exec); err != nil {
		t.Fatalf("unexpected rollback error: %v", err)
	}

	if sess.Status != models.ReviewStatusReviewing {
		t.Errorf("expected session status %s, got %s", models.ReviewStatusReviewing, sess.Status)
	}
	if sess.Actions[0].Status != "rolled_back" {
		t.Errorf("expected action status rolled_back, got %s", sess.Actions[0].Status)
	}

	data, err := os.ReadFile(destFile)
	if err != nil || string(data) != "backup-content" {
		t.Fatalf("expected restored content, got: %s (err: %v)", string(data), err)
	}

	// Missing backup error case
	sessMissing := &models.ReviewSession{
		ID:     "sess-missing",
		Status: models.ReviewStatusApplying,
		Actions: []models.ResolutionAction{
			{
				ID:         "act-missing",
				ItemPath:   "missing.txt",
				Status:     "completed",
				BackupPath: filepath.Join(backupDir, "nonexistent.bak"),
			},
		},
	}
	if err := RollbackSession(context.Background(), sessMissing, exec); err == nil {
		t.Fatal("expected error when local backup is missing")
	}
}

func TestRollbackSession_RemoteBackupRestore(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "local")
	backupDir := filepath.Join(tmpDir, "backups")
	_ = os.MkdirAll(localRoot, 0755)

	remoteCopyCalled := false
	mock := &mockRemoteClient{
		copyFileFunc: func(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error) {
			remoteCopyCalled = true
			return true, nil
		},
	}

	sess := &models.ReviewSession{
		ID:     "sess-remote-rb",
		Status: models.ReviewStatusApplying,
		Actions: []models.ResolutionAction{
			{
				ID:         "act-rem",
				ItemPath:   "remote-file.txt",
				Status:     "completed",
				BackupPath: ".review_backups/2026/remote-file.txt",
			},
		},
	}

	exec := NewResolutionExecutor(localRoot, "gdrive", backupDir, "", mock)
	if err := RollbackSession(context.Background(), sess, exec); err != nil {
		t.Fatalf("unexpected rollback error: %v", err)
	}
	if !remoteCopyCalled {
		t.Fatal("expected remote copyFile to be called during rollback")
	}
	if sess.Actions[0].Status != "rolled_back" {
		t.Errorf("expected rolled_back status, got %s", sess.Actions[0].Status)
	}
}

func TestRollbackSession_RestoreItemLocalAndRemote(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "local")
	backupDir := filepath.Join(tmpDir, "backups")
	_ = os.MkdirAll(localRoot, 0755)

	// Create local restored file and directory
	localRestored := filepath.Join(localRoot, "restored.txt")
	_ = os.WriteFile(localRestored, []byte("data"), 0644)
	localDirRestored := filepath.Join(localRoot, "restored_dir")
	_ = os.MkdirAll(localDirRestored, 0755)

	var deletedRemoteFile, purgedRemoteDir string
	mock := &mockRemoteClient{
		deleteFileFunc: func(ctx context.Context, fs, remote string) (bool, error) {
			deletedRemoteFile = remote
			return true, nil
		},
		purgeDirFunc: func(ctx context.Context, fs, remote string) (bool, error) {
			purgedRemoteDir = remote
			return true, nil
		},
	}

	sess := &models.ReviewSession{
		ID:     "sess-restore-item",
		Status: models.ReviewStatusApplying,
		Actions: []models.ResolutionAction{
			{
				ID:         "act-del-file",
				Type:       models.DecisionRestoreItem,
				ItemPath:   "restored.txt",
				TargetSide: models.SideLocal,
				Status:     "completed",
			},
			{
				ID:         "act-del-dir",
				Type:       models.DecisionRestoreItem,
				ItemPath:   "restored_dir",
				TargetSide: models.SideLocal,
				IsDir:      true,
				Status:     "completed",
			},
			{
				ID:         "act-rem-file",
				Type:       models.DecisionRestoreItem,
				ItemPath:   "rem_restored.txt",
				TargetSide: models.SideRemote,
				Status:     "completed",
			},
			{
				ID:         "act-rem-dir",
				Type:       models.DecisionRestoreItem,
				ItemPath:   "rem_dir",
				TargetSide: models.SideRemote,
				IsDir:      true,
				Status:     "completed",
			},
		},
	}

	exec := NewResolutionExecutor(localRoot, "gdrive", backupDir, "", mock)
	if err := RollbackSession(context.Background(), sess, exec); err != nil {
		t.Fatalf("unexpected rollback error: %v", err)
	}

	if _, err := os.Stat(localRestored); !os.IsNotExist(err) {
		t.Errorf("expected local restored file to be deleted")
	}
	if _, err := os.Stat(localDirRestored); !os.IsNotExist(err) {
		t.Errorf("expected local restored dir to be deleted")
	}
	if deletedRemoteFile != "rem_restored.txt" {
		t.Errorf("expected rem_restored.txt to be deleted remotely, got %q", deletedRemoteFile)
	}
	if purgedRemoteDir != "rem_dir" {
		t.Errorf("expected rem_dir to be purged remotely, got %q", purgedRemoteDir)
	}
}

func TestRollbackSession_KeepBothConflict(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "local")
	backupDir := filepath.Join(tmpDir, "backups")
	_ = os.MkdirAll(localRoot, 0755)

	var remoteDeleted string
	mock := &mockRemoteClient{
		deleteFileFunc: func(ctx context.Context, fs, remote string) (bool, error) {
			remoteDeleted = remote
			return true, nil
		},
	}

	sess := &models.ReviewSession{
		ID:     "sess-keepboth",
		Status: models.ReviewStatusApplying,
		Actions: []models.ResolutionAction{
			{
				ID:       "act-keepboth",
				Type:     models.DecisionKeepBoth,
				ItemPath: "folder/file.txt",
				Status:   "completed",
			},
		},
	}

	exec := NewResolutionExecutor(localRoot, "gdrive", backupDir, "", mock)
	if err := RollbackSession(context.Background(), sess, exec); err != nil {
		t.Fatalf("unexpected rollback error: %v", err)
	}

	expectedDeleted := "folder/file.remote-conflict.txt"
	if remoteDeleted != expectedDeleted {
		t.Errorf("expected conflict copy %q to be deleted, got %q", expectedDeleted, remoteDeleted)
	}
}
