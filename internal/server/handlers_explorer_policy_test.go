package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestExplorerHandlers_EnforceProtectedDirsAndAllowedRoots(t *testing.T) {
	srv, defaultLocal, _ := setupTestServerWithProfilesAndExplorer(t)

	protectedDir := filepath.Join(defaultLocal, "protected")
	if err := os.MkdirAll(protectedDir, 0755); err != nil {
		t.Fatal(err)
	}
	outsideRoot := t.TempDir()

	cfg := srv.currentConfig().Clone()
	cfg.RcloneConfigFile = filepath.Join(protectedDir, "rclone.conf")
	cfg.AllowedLocalRoots = []string{filepath.Join(defaultLocal, "allowed")}
	srv.Config = cfg

	t.Run("browse blocks protected directory", func(t *testing.T) {
		body, _ := json.Marshal(models.BrowseRequest{Remote: "local", Path: "protected"})
		req := httptest.NewRequest(http.MethodPost, "/api/browse", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if !strings.Contains(rec.Body.String(), "protected control-plane directory") {
			t.Fatalf("expected protected control-plane directory error, got: %s", rec.Body.String())
		}
	})

	t.Run("browse blocks path outside ALLOWED_LOCAL_ROOTS", func(t *testing.T) {
		body, _ := json.Marshal(models.BrowseRequest{Remote: "local", Path: ""})
		req := httptest.NewRequest(http.MethodPost, "/api/browse", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if !strings.Contains(rec.Body.String(), "protected control-plane directory") &&
			!strings.Contains(rec.Body.String(), "outside ALLOWED_LOCAL_ROOTS") {
			t.Fatalf("expected policy rejection, got: %s", rec.Body.String())
		}
	})

	t.Run("browse allows subdir inside ALLOWED_LOCAL_ROOTS", func(t *testing.T) {
		allowedSub := filepath.Join(defaultLocal, "allowed", "docs")
		if err := os.MkdirAll(allowedSub, 0755); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(models.BrowseRequest{Remote: "local", Path: "allowed/docs"})
		req := httptest.NewRequest(http.MethodPost, "/api/browse", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if strings.Contains(rec.Body.String(), "protected control-plane directory") ||
			strings.Contains(rec.Body.String(), "outside ALLOWED_LOCAL_ROOTS") {
			t.Fatalf("expected allowed/docs to pass policy, got: %s", rec.Body.String())
		}
	})

	t.Run("upload blocks protected directory", func(t *testing.T) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("remote", "local")
		_ = mw.WriteField("path", "protected")
		fw, err := mw.CreateFormFile("file", "note.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte("hello"))
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/explorer/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		var resp models.UploadResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Status != "error" || !strings.Contains(resp.Error, "protected control-plane directory") {
			t.Fatalf("expected upload rejection for protected dir, got: %+v", resp)
		}
	})

	t.Run("copy blocks source outside ALLOWED_LOCAL_ROOTS", func(t *testing.T) {
		body, _ := json.Marshal(models.CopyRequest{
			SrcRemote: "local",
			SrcPath:   "other/file.txt",
			DstRemote: "gdrive",
			DstPath:   "file.txt",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/browse/copy", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		var resp models.CopyResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Status != "error" || !strings.Contains(resp.Error, "outside ALLOWED_LOCAL_ROOTS") {
			t.Fatalf("expected copy rejection outside ALLOWED_LOCAL_ROOTS, got: %+v", resp)
		}
	})

	t.Run("remote spec bypasses local root check", func(t *testing.T) {
		if err := srv.checkExplorerLocalPathPolicy("gdrive", "docs/file.txt", outsideRoot); err != nil {
			t.Fatalf("expected remote spec to bypass local policy, got: %v", err)
		}
	})

	t.Run("empty ALLOWED_LOCAL_ROOTS allows non-protected local path", func(t *testing.T) {
		openCfg := &config.Config{
			LocalPath:        defaultLocal,
			RcloneConfigFile: filepath.Join(protectedDir, "rclone.conf"),
		}
		srv.Config = openCfg
		if err := srv.checkExplorerLocalPathPolicy("local", "allowed/docs", defaultLocal); err != nil {
			t.Fatalf("expected allowed/docs to pass with empty roots, got: %v", err)
		}
	})
}
