package integration

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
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

// TestSecurity_SECP1_01_ColonPrefixedBackendJailEscape tests that colon-prefixed on-the-fly backends
// (e.g. :local:/etc, :local:, :s3:) are rejected across Explorer operations.
func TestSecurity_SECP1_01_ColonPrefixedBackendJailEscape(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)
	_ = os.WriteFile(filepath.Join(jailDir, "file.txt"), []byte("data"), 0644)

	cfg := &config.Config{LocalPath: jailDir}
	expSvc := services.NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	colonRemotes := []string{
		":local:/etc",
		":local:",
		":s3:/bucket",
		":drive:/root",
	}

	for _, remote := range colonRemotes {
		res := expSvc.BrowsePath(ctx, remote, "")
		if res.Error == "" || (!strings.Contains(res.Error, "forbidden") && !strings.Contains(res.Error, "invalid")) {
			t.Errorf("expected error for BrowsePath with colon remote %q, got: %+v", remote, res)
		}

		_, _, _, err := expSvc.DownloadStream(ctx, remote, "passwd")
		if err == nil {
			t.Errorf("expected error for DownloadStream with colon remote %q", remote)
		}

		_, err = expSvc.PreviewItem(ctx, remote, "passwd")
		if err == nil {
			t.Errorf("expected error for PreviewItem with colon remote %q", remote)
		}

		delRes, _ := expSvc.DeleteItem(ctx, remote, "file.txt", false)
		if delRes.Status != "error" {
			t.Errorf("expected error for DeleteItem with colon remote %q, got: %+v", delRes.Status, delRes)
		}

		mkRes, _ := expSvc.MakeDir(ctx, models.MkdirRequest{Remote: remote, Path: "sub"})
		if mkRes.Status != "error" {
			t.Errorf("expected error for MakeDir with colon remote %q, got: %+v", mkRes.Status, mkRes)
		}
	}
}

// TestSecurity_SECP1_02_URLEncodedPathTraversal tests that URL-encoded traversal sequences
// (%2e%2e, %2f, %252e%252e) in remote and path parameters are decoded and blocked.
func TestSecurity_SECP1_02_URLEncodedPathTraversal(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)

	cfg := &config.Config{LocalPath: jailDir}
	expSvc := services.NewExplorerService(cfg, nil, nil)
	ctx := context.Background()

	encodedTraversals := []struct {
		remote string
		path   string
	}{
		{"local", "%2e%2e%2f%2e%2e%2fetc"},
		{"local", "..%2f..%2fetc"},
		{"local", "%2e%2e/etc/passwd"},
		{"%2e%2e%2fetc", ""},
		{"local:", "%252e%252e%252f"},
	}

	for _, tc := range encodedTraversals {
		bRes := expSvc.BrowsePath(ctx, tc.remote, tc.path)
		if bRes.Error == "" || (!strings.Contains(bRes.Error, "forbidden") && !strings.Contains(bRes.Error, "traversal")) {
			t.Errorf("expected traversal error for BrowsePath with %q / %q, got: %s", tc.remote, tc.path, bRes.Error)
		}

		_, err := expSvc.PreviewItem(ctx, tc.remote, tc.path)
		if err == nil {
			t.Errorf("expected error for PreviewItem with %q / %q", tc.remote, tc.path)
		}
	}
}

