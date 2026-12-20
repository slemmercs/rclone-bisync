package integration

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/compiler"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/server"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

// TestSecurity_BUG1_ConfirmResyncPayloadInjectionRejected tests that untrusted HTTP callers
// cannot bypass the confirmation token gate by injecting "confirm_resync": true.
func TestSecurity_BUG1_ConfirmResyncPayloadInjectionRejected(t *testing.T) {
	tmpDir := t.TempDir()
	profFile := filepath.Join(tmpDir, "profiles.json")
	histFile := filepath.Join(tmpDir, "profiles_history.json")

	store, err := profiles.NewStore(profFile, histFile)
	if err != nil {
		t.Fatalf("failed to create profile store: %v", err)
	}

	executor := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		return nil
	}

	// Create test profile in store
	testProf := &profiles.Profile{
		ID:         "prof-test",
		Name:       "Test Profile",
		Remote:     "gdrive",
		RemotePath: "docs",
		LocalPath:  tmpDir,
		Schedule:   "manual",
		Enabled:    true,
	}
	if err := store.Create(testProf, "test setup"); err != nil {
		t.Fatalf("failed to create test profile: %v", err)
	}

	sched := profiles.NewScheduler(store, executor)
	_ = sched.Start(context.Background())
	t.Cleanup(func() {
		sched.Stop()
	})
	profSvc := profiles.NewService(store, nil, sched)
	profSvc.SetTicketManager(security.NewTicketManager(15 * time.Minute))

	cfg := &config.Config{
		BaseDir:             tmpDir,
		ProfilesFile:        profFile,
		ProfilesHistoryFile: histFile,
	}
	syncSvc := services.NewSyncService(cfg, nil)
	srv := server.NewServer(cfg, syncSvc, embed.FS{})
	srv.ProfileService = profSvc

	// 1. Untrusted payload injecting "confirm_resync": true is rejected immediately by schema unmarshaling
	maliciousPayload := map[string]interface{}{
		"resync":         true,
		"confirm_resync": true,
	}
	body, _ := json.Marshal(maliciousPayload)

	req, _ := http.NewRequest("POST", "/api/profiles/prof-test/sync", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	req.Host = "localhost:5572"

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for injected confirm_resync field, got status %d (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "confirm_resync") {
		t.Errorf("expected error message referencing unknown field confirm_resync, got: %s", rec.Body.String())
	}

	// 2. Resync requested without confirmation token is strictly gated and downgraded to preview
	unconfirmedPayload := map[string]interface{}{
		"resync": true,
	}
	bodyUnconfirmed, _ := json.Marshal(unconfirmedPayload)

	req2, _ := http.NewRequest("POST", "/api/profiles/prof-test/sync", bytes.NewBuffer(bodyUnconfirmed))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Dashboard-Request", "1")
	req2.Host = "localhost:5572"

	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)

	var gateResp map[string]interface{}
	if err := json.Unmarshal(rec2.Body.Bytes(), &gateResp); err != nil {
		t.Fatalf("failed to decode gate response: %v", err)
	}
	if gateResp["status"] != "resync_preview_required" {
		t.Fatalf("expected status 'resync_preview_required' for unconfirmed resync, got status: %v (body: %s)", gateResp["status"], rec2.Body.String())
	}
	if msg, ok := gateResp["msg"].(string); !ok || !strings.Contains(msg, "requires prior baseline review") {
		t.Errorf("expected msg mentioning baseline review, got: %v", gateResp["msg"])
	}
}

// TestSecurity_BUG6_HostHeaderDNSRebindingRejected tests that arbitrary external host headers
// are rejected by the Host validation middleware, preventing DNS rebinding.
func TestSecurity_BUG6_HostHeaderDNSRebindingRejected(t *testing.T) {
	cfg := &config.Config{}
	syncSvc := services.NewSyncService(cfg, nil)
	srv := server.NewServer(cfg, syncSvc, embed.FS{})

	disallowedHosts := []string{
		"attacker.com",
		"evil.com:5572",
		"example.com",
		"sub.example.com:8080",
		"8.8.8.8",
		"93.184.216.34:5572",
	}

	for _, host := range disallowedHosts {
		req, _ := http.NewRequest("GET", "/api/health", nil)
		req.Host = host

		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden for disallowed host %q, got status %d", host, rec.Code)
		}
	}
}

