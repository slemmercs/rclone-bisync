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

func TestResolveCompareProfileIDAndBrowseCompareEdgeCases(t *testing.T) {
	// Direct unit checks for resolveCompareProfileID
	if got := resolveCompareProfileID("top", []models.CompareItemRequest{{ProfileID: "item"}}); got != "top" {
		t.Fatalf("expected top-level profile id 'top', got %q", got)
	}
	if got := resolveCompareProfileID("", []models.CompareItemRequest{{}, {ProfileID: "p2"}}); got != "p2" {
		t.Fatalf("expected fallback profile id 'p2', got %q", got)
	}
	if got := resolveCompareProfileID("", []models.CompareItemRequest{{}}); got != "" {
		t.Fatalf("expected empty profile id, got %q", got)
	}

	srv, defaultLocal, _ := setupTestServerWithProfilesAndExplorer(t)
	cfg := srv.currentConfig().Clone()
	cfg.AllowedLocalRoots = []string{filepath.Join(defaultLocal, "allowed")}
	srv.Config = cfg

	// 1) Invalid JSON -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/browse/compare", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON, got %d", rec.Code)
	}

	// 2) <2 items -> 200 status=error
	body, _ := json.Marshal(map[string]any{"items": []models.CompareItemRequest{{Remote: "local", Path: "a.txt"}}})
	req = httptest.NewRequest(http.MethodPost, "/api/browse/compare", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "At least two items") {
		t.Fatalf("expected min items error, got %s", rec.Body.String())
	}

	// 3) >50 items -> 400
	many := make([]models.CompareItemRequest, 51)
	for i := range many {
		many[i] = models.CompareItemRequest{Remote: "gdrive", Path: "f.txt"}
	}
	body, _ = json.Marshal(map[string]any{"items": many})
	req = httptest.NewRequest(http.MethodPost, "/api/browse/compare", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >50 items, got %d", rec.Code)
	}

	// 4) Policy rejection on local item -> 200 status=error
	body, _ = json.Marshal(map[string]any{
		"items": []models.CompareItemRequest{
			{Remote: "local", Path: "outside.txt", ProfileID: ""},
			{Remote: "gdrive", Path: "outside.txt"},
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/browse/compare", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "outside ALLOWED_LOCAL_ROOTS") {
		t.Fatalf("expected ALLOWED_LOCAL_ROOTS error, got %s", rec.Body.String())
	}

	// 5) Nil ExplorerService -> 500
	nilSrv := &Server{Config: &config.Config{LocalPath: defaultLocal}}
	rec = httptest.NewRecorder()
	nilSrv.handleBrowseCompare(rec, httptest.NewRequest(http.MethodPost, "/api/browse/compare", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when ExplorerService is nil, got %d", rec.Code)
	}

	// 6) explorerPathPolicy with nil config
	pDirs, roots := (&Server{}).explorerPathPolicy()
	if roots != nil || len(pDirs) == 0 {
		t.Fatalf("expected default protected dirs and nil roots for nil config, got pDirs=%v roots=%v", pDirs, roots)
	}
}