// TestSecurity_SECP1_03_CanaryProtectionGuards tests that canary test file RCLONE_TEST
// cannot be deleted through API endpoints.
func TestSecurity_SECP1_03_CanaryProtectionGuards(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)
	canaryPath := filepath.Join(jailDir, "RCLONE_TEST")
	_ = os.WriteFile(canaryPath, []byte("CANARY_TOKEN"), 0644)

	cfg := &config.Config{LocalPath: jailDir}
	expSvc := services.NewExplorerService(cfg, nil, nil)
	srv := server.NewServer(cfg, nil, embed.FS{})
	srv.ExplorerService = expSvc

	delBody, _ := json.Marshal(models.DeleteRequest{
		Remote: "local",
		Path:   "RCLONE_TEST",
		IsDir:  false,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/browse/delete", bytes.NewReader(delBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	req.Host = "localhost:5572"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	var delResp models.DeleteResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &delResp)
	if delResp.Status != "error" || !strings.Contains(delResp.Error, "RCLONE_TEST") {
		t.Fatalf("expected error protecting RCLONE_TEST canary from deletion, got: %+v", delResp)
	}

	if _, err := os.Stat(canaryPath); os.IsNotExist(err) {
		t.Fatal("canary file RCLONE_TEST was deleted despite protection guard")
	}
}

// TestSecurity_SECP2_01_DestructiveEndpointsConfirmationRequired tests that destructive endpoints
// strictly require confirmation tokens and fail closed on unconfirmed initial requests.
func TestSecurity_SECP2_01_DestructiveEndpointsConfirmationRequired(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)
	testFile := filepath.Join(jailDir, "file.txt")
	_ = os.WriteFile(testFile, []byte("content"), 0644)

	cfg := &config.Config{LocalPath: jailDir, BaseDir: tmpDir}
	srv := server.NewServer(cfg, nil, embed.FS{})
	srv.ExplorerService = services.NewExplorerService(cfg, nil, nil)
	dbPath := filepath.Join(tmpDir, "audit.db")
	db, err := audit.OpenDB(dbPath)
	if err != nil {
		t.Fatalf("failed to open test audit db: %v", err)
	}
	auditSvc := services.NewAuditService(db, nil)
	srv.AuditService = auditSvc

	// 1. /api/browse/delete without confirmation token -> returns confirmation_required and does NOT delete
	delBody, _ := json.Marshal(models.DeleteRequest{
		Remote: "local",
		Path:   "file.txt",
		IsDir:  false,
	})
	reqDel := httptest.NewRequest(http.MethodPost, "/api/browse/delete", bytes.NewReader(delBody))
	reqDel.Header.Set("Content-Type", "application/json")
	reqDel.Header.Set("X-Dashboard-Request", "1")
	reqDel.Host = "localhost:5572"
	recDel := httptest.NewRecorder()
	srv.ServeHTTP(recDel, reqDel)

	var delResp models.DeleteResponse
	_ = json.Unmarshal(recDel.Body.Bytes(), &delResp)
	if delResp.Status != "confirmation_required" || delResp.TicketID == "" {
		t.Fatalf("expected confirmation_required with ticket_id for delete, got: %+v", delResp)
	}
	if _, err := os.Stat(testFile); os.IsNotExist(err) {
		t.Fatal("file was deleted on unconfirmed initial request")
	}

	// 2. /api/remotes/dedupe with mutating mode without confirmation -> returns confirmation_required
	dedupeBody, _ := json.Marshal(models.DedupeRequest{
		Remote: "local",
		Path:   "",
		Mode:   "oldest",
	})
	reqDedupe := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", bytes.NewReader(dedupeBody))
	reqDedupe.Header.Set("Content-Type", "application/json")
	reqDedupe.Header.Set("X-Dashboard-Request", "1")
	reqDedupe.Host = "localhost:5572"
	recDedupe := httptest.NewRecorder()
	srv.ServeHTTP(recDedupe, reqDedupe)

	var dedupeResp models.DedupeResponse
	_ = json.Unmarshal(recDedupe.Body.Bytes(), &dedupeResp)
	if dedupeResp.Status != "confirmation_required" || dedupeResp.TicketID == "" {
		t.Fatalf("expected confirmation_required with ticket_id for dedupe, got: %+v", dedupeResp)
	}

	// 3. /api/audit/reset without confirmation -> returns confirmation_required
	reqReset := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	reqReset.Header.Set("X-Dashboard-Request", "1")
	reqReset.Host = "localhost:5572"
	recReset := httptest.NewRecorder()
	srv.ServeHTTP(recReset, reqReset)

	var resetResp map[string]any
	_ = json.Unmarshal(recReset.Body.Bytes(), &resetResp)
	if resetResp["status"] != "confirmation_required" || resetResp["ticket_id"] == nil {
		t.Fatalf("expected confirmation_required with ticket_id for audit reset, got: %+v", resetResp)
	}

	// 4. DELETE /api/remotes/test_remote without confirmation -> returns confirmation_required
	srv.RemoteWizardService = services.NewRemoteWizardService(cfg, nil, nil, nil, nil)
	reqRemoteDel := httptest.NewRequest(http.MethodDelete, "/api/remotes/test_remote", nil)
	reqRemoteDel.Header.Set("X-Dashboard-Request", "1")
	reqRemoteDel.Host = "localhost:5572"
	recRemoteDel := httptest.NewRecorder()
	srv.ServeHTTP(recRemoteDel, reqRemoteDel)

	var remoteDelResp map[string]any
	_ = json.Unmarshal(recRemoteDel.Body.Bytes(), &remoteDelResp)
	if remoteDelResp["status"] != "confirmation_required" || remoteDelResp["ticket_id"] == nil {
		t.Fatalf("expected confirmation_required with ticket_id for remote delete, got: %+v", remoteDelResp)
	}
}