// TestSecurity_BUG2_ExplorerRemoteJailEscapeRejected tests that all Explorer operations
// reject local filesystem path traversal via the 'remote' parameter.
func TestSecurity_BUG2_ExplorerRemoteJailEscapeRejected(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)
	_ = os.WriteFile(filepath.Join(jailDir, "safe.txt"), []byte("safe content"), 0644)

	cfg := &config.Config{LocalPath: jailDir}
	expSvc := services.NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	traversalRemotes := []string{
		"/etc",
		"../../../etc",
		"~/.ssh",
		"C:\\Windows",
		"\\Windows",
	}

	// 1. BrowsePath
	for _, remote := range traversalRemotes {
		res := expSvc.BrowsePath(ctx, remote, "")
		if res.Error != "Directory traversal forbidden" {
			t.Errorf("expected 'Directory traversal forbidden' for BrowsePath with remote %q, got: %s", remote, res.Error)
		}
	}

	// 2. DownloadStream
	for _, remote := range traversalRemotes {
		_, _, _, err := expSvc.DownloadStream(ctx, remote, "passwd")
		if err == nil || !strings.Contains(err.Error(), "access denied") {
			t.Errorf("expected access denied error for DownloadStream with remote %q, got: %v", remote, err)
		}
	}

	// 3. PreviewItem
	for _, remote := range traversalRemotes {
		_, err := expSvc.PreviewItem(ctx, remote, "passwd")
		if err == nil || !strings.Contains(err.Error(), "access denied") {
			t.Errorf("expected access denied error for PreviewItem with remote %q, got: %v", remote, err)
		}
	}

	// 4. DeleteItem
	for _, remote := range traversalRemotes {
		delResp, _ := expSvc.DeleteItem(ctx, remote, "hosts", false)
		if delResp.Status != "error" || !strings.Contains(delResp.Error, "forbidden") {
			t.Errorf("expected forbidden error for DeleteItem with remote %q, got: %+v", remote, delResp)
		}
	}

	// 5. MakeDir
	for _, remote := range traversalRemotes {
		mkResp, _ := expSvc.MakeDir(ctx, models.MkdirRequest{Remote: remote, Path: "newdir"})
		if mkResp.Status != "error" || !strings.Contains(mkResp.Error, "Path traversal") {
			t.Errorf("expected path traversal error for MakeDir with remote %q, got: %+v", remote, mkResp)
		}
	}
}

// TestSecurity_BUG3_CompilerInjectionAndFiltersTraversalRejected tests that compiler input
// sanitization blocks connection string breakout and filters file traversal.
func TestSecurity_BUG3_CompilerInjectionAndFiltersTraversalRejected(t *testing.T) {
	// 1. Backend option breakout injection attempts
	maliciousOptions := [][]string{
		{"--onedrive-chunk-size", "10M\"breakout"},
		{"--onedrive-chunk-size", "10M:attacker_path"},
		{"--onedrive-chunk-size", "10M\rinjection"},
		{"--onedrive-chunk-size", "10M\ninjection"},
		{"--s3-storage-class", "GLACIER:custom"},
	}

	for _, args := range maliciousOptions {
		res, err := compiler.CompileFlagsToParams(args)
		if err == nil || res.Valid {
			t.Errorf("expected CompileFlagsToParams to reject malicious option %v, got valid: %v", args, res.Valid)
		}
	}

	// 2. Filters-file path traversal
	tmpDir := t.TempDir()
	traversalFilterArgs := []string{"--filters-file", "../../etc/filters.txt"}
	_, err := compiler.CompileBisyncPayload(traversalFilterArgs, tmpDir, "gdrive:", false, false, false)
	if err == nil {
		t.Fatal("expected CompileBisyncPayload to reject filters-file path traversal, got nil")
	}
	if !strings.Contains(err.Error(), "path traversal forbidden") {
		t.Fatalf("expected 'path traversal forbidden', got: %v", err)
	}
}

// TestSecurity_BUG4_LogRedactionSafetyTicketAndSecrets tests that confirmation tickets,
// OAuth secrets, and credentials are wiped from log outputs.
func TestSecurity_BUG4_LogRedactionSafetyTicketAndSecrets(t *testing.T) {
	secretString := security.RedactedString

	testMessages := []struct {
		input       string
		sensitive   string
		shouldExist bool
	}{
		{
			input:       "Zero-Delta verified: Paths are identical. Issued 15m resync token e4f1b2c3d4e5f6a7b8c9d0e1f2a3b4c5 for review",
			sensitive:   "e4f1b2c3d4e5f6a7b8c9d0e1f2a3b4c5",
			shouldExist: false,
		},
		{
			input:       `{"profile": "prod", "confirmation_token": "a1b2c3d4e5f60718293a4b5c6d7e8f90", "action": "resync"}`,
			sensitive:   "a1b2c3d4e5f60718293a4b5c6d7e8f90",
			shouldExist: false,
		},
		{
			input:       "Connecting to http://admin:superSecretPass123@127.0.0.1:5572/core/version",
			sensitive:   "superSecretPass123",
			shouldExist: false,
		},
		{
			input:       "OAuth2 callback received with token ya29.a0AfH6SMB_secretaccess1234567890abcdef",
			sensitive:   "ya29.a0AfH6SMB_secretaccess1234567890abcdef",
			shouldExist: false,
		},
	}

	for _, tc := range testMessages {
		redacted := logger.RedactString(tc.input)
		if strings.Contains(redacted, tc.sensitive) {
			t.Errorf("sensitive value %q leaked in redacted output: %s", tc.sensitive, redacted)
		}
		if !strings.Contains(redacted, secretString) {
			t.Errorf("expected placeholder %q in redacted output: %s", secretString, redacted)
		}
	}
}
