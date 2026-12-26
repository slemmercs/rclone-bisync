package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/lock"
)

func TestUTF8SampleAndTruncate(t *testing.T) {
	if !isValidUTF8Sample([]byte("hello ✓"), false) {
		t.Fatal("expected valid UTF-8")
	}
	// Truncated 3-byte euro sign (0xE2 0x82) at end of sample.
	trunc := []byte("ok\xe2\x82")
	if !isValidUTF8Sample(trunc, true) {
		t.Fatal("expected truncated trailing UTF-8 rune to pass when mayBeTruncated=true")
	}
	if isValidUTF8Sample(trunc, false) {
		t.Fatal("expected truncated trailing UTF-8 rune to fail when mayBeTruncated=false")
	}
	if isValidUTF8Sample([]byte{0xff, 0xfe}, true) {
		t.Fatal("expected invalid UTF-8 bytes to fail")
	}
	if got := string(truncateUTF8([]byte("ok\xe2\x82\xac"), 4)); got != "ok" {
		t.Fatalf("expected truncated valid UTF-8 'ok', got %q", got)
	}
}

func TestTelemetryService_GetMCPStatusAndQuotaInvalidate(t *testing.T) {
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "mcp-status.json")

	// Nil config -> offline
	ts := &TelemetryService{}
	if s := ts.GetMCPStatus(); s.Status != "offline" {
		t.Fatalf("expected offline for nil config, got %+v", s)
	}
	ts.InvalidateQuota("gdrive")

	// Missing file -> offline
	ts.Config = &config.Config{MCPStatusFile: statusPath}
	if s := ts.GetMCPStatus(); s.Status != "offline" {
		t.Fatalf("expected offline for missing status file, got %+v", s)
	}

	// Corrupt JSON -> offline
	_ = os.WriteFile(statusPath, []byte("{bad"), 0600)
	if s := ts.GetMCPStatus(); s.Status != "offline" {
		t.Fatalf("expected offline for bad JSON, got %+v", s)
	}

	// Dead PID -> offline and file removed
	_ = os.WriteFile(statusPath, []byte(`{"status":"active","pid":999999}`), 0600)
	if s := ts.GetMCPStatus(); s.Status != "offline" {
		t.Fatalf("expected offline for dead PID, got %+v", s)
	}
	if _, err := os.Stat(statusPath); !os.IsNotExist(err) {
		t.Fatal("expected stale mcp-status.json to be removed")
	}

	// Live PID (self) with empty status defaults to "active"
	_ = os.WriteFile(statusPath, []byte(fmt.Sprintf(`{"pid":%d}`, os.Getpid())), 0600)
	if s := ts.GetMCPStatus(); s.Status != "active" {
		t.Fatalf("expected active for live PID, got %+v", s)
	}

	// IsRemoteSyncActive with nil profile service returns false
	syncSvc := &SyncService{}
	if syncSvc.IsRemoteSyncActive("gdrive") {
		t.Fatal("expected false when profile service is nil")
	}
	lockPath := filepath.Join(dir, "sync.lock")
	lm := lock.NewLockManager(lockPath, 60, false)
	if acquired, err := lm.Acquire(); err != nil || !acquired {
		t.Fatalf("failed to acquire temp lock: acquired=%v err=%v", acquired, err)
	}
	defer lm.Release()
	syncSvc.Config = &config.Config{LockFile: lockPath, RemotePath: "gdrive:docs"}
	if !syncSvc.IsRemoteSyncActive("gdrive:") {
		t.Fatal("expected active sync match for gdrive")
	}
	if syncSvc.IsRemoteSyncActive("dropbox") {
		t.Fatal("expected no match for dropbox")
	}
	if syncSvc.IsRemoteSyncActive("") {
		t.Fatal("expected false for empty remote name")
	}
}

func TestConfigEncryptionService_Resolvers(t *testing.T) {
	t.Setenv("RCLONE_CONFIG", "/tmp/env-rclone.conf")
	t.Setenv("RCLONE_CONFIG_PASS", "")
	svc := NewConfigEncryptionService(&config.Config{}, nil, nil)
	if got := svc.ResolveConfigFile(context.Background()); got != "/tmp/env-rclone.conf" {
		t.Fatalf("expected RCLONE_CONFIG env path, got %q", got)
	}
	t.Setenv("RCLONE_CONFIG", "")
	svc.Config.RcloneCommonArgs = []string{"--config", "/tmp/arg-rclone.conf"}
	if got := svc.ResolveConfigFile(context.Background()); got != "/tmp/arg-rclone.conf" {
		t.Fatalf("expected --config arg path, got %q", got)
	}
	svc.Config.RcloneCommonArgs = []string{"--config=/tmp/eq-rclone.conf"}
	if got := svc.ResolveConfigFile(context.Background()); got != "/tmp/eq-rclone.conf" {
		t.Fatalf("expected --config= arg path, got %q", got)
	}
	svc.Config.RcloneCommonArgs = nil
	if got := svc.ResolveConfigFile(context.Background()); !strings.HasSuffix(got, "rclone.conf") {
		t.Fatalf("expected default rclone.conf path, got %q", got)
	}

	dir := t.TempDir()
	secFile := filepath.Join(dir, "rc-secrets.env")
	_ = os.WriteFile(secFile, []byte("RCLONE_CONFIG_PASS=secret123\n"), 0600)
	svc.Config.SecretsFile = secFile
	if svc.ResolveSecretsFile() != secFile {
		t.Fatal("expected configured secrets file")
	}
	if !svc.HasDaemonPassphrase() {
		t.Fatal("expected HasDaemonPassphrase true from secrets file")
	}
	t.Setenv("RCLONE_CONFIG_PASS", "env-pass")
	if !svc.HasDaemonPassphrase() {
		t.Fatal("expected HasDaemonPassphrase true from env")
	}
}

func TestExplorerService_PreviewLocalEdgeCases(t *testing.T) {
	dir := t.TempDir()
	exp := &ExplorerService{Config: &config.Config{LocalPath: dir}}
	ctx := context.Background()

	// Remote traversal blocked.
	if _, err := exp.PreviewItem(ctx, "gdrive", "../secret"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	// Directory rejected.
	sub := filepath.Join(dir, "sub")
	_ = os.MkdirAll(sub, 0755)
	if _, err := exp.PreviewItem(ctx, "local", "sub", dir); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("expected directory error, got %v", err)
	}
	// Missing file rejected.
	if _, err := exp.PreviewItem(ctx, "local", "missing.txt", dir); err == nil {
		t.Fatal("expected missing file error")
	}
	// PDF classified as binary + isPDF.
	_ = os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("%PDF-1.4\n"), 0600)
	res, err := exp.PreviewItem(ctx, "local", "a.pdf", dir)
	if err != nil || !res.IsPDF || !res.IsBinary {
		t.Fatalf("expected PDF preview flags, got %+v err=%v", res, err)
	}
	// Tiny PNG returns base64 DataURL.
	pngHeader := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	_ = os.WriteFile(filepath.Join(dir, "a.png"), pngHeader, 0600)
	res, err = exp.PreviewItem(ctx, "local", "a.png", dir)
	if err != nil || !strings.HasPrefix(res.DataURL, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URL, got %+v err=%v", res, err)
	}
	// Binary file rejected cleanly.
	_ = os.WriteFile(filepath.Join(dir, "a.bin"), []byte{0x00, 0x01, 0x02, 0x03}, 0600)
	res, err = exp.PreviewItem(ctx, "local", "a.bin", dir)
	if err != nil || !res.IsBinary {
		t.Fatalf("expected binary flag, got %+v err=%v", res, err)
	}
}
