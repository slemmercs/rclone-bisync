package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/lock"
	"github.com/slemmercs/rclone-bisync/internal/engine"
)

func TestSyncRunner_LowDiskAbortsBeforeLock(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "sync.lock")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected RC call %s when disk preflight should abort before lock", r.URL.Path)
	}))
	defer srv.Close()

	cfg := &config.Config{
		BaseDir:        dir,
		LocalPath:      dir,
		RemotePath:     "gdrive:docs",
		LockFile:       lockPath,
		LogFile:        filepath.Join(dir, "bisync.log"),
		MinFreeSpaceGB: 1e9, // impossibly large threshold to guarantee failure
	}
	r := NewSyncRunnerWithDeps(cfg, client.NewRcloneClient(srv.URL, "", ""), nil, nil)
	r.LockMgr = lock.NewLockManager(lockPath, 60, false)

	ok, err := r.RunWithError(context.Background(), false, false, false, "test", "run-low-disk", true)
	if ok || err == nil || !strings.Contains(err.Error(), "insufficient disk space") {
		t.Fatalf("expected insufficient disk space error, got ok=%v err=%v", ok, err)
	}
	if r.FSM == nil || r.FSM.Current() != engine.StateAborted {
		t.Fatalf("expected FSM ABORTED, got %v", r.FSM)
	}
	if _, statErr := os.Stat(lockPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected lock file not created before disk preflight failure, statErr=%v", statErr)
	}
}

func TestSyncRunner_RemoteProbeAuthFailure(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operations/about", "/operations/list":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_grant: token expired"}`))
		default:
			t.Fatalf("unexpected RC call %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		BaseDir:              dir,
		LocalPath:            dir,
		RemotePath:           "gdrive:docs",
		LockFile:             filepath.Join(dir, "sync.lock"),
		LogFile:              filepath.Join(dir, "bisync.log"),
		PreflightRemoteProbe: true,
	}
	r := NewSyncRunnerWithDeps(cfg, client.NewRcloneClient(srv.URL, "", ""), nil, nil)

	ok, err := r.RunWithError(context.Background(), false, false, false, "test", "run-auth-fail", true)
	if ok || err == nil || !strings.Contains(err.Error(), "reconnect in Storage Remotes") {
		t.Fatalf("expected OAuth guidance error, got ok=%v err=%v", ok, err)
	}
	if r.FSM == nil || r.FSM.Current() != engine.StateAborted {
		t.Fatalf("expected FSM ABORTED, got %v", r.FSM)
	}
}
