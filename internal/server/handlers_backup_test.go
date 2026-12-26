package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/portability"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestHandleBackupExportAndRestore_RoundTrip(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	const pass = "correct-horse-battery-staple"

	if err := os.WriteFile(filepath.Join(srcDir, "profiles.json"), []byte(`[{"id":"p1"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "bisync.env"), []byte("RC_PORT=5572\n"), 0600); err != nil {
		t.Fatal(err)
	}

	exportSrv := NewServer(&config.Config{
		BaseDir:      srcDir,
		ProfilesFile: filepath.Join(srcDir, "profiles.json"),
		EnvFilePath:  filepath.Join(srcDir, "bisync.env"),
	}, nil, nil)

	body, _ := json.Marshal(map[string]string{"passphrase": pass})
	req := httptest.NewRequest(http.MethodPost, "/api/backup/export", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	exportSrv.handleBackupExport(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	archive := rr.Body.Bytes()
	if !bytes.HasPrefix(archive, []byte(portability.MagicPrefix)) {
		t.Fatalf("expected magic prefix %q", portability.MagicPrefix)
	}

	restoreSrv := NewServer(&config.Config{
		BaseDir:      dstDir,
		ProfilesFile: filepath.Join(dstDir, "profiles.json"),
		EnvFilePath:  filepath.Join(dstDir, "bisync.env"),
	}, nil, nil)

	rBody, _ := json.Marshal(map[string]string{
		"passphrase":  pass,
		"archive_b64": base64.StdEncoding.EncodeToString(archive),
	})
	rReq := httptest.NewRequest(http.MethodPost, "/api/backup/restore", bytes.NewReader(rBody))
	rRR := httptest.NewRecorder()
	restoreSrv.handleBackupRestore(rRR, rReq)

	if rRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on restore, got %d: %s", rRR.Code, rRR.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `[{"id":"p1"}]` {
		t.Fatalf("unexpected restored content: %q", string(got))
	}
}

func TestHandleBackupExport_RejectsShortPassphrase(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(&config.Config{BaseDir: dir}, nil, nil)
	body, _ := json.Marshal(map[string]string{"passphrase": "short"})
	req := httptest.NewRequest(http.MethodPost, "/api/backup/export", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	srv.handleBackupExport(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rr.Code)
	}
}

func TestHandleBackup_RejectsConcurrentOperation(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(&config.Config{BaseDir: dir}, nil, nil)
	srv.backupBusy.Store(true)
	defer srv.backupBusy.Store(false)

	for _, handler := range []struct {
		path string
		fn   http.HandlerFunc
		body string
	}{
		{"/api/backup/export", srv.handleBackupExport, `{"passphrase":"correct-horse-battery-staple"}`},
		{"/api/backup/restore", srv.handleBackupRestore, `{"passphrase":"correct-horse-battery-staple","archive_b64":"AAAA"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, handler.path, bytes.NewBufferString(handler.body))
		rr := httptest.NewRecorder()
		handler.fn(rr, req)
		if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("%s expected 429 when backupBusy=true, got %d (%s)", handler.path, rr.Code, rr.Body.String())
		}
	}
}

func TestHandleBackup_RejectsUnknownFieldsAndTrailingTokens(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(&config.Config{BaseDir: dir}, nil, nil)

	cases := []struct {
		path string
		fn   http.HandlerFunc
		body string
	}{
		{"/api/backup/export", srv.handleBackupExport, `{"passphrase":"correct-horse-battery-staple","force":true}`},
		{"/api/backup/export", srv.handleBackupExport, `{"passphrase":"correct-horse-battery-staple"} {"extra":1}`},
		{"/api/backup/restore", srv.handleBackupRestore, `{"passphrase":"correct-horse-battery-staple","archive_b64":"AAAA","force":true}`},
		{"/api/backup/restore", srv.handleBackupRestore, `{"passphrase":"correct-horse-battery-staple","archive_b64":"AAAA"} {"extra":1}`},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
		rr := httptest.NewRecorder()
		tc.fn(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("POST %s with %s expected 400, got %d (%s)", tc.path, tc.body, rr.Code, rr.Body.String())
		}
	}
}

func TestHandleBackupExport_RecordsContextActorInAudit(t *testing.T) {
	dir := t.TempDir()
	db, err := audit.OpenDB(filepath.Join(dir, "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	auditSvc := services.NewAuditService(db, nil)
	srv := NewServer(&config.Config{BaseDir: dir}, nil, nil)
	srv.AuditService = auditSvc

	req := httptest.NewRequest(http.MethodPost, "/api/backup/export", bytes.NewBufferString(`{"passphrase":"short"}`))
	req = req.WithContext(security.ContextWithActor(req.Context(), "api-key-test"))
	rr := httptest.NewRecorder()
	srv.handleBackupExport(rr, req)

	events, _, err := auditSvc.Query(audit.Filter{Action: audit.ActionBackupExported})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Actor != "api-key-test" {
		t.Fatalf("expected audit actor 'api-key-test', got %+v", events)
	}
}

func TestHandleBackupRestore_ValidationErrors(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(&config.Config{BaseDir: dir}, nil, nil)

	// Empty archive_b64 -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/backup/restore", bytes.NewBufferString(`{"passphrase":"correct-horse-battery-staple"}`))
	rr := httptest.NewRecorder()
	srv.handleBackupRestore(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty archive_b64, got %d", rr.Code)
	}

	// Invalid base64 -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/backup/restore", bytes.NewBufferString(`{"passphrase":"correct-horse-battery-staple","archive_b64":"!!!not-b64!!!"}`))
	rr = httptest.NewRecorder()
	srv.handleBackupRestore(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid base64, got %d", rr.Code)
	}

	// Valid base64 but corrupt archive -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/backup/restore", bytes.NewBufferString(`{"passphrase":"correct-horse-battery-staple","archive_b64":"YWJjZA=="}`))
	rr = httptest.NewRecorder()
	srv.handleBackupRestore(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for corrupt archive, got %d", rr.Code)
	}

	// Nil config -> 503
	nilSrv := &Server{}
	req = httptest.NewRequest(http.MethodPost, "/api/backup/restore", bytes.NewBufferString(`{}`))
	rr = httptest.NewRecorder()
	nilSrv.handleBackupRestore(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for nil config, got %d", rr.Code)
	}
}