// TestSecurity_SECP2_02_TicketReplayAcrossTargetsRejected tests that confirmation tickets
// bound to a specific target cannot be replayed against different targets.
func TestSecurity_SECP2_02_TicketReplayAcrossTargetsRejected(t *testing.T) {
	tmpDir := t.TempDir()
	jailDir := filepath.Join(tmpDir, "jail")
	_ = os.MkdirAll(jailDir, 0755)
	_ = os.WriteFile(filepath.Join(jailDir, "harmless.txt"), []byte("harmless"), 0644)
	_ = os.WriteFile(filepath.Join(jailDir, "critical.txt"), []byte("critical"), 0644)

	cfg := &config.Config{LocalPath: jailDir}
	srv := server.NewServer(cfg, nil, embed.FS{})
	srv.ExplorerService = services.NewExplorerService(cfg, nil, nil)

	// Step 1: Request confirmation ticket to delete "harmless.txt"
	delHarmless, _ := json.Marshal(models.DeleteRequest{
		Remote: "local",
		Path:   "harmless.txt",
		IsDir:  false,
	})
	req1 := httptest.NewRequest(http.MethodPost, "/api/browse/delete", bytes.NewReader(delHarmless))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-Dashboard-Request", "1")
	req1.Host = "localhost:5572"
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, req1)

	var resp1 models.DeleteResponse
	_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)
	harmlessTicket := resp1.TicketID
	if harmlessTicket == "" {
		t.Fatalf("failed to obtain ticket for harmless.txt: %+v", resp1)
	}

	// Step 2: Attempt to replay harmless.txt ticket to delete "critical.txt" -> must be rejected
	replayBody, _ := json.Marshal(models.DeleteRequest{
		Remote:            "local",
		Path:              "critical.txt",
		IsDir:             false,
		ConfirmationToken: harmlessTicket,
	})
	reqReplay := httptest.NewRequest(http.MethodPost, "/api/browse/delete", bytes.NewReader(replayBody))
	reqReplay.Header.Set("Content-Type", "application/json")
	reqReplay.Header.Set("X-Dashboard-Request", "1")
	reqReplay.Host = "localhost:5572"
	recReplay := httptest.NewRecorder()
	srv.ServeHTTP(recReplay, reqReplay)

	var respReplay models.DeleteResponse
	_ = json.Unmarshal(recReplay.Body.Bytes(), &respReplay)
	if respReplay.Status != "error" || !strings.Contains(respReplay.Error, "invalid or expired confirmation token") {
		t.Fatalf("expected token rejection when replayed against critical.txt, got: %+v", respReplay)
	}

	// Verify critical.txt was NOT deleted
	if _, err := os.Stat(filepath.Join(jailDir, "critical.txt")); os.IsNotExist(err) {
		t.Fatal("critical.txt was deleted due to ticket target replay vulnerability!")
	}
}

// TestSecurity_SECP2_03_TicketOneTimeUseAndExpiry tests that tickets are strictly single-use
// and cannot be consumed after their TTL has elapsed.
func TestSecurity_SECP2_03_TicketOneTimeUseAndExpiry(t *testing.T) {
	tm := security.NewTicketManager(10 * time.Millisecond)

	ticket := tm.CreateTicket("browse:delete", "local:temp.txt", map[string]string{"is_dir": "false"})
	if ticket.ID == "" {
		t.Fatal("failed to create ticket")
	}

	// 1. First consume succeeds
	consumed, err := tm.ConsumeTicket(ticket.ID, "browse:delete", "local:temp.txt", map[string]string{"is_dir": "false"})
	if err != nil || consumed == nil {
		t.Fatalf("expected successful first consume, got: %v", err)
	}

	// 2. Second consume with same ticket must fail with ErrTicketNotFound (one-time use)
	_, err = tm.ConsumeTicket(ticket.ID, "browse:delete", "local:temp.txt", map[string]string{"is_dir": "false"})
	if !errors.Is(err, security.ErrTicketNotFound) {
		t.Fatalf("expected ErrTicketNotFound on reuse, got: %v", err)
	}

	// 3. Expired ticket cannot be consumed
	shortTicket := tm.CreateTicketWithTTL("browse:delete", "local:temp2.txt", nil, 5*time.Millisecond)
	time.Sleep(15 * time.Millisecond)
	_, err = tm.ConsumeTicket(shortTicket.ID, "browse:delete", "local:temp2.txt")
	if !errors.Is(err, security.ErrTicketExpired) {
		t.Fatalf("expected ErrTicketExpired for expired ticket, got: %v", err)
	}
}

