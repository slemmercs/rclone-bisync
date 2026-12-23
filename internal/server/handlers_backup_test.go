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

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/portability"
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
