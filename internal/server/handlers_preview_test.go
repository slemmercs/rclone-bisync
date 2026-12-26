package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func setupPreviewTestServer(t *testing.T) (*Server, string) {
	tmpDir := t.TempDir()

	testFile := filepath.Join(tmpDir, "sample.txt")
	if err := os.WriteFile(testFile, []byte("Preview test content"), 0600); err != nil {
		t.Fatal(err)
	}

	subDir := filepath.Join(tmpDir, "docs")
	if err := os.Mkdir(subDir, 0750); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{LocalPath: tmpDir}
	container, err := app.NewContainer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	container.ExplorerService = services.NewExplorerService(cfg, nil, nil)

	s := &Server{
		Container:       container,
		Config:          cfg,
		ExplorerService: container.ExplorerService,
		Mux:             http.NewServeMux(),
	}
	s.Mux.HandleFunc("GET /api/explorer/preview", s.handleExplorerPreview)
	s.Mux.HandleFunc("GET /api/explorer/download", s.handleExplorerDownload)

	return s, tmpDir
}

func TestHandlePreview_Success(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=local&path=sample.txt", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var res models.FilePreviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to unmarshal JSON: %v", err)
	}
	if res.Name != "sample.txt" || res.Content != "Preview test content" {
		t.Errorf("unexpected preview response: %+v", res)
	}
}

func TestHandlePreview_MissingPath(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=local", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for missing path, got %d", w.Code)
	}
}

func TestHandlePreview_TraversalForbidden(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=local&path=../../etc/passwd", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for path traversal, got %d", w.Code)
	}
}

func TestHandlePreview_Directory(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=local&path=docs", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 when previewing directory, got %d", w.Code)
	}
}

func TestHandleDownload_Success(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=sample.txt", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	body, _ := io.ReadAll(w.Body)
	if string(body) != "Preview test content" {
		t.Errorf("unexpected downloaded body: %s", string(body))
	}
	disp := w.Header().Get("Content-Disposition")
	if !strings.Contains(disp, `filename="sample.txt"`) {
		t.Errorf("unexpected Content-Disposition: %s", disp)
	}
}

func TestHandleDownload_Inline(t *testing.T) {
	s, tmpDir := setupPreviewTestServer(t)

	pdfFile := filepath.Join(tmpDir, "sample.pdf")
	if err := os.WriteFile(pdfFile, []byte("%PDF-1.4 test"), 0600); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=sample.pdf&inline=true", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	disp := w.Header().Get("Content-Disposition")
	if !strings.Contains(disp, `inline; filename="sample.pdf"`) {
		t.Errorf("expected inline Content-Disposition, got: %s", disp)
	}

	contentType := w.Header().Get("Content-Type")
	if contentType != "application/pdf" {
		t.Errorf("expected application/pdf Content-Type, got: %s", contentType)
	}

	nosniff := w.Header().Get("X-Content-Type-Options")
	if nosniff != "nosniff" {
		t.Errorf("expected X-Content-Type-Options: nosniff, got: %s", nosniff)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "sandbox") {
		t.Errorf("expected CSP sandbox, got: %s", csp)
	}
}

func TestHandleDownload_SecurityHeadersAndXSSMitigation(t *testing.T) {
	s, tmpDir := setupPreviewTestServer(t)

	// Write an HTML file with embedded script (Stored XSS attempt)
	htmlFile := filepath.Join(tmpDir, "exploit.html")
	if err := os.WriteFile(htmlFile, []byte("<script>alert('pwned')</script>"), 0600); err != nil {
		t.Fatal(err)
	}

	// Write an SVG file with script
	svgFile := filepath.Join(tmpDir, "exploit.svg")
	if err := os.WriteFile(svgFile, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 0600); err != nil {
		t.Fatal(err)
	}

	// 1. Requesting HTML with inline=true MUST force attachment disposition and octet-stream
	reqHTML := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=exploit.html&inline=true", nil)
	wHTML := httptest.NewRecorder()
	s.Mux.ServeHTTP(wHTML, reqHTML)
	if wHTML.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", wHTML.Code)
	}
	dispH := wHTML.Header().Get("Content-Disposition")
	if !strings.HasPrefix(dispH, "attachment;") {
		t.Fatalf("expected attachment disposition for HTML, got: %s", dispH)
	}
	if wHTML.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("expected application/octet-stream for HTML inline attempt, got: %s", wHTML.Header().Get("Content-Type"))
	}
	if wHTML.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header, got: %s", wHTML.Header().Get("X-Content-Type-Options"))
	}
	if !strings.Contains(wHTML.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("expected CSP sandbox header, got: %s", wHTML.Header().Get("Content-Security-Policy"))
	}

	// 2. Requesting SVG with inline=true MUST force attachment disposition and octet-stream
	reqSVG := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=exploit.svg&inline=true", nil)
	wSVG := httptest.NewRecorder()
	s.Mux.ServeHTTP(wSVG, reqSVG)
	if wSVG.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", wSVG.Code)
	}
	dispS := wSVG.Header().Get("Content-Disposition")
	if !strings.HasPrefix(dispS, "attachment;") {
		t.Fatalf("expected attachment disposition for SVG, got: %s", dispS)
	}
	if wSVG.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("expected application/octet-stream for SVG inline attempt, got: %s", wSVG.Header().Get("Content-Type"))
	}

	// Verify isActiveDocument and isSafeInlineMime correctly reject SVG and active types
	if !isActiveDocument("vector.svg", "image/svg+xml") {
		t.Fatal("expected vector.svg to be recognized as active document")
	}
	if !isActiveDocument("unknown", "image/svg+xml") {
		t.Fatal("expected image/svg+xml MIME to be recognized as active document")
	}
	if !isActiveDocument("script.js", "application/javascript") {
		t.Fatal("expected script.js to be recognized as active document")
	}
	if isSafeInlineMime("image/svg+xml") {
		t.Fatal("expected image/svg+xml to be rejected by isSafeInlineMime")
	}
	if isSafeInlineMime("image/svg+xml; charset=utf-8") {
		t.Fatal("expected image/svg+xml with charset to be rejected by isSafeInlineMime")
	}

	// 3. Filename sanitization against header injection
	if clean := sanitizeHeaderFilename("malicious\r\nInjected-Header: evil\r\nname.txt"); strings.ContainsAny(clean, "\r\n\"") {
		t.Fatalf("sanitizeHeaderFilename failed to strip control characters: %s", clean)
	}
}

