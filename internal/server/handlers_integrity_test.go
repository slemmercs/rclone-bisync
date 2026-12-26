package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestHandler_IntegrityEndpoints(t *testing.T) {
	s, svc := setupTestServerWithProfiles(t)

	// Mock Rclone RC API Server
	rcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/operations/check":
			_ = json.NewEncoder(w).Encode(map[string]any{"jobid": 42})
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"finished": true,
				"success":  true,
				"error":    "",
			})
		case "/config/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "drive"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer rcServer.Close()

	rcClient := client.NewRcloneClient(rcServer.URL, "", "")
	s.Container.Client = rcClient
	integritySvc := services.NewIntegrityService(s.Config, rcClient, s.Container.Logger, svc, nil)
	integritySvc.SetPollSleep(10 * time.Millisecond)
	s.IntegrityService = integritySvc
	s.Container.IntegrityService = integritySvc

	filterSvc := services.NewFilterSimulatorService(s.Config, rcClient, nil, svc, s.Container.Logger)
	s.FilterSimulatorService = filterSvc
	s.Container.FilterSimulatorService = filterSvc

	// Create test profile
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	_ = os.MkdirAll(dataDir, 0750)
	_ = os.WriteFile(filepath.Join(dataDir, "doc.pdf"), []byte("pdf data"), 0600)
	_ = os.WriteFile(filepath.Join(dataDir, "test.tmp"), []byte("tmp data"), 0600)

	p := &profiles.Profile{
		ID:         "prof-integrity",
		Name:       "Integrity Test",
		Remote:     "drive",
		RemotePath: "backup",
		LocalPath:  dataDir,
		Schedule:   "manual",
		Enabled:    true,
	}
	if _, err := svc.Create(context.Background(), p); err != nil {
		t.Fatalf("failed to create test profile: %v", err)
	}

	// 1. POST /api/profiles/{id}/verify -> starts integrity check
	w := doJSONReq(s, http.MethodPost, "/api/profiles/prof-integrity/verify", map[string]any{
		"download": false,
		"one_way":  true,
	}, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var checkResult models.IntegrityCheckResult
	if err := json.Unmarshal(w.Body.Bytes(), &checkResult); err != nil {
		t.Fatalf("failed to parse verify response: %v", err)
	}
	if checkResult.ProfileID != "prof-integrity" || checkResult.JobID != 42 {
		t.Errorf("unexpected check result: %+v", checkResult)
	}

	// 2. GET /api/profiles/{id}/verify -> retrieves status
	w = doJSONReq(s, http.MethodGet, "/api/profiles/prof-integrity/verify", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	// 3. POST /api/profiles/{id}/filters/simulate
	simReq := map[string]any{
		"filter_rules":     []string{"+ *.pdf", "- *.tmp"},
		"exclude_patterns": []string{},
	}
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof-integrity/filters/simulate", simReq, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var simResp models.FilterSimulationResponse
	if err := json.Unmarshal(w.Body.Bytes(), &simResp); err != nil {
		t.Fatalf("failed to parse filter simulation response: %v", err)
	}
	if !simResp.Valid || simResp.IncludedCount != 1 || simResp.ExcludedCount != 1 {
		t.Errorf("unexpected filter simulation response: %+v", simResp)
	}

	// 4. POST /api/filters/simulate (global)
	w = doJSONReq(s, http.MethodPost, "/api/filters/simulate", map[string]any{
		"profile_id":   "prof-integrity",
		"filter_rules": []string{"+ *.pdf", "- *.tmp"},
	}, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for global simulate, got %d: %s", w.Code, w.Body.String())
	}

	// 5. POST /api/filters/simulate with traversal sub_path should be rejected with 400 Bad Request
	w = doJSONReq(s, http.MethodPost, "/api/filters/simulate", map[string]any{
		"profile_id": "prof-integrity",
		"sub_path":   "../../etc",
	}, true)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for path traversal in sub_path, got %d", w.Code)
	}

	// 5b. POST /api/profiles/{id}/filters/simulate with mismatched body profile_id should be rejected with 400 Bad Request
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof-integrity/filters/simulate", map[string]any{
		"profile_id":   "other-profile",
		"filter_rules": []string{"+ *.pdf"},
	}, true)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for mismatched profile_id override, got %d: %s", w.Code, w.Body.String())
	}

	// 6. POST /api/profiles/{id}/resync/preview
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof-integrity/resync/preview", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for resync preview, got %d: %s", w.Code, w.Body.String())
	}
	var previewResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &previewResp); err != nil {
		t.Fatalf("failed to parse preview response: %v", err)
	}
	if previewResp["status"] != "resync_preview_scheduled" {
		t.Errorf("expected status 'resync_preview_scheduled', got: %+v", previewResp)
	}
}

