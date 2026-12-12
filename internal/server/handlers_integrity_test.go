package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