func TestHandleDownload_MissingPathAndDirectory(t *testing.T) {
	s, _ := setupPreviewTestServer(t)

	// Missing path
	req := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local", nil)
	w := httptest.NewRecorder()
	s.Mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	// Directory
	reqDir := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=docs", nil)
	wDir := httptest.NewRecorder()
	s.Mux.ServeHTTP(wDir, reqDir)
	if wDir.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 when downloading directory, got %d", wDir.Code)
	}
}

func TestHandlePreviewAndDownload_DuplicateConflict(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"failed: found more than one file with the same name","status":500}`))
	}))
	defer ts.Close()

	cl := client.NewRcloneClient(ts.URL, "", "")
	cfg := &config.Config{}
	svc := services.NewExplorerService(cfg, cl, nil)

	s := &Server{
		Config:          cfg,
		ExplorerService: svc,
		Mux:             http.NewServeMux(),
	}
	s.Mux.HandleFunc("GET /api/explorer/preview", s.handleExplorerPreview)
	s.Mux.HandleFunc("GET /api/explorer/download", s.handleExplorerDownload)

	// 1. Preview for duplicate returns 200 with IsDuplicateCollision flag
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=remote:&path=dup.txt", nil)
	wPrev := httptest.NewRecorder()
	s.Mux.ServeHTTP(wPrev, reqPrev)

	if wPrev.Code != http.StatusOK {
		t.Fatalf("expected status 200 with duplicate preview flag, got %d: %s", wPrev.Code, wPrev.Body.String())
	}
	var res models.FilePreviewResponse
	if err := json.Unmarshal(wPrev.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}
	if !res.IsDuplicateCollision {
		t.Errorf("expected IsDuplicateCollision true, got %+v", res)
	}

	// 2. Download for duplicate returns 409 Conflict
	reqDown := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=remote:&path=dup.txt", nil)
	wDown := httptest.NewRecorder()
	s.Mux.ServeHTTP(wDown, reqDown)

	if wDown.Code != http.StatusConflict {
		t.Fatalf("expected status 409 Conflict for duplicate file download, got %d: %s", wDown.Code, wDown.Body.String())
	}
}

func TestIsSafeInlineMimeAndSanitizeHeaderFilename(t *testing.T) {
	safe := []string{"application/pdf", "image/png", "image/jpeg; charset=binary", "text/plain", "audio/mpeg", "video/mp4"}
	for _, m := range safe {
		if !isSafeInlineMime(m) {
			t.Errorf("expected %q to be safe inline MIME", m)
		}
	}
	unsafe := []string{"text/html", "application/xml", "image/svg+xml", "application/octet-stream", ""}
	for _, m := range unsafe {
		if isSafeInlineMime(m) {
			t.Errorf("expected %q to be rejected as inline MIME", m)
		}
	}
	if got := sanitizeHeaderFilename(""); got != "download" {
		t.Errorf("expected fallback 'download' for empty filename, got %q", got)
	}
	if got := sanitizeHeaderFilename("."); got != "download" {
		t.Errorf("expected fallback 'download' for dot filename, got %q", got)
	}
}

func TestExplorerPreviewAndDownload_LocalPathPolicyEnforced(t *testing.T) {
	srv, _, tmpDir := setupTestServerWithProfilesAndExplorer(t)
	allowedDir := t.TempDir()

	// Create a real file inside tmpDir (which is NOT inside allowedDir)
	secretPath := filepath.Join(tmpDir, "policy-blocked.txt")
	if err := os.WriteFile(secretPath, []byte("restricted"), 0600); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	cfg := srv.currentConfig()
	if cfg == nil {
		t.Fatalf("expected non-nil server config")
	}
	origAllowed := cfg.AllowedLocalRoots
	origLocal := cfg.LocalPath
	cfg.LocalPath = tmpDir
	cfg.AllowedLocalRoots = []string{allowedDir}
	defer func() {
		cfg.AllowedLocalRoots = origAllowed
		cfg.LocalPath = origLocal
	}()

	// Preview must fail closed with 403 Forbidden
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/explorer/preview?remote=local&path=policy-blocked.txt", nil)
	recPrev := httptest.NewRecorder()
	srv.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusForbidden {
		t.Errorf("SEC-P1-01: expected 403 for preview outside AllowedLocalRoots, got %d: %s", recPrev.Code, recPrev.Body.String())
	}

	// Download must fail closed with 403 Forbidden
	reqDown := httptest.NewRequest(http.MethodGet, "/api/explorer/download?remote=local&path=policy-blocked.txt", nil)
	recDown := httptest.NewRecorder()
	srv.ServeHTTP(recDown, reqDown)
	if recDown.Code != http.StatusForbidden {
		t.Errorf("SEC-P1-01: expected 403 for download outside AllowedLocalRoots, got %d: %s", recDown.Code, recDown.Body.String())
	}
}