// TestSecurity_SECP3_01_LogRedactionHexTokensAndProseAnchors tests that confirmation hex tokens
// in prose and JSON logs are masked while commit SHAs and HTTP status codes are preserved.
func TestSecurity_SECP3_01_LogRedactionHexTokensAndProseAnchors(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		shouldMask string
		shouldKeep string
	}{
		{
			name:       "short resync token in log",
			input:      "resync token a1b2c3d4 for profile default",
			shouldMask: "a1b2c3d4",
		},
		{
			name:       "confirmation_token field in JSON log",
			input:      `{"status":"pending","confirmation_token":"7f8e9d0a1b2c3d4e"}`,
			shouldMask: "7f8e9d0a1b2c3d4e",
		},
		{
			name:       "git commit sha preserved",
			input:      "build revision commit 7f8e9d0a1b2c deployed successfully",
			shouldKeep: "7f8e9d0a1b2c",
		},
		{
			name:       "http status code preserved",
			input:      "upstream returned HTTP status 200 with 404 fallback",
			shouldKeep: "200",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			output := logger.RedactString(tc.input)
			if tc.shouldMask != "" && strings.Contains(output, tc.shouldMask) {
				t.Errorf("expected token %q to be redacted from: %s", tc.shouldMask, output)
			}
			if tc.shouldKeep != "" && !strings.Contains(output, tc.shouldKeep) {
				t.Errorf("expected non-sensitive %q to be preserved in: %s", tc.shouldKeep, output)
			}
		})
	}
}

// TestSecurity_SECP4_01_CompilerBackendStrControlCharAndBackslash tests that compiler
// input validation strictly rejects backslashes and control characters in backend options.
func TestSecurity_SECP4_01_CompilerBackendStrControlCharAndBackslash(t *testing.T) {
	maliciousValues := []string{
		`value\with\backslash`,
		"value\x00with\x00null",
		"value\nwith\nnewline",
		"value\rwith\rcarriage",
		"value\twith\ttab",
		"value\x1bwith\x1bescape",
		"value\x7fwith\x7fdel",
	}

	for _, val := range maliciousValues {
		args := []string{"--onedrive-chunk-size", val}
		res, err := compiler.CompileFlagsToParams(args)
		if err == nil || res.Valid {
			t.Errorf("expected CompileFlagsToParams to reject backend string with control/backslash character %q, got valid: %v, err: %v", val, res.Valid, err)
		}
	}
}

// TestSecurity_SECP4_02_TicketEntropyAndParamValidation tests that TicketManager generates
// high-entropy unique tokens and enforces strict parameter matching.
func TestSecurity_SECP4_02_TicketEntropyAndParamValidation(t *testing.T) {
	tm := security.NewTicketManager(15 * time.Minute)

	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		ticket := tm.CreateTicket("action", "target", nil)
		if len(ticket.ID) != 32 {
			t.Fatalf("expected 32-character hex ticket ID, got length %d: %q", len(ticket.ID), ticket.ID)
		}
		if seen[ticket.ID] {
			t.Fatalf("collision detected in TicketManager token generation: %q", ticket.ID)
		}
		seen[ticket.ID] = true
	}

	tParams := tm.CreateTicket("action", "target", map[string]string{"is_dir": "true"})
	_, err := tm.ConsumeTicket(tParams.ID, "action", "target", map[string]string{"is_dir": "false"})
	if !errors.Is(err, security.ErrParamsMismatch) {
		t.Fatalf("expected ErrParamsMismatch, got: %v", err)
	}

	tAction := tm.CreateTicket("action_a", "target", nil)
	_, err = tm.ConsumeTicket(tAction.ID, "action_b", "target")
	if !errors.Is(err, security.ErrActionMismatch) {
		t.Fatalf("expected ErrActionMismatch, got: %v", err)
	}
}