func TestHandler_IntegrityEndpoints_ErrorBranches(t *testing.T) {
	s, _ := setupTestServerWithProfiles(t)

	// 1. Service uninitialized errors (503 Service Unavailable)
	s.IntegrityService = nil
	w := doJSONReq(s, http.MethodPost, "/api/profiles/test/verify", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for uninitialized integrity service, got %d", w.Code)
	}

	w = doJSONReq(s, http.MethodGet, "/api/profiles/test/verify", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for uninitialized integrity service status, got %d", w.Code)
	}

	s.FilterSimulatorService = nil
	w = doJSONReq(s, http.MethodPost, "/api/profiles/test/filters/simulate", map[string]any{}, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for uninitialized filter simulator, got %d", w.Code)
	}

	w = doJSONReq(s, http.MethodPost, "/api/filters/simulate", map[string]any{}, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for uninitialized global filter simulator, got %d", w.Code)
	}

	s.ProfileService = nil
	w = doJSONReq(s, http.MethodPost, "/api/profiles/test/resync/preview", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for uninitialized profile service, got %d", w.Code)
	}

	// 2. Setup server with services to test 400 and 404
	s2, svc2 := setupTestServerWithProfiles(t)
	mockClient := client.NewRcloneClient("http://127.0.0.1:1", "", "")
	s2.IntegrityService = services.NewIntegrityService(s2.Config, mockClient, s2.Container.Logger, svc2, nil)
	s2.FilterSimulatorService = services.NewFilterSimulatorService(s2.Config, mockClient, nil, svc2, s2.Container.Logger)

	// 404 for unknown profile status
	w = doJSONReq(s2, http.MethodGet, "/api/profiles/nonexistent/verify", nil, true)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown profile, got %d", w.Code)
	}

	// 400 for bad request body in simulate
	req := httptest.NewRequest(http.MethodPost, "/api/profiles/test/filters/simulate", bytes.NewReader([]byte("bad-json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	w = httptest.NewRecorder()
	s2.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json body, got %d", w.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/filters/simulate", bytes.NewReader([]byte("bad-json")))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Dashboard-Request", "1")
	w = httptest.NewRecorder()
	s2.ServeHTTP(w, req2)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad global json body, got %d", w.Code)
	}

	// 404 for unknown profile in resync preview
	w = doJSONReq(s2, http.MethodPost, "/api/profiles/nonexistent/resync/preview", nil, true)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown profile in resync preview, got %d", w.Code)
	}

	// 400 for bad json in verify
	req3 := httptest.NewRequest(http.MethodPost, "/api/profiles/test/verify", bytes.NewReader([]byte("bad-json")))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("X-Dashboard-Request", "1")
	w = httptest.NewRecorder()
	s2.ServeHTTP(w, req3)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json in verify, got %d", w.Code)
	}
}

func TestSanitizeResyncPreviewError_NoLeak(t *testing.T) {
	if got := sanitizeResyncPreviewError(nil); got != "Resync dry-run preview failed" {
		t.Fatalf("expected default nil message, got %q", got)
	}

	rawErr := errors.New(`profile prof_sandbox: sync execution failed [CHECK_ACCESS_FAILED]: {"msg":"Synching Path1 /tmp/rclone-bisync-sandbox-123/remote_storage/","source":"bisync/operations.go:254"}`)
	got := sanitizeResyncPreviewError(rawErr)
	if !strings.Contains(got, "CHECK_ACCESS_FAILED") {
		t.Fatalf("expected error code CHECK_ACCESS_FAILED in sanitized message, got %q", got)
	}
	if strings.Contains(got, "/tmp/") || strings.Contains(got, "bisync/operations.go") || strings.Contains(got, "remote_storage") {
		t.Fatalf("sanitized error leaked internal path/source: %q", got)
	}

	deadlineMsg := sanitizeResyncPreviewError(context.DeadlineExceeded)
	if !strings.Contains(deadlineMsg, "timed out") {
		t.Fatalf("expected timeout wording for DeadlineExceeded, got %q", deadlineMsg)
	}

	genericMsg := sanitizeResyncPreviewError(errors.New("secret path /home/user/.config/rclone.conf"))
	if strings.Contains(genericMsg, "/home/user") {
		t.Fatalf("generic sanitized error leaked host path: %q", genericMsg)
	}
}

func TestSanitizeSubPath(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "empty", input: "", want: ""},
		{name: "root slash", input: "/", want: ""},
		{name: "valid nested", input: "/docs/2026/", want: "docs/2026"},
		{name: "parent traversal", input: "../etc/passwd", wantErr: true},
		{name: "backslash traversal", input: `docs\..\..\secret`, wantErr: true},
		{name: "dot dot clean", input: "foo/../../bar", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sanitizeSubPath(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("sanitizeSubPath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestDecodeOptionalJSONBody(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	// Nil body
	rNil := httptest.NewRequest(http.MethodPost, "/", nil)
	rNil.Body = nil
	if err := decodeOptionalJSONBody(httptest.NewRecorder(), rNil, &payload{}); err != nil {
		t.Fatalf("expected nil error for nil body, got %v", err)
	}

	// Empty body (EOF)
	rEmpty := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(nil))
	if err := decodeOptionalJSONBody(httptest.NewRecorder(), rEmpty, &payload{}); err != nil {
		t.Fatalf("expected nil error for empty body, got %v", err)
	}

	// Valid body
	var out payload
	rValid := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"name":"ok"}`))
	if err := decodeOptionalJSONBody(httptest.NewRecorder(), rValid, &out); err != nil || out.Name != "ok" {
		t.Fatalf("expected valid decode ok, got out=%+v err=%v", out, err)
	}

	// Reject unknown fields and trailing tokens/content
	for _, body := range []string{`{"unknown":1}`, `{"name":"a"}{"name":"b"}`, `{"name":"a"} garbage`, `{bad`} {
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
		if err := decodeOptionalJSONBody(httptest.NewRecorder(), req, &payload{}); err == nil {
			t.Fatalf("expected error for %q, got nil", body)
		}
	}
}
