package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func setupOnboardingTestServer(t *testing.T, remoteHandler http.HandlerFunc) (*Server, string, *profiles.Profile) {
	t.Helper()
	tmpDir := t.TempDir()
	localSyncDir := filepath.Join(tmpDir, "sync-local")

	rcSrv := httptest.NewServer(remoteHandler)
	t.Cleanup(rcSrv.Close)

	cfg := &config.Config{
		LocalPath: localSyncDir,
	}

	store, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	prof := &profiles.Profile{
		ID:         "prof_onboard",
		Name:       "Onboarding Test",
		LocalPath:  localSyncDir,
		Remote:     "gdrive",
		RemotePath: "docs",
		Enabled:    true,
	}
	if err := store.Create(prof, "test"); err != nil {
		t.Fatalf("store.Create failed: %v", err)
	}
	profSvc := profiles.NewService(store, nil, nil)
	rcClient := client.NewRcloneClient(rcSrv.URL, "", "")
	canarySvc := services.NewCanaryService(cfg, rcClient)

	srv := &Server{
		Config:         cfg,
		ProfileService: profSvc,
		CanaryService:  canarySvc,
		Mux:            http.NewServeMux(),
	}
	srv.Mux.HandleFunc("GET /api/profiles/{id}/onboarding/preflight", srv.handleProfileOnboardingPreflight)
	srv.Mux.HandleFunc("POST /api/profiles/{id}/onboarding/mkdir", srv.handleProfileOnboardingMkdir)
	srv.Mux.HandleFunc("POST /api/profiles/{id}/onboarding/seed-canaries", srv.handleProfileOnboardingSeedCanaries)
	return srv, localSyncDir, prof
}

func TestOnboarding_PreflightMkdirAndSeedCanaries(t *testing.T) {
	remoteDirExists := false
	remoteCanaryExists := false

	srv, localSyncDir, prof := setupOnboardingTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operations/list":
			if !remoteDirExists {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "directory not found"})
				return
			}
			list := []map[string]any{}
			if remoteCanaryExists {
				list = append(list, map[string]any{"Name": "RCLONE_TEST", "IsDir": false, "Size": 0})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"list": list})
		case "/operations/mkdir":
			remoteDirExists = true
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case "/operations/touch", "/core/command":
			remoteCanaryExists = true
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// 1. Preflight before mkdir
	req := httptest.NewRequest(http.MethodGet, "/api/profiles/"+prof.ID+"/onboarding/preflight", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pre OnboardingPreflightResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pre); err != nil {
		t.Fatalf("decode preflight failed: %v", err)
	}
	if pre.LocalExists || pre.RemoteExists || pre.LocalCanary || pre.RemoteCanary {
		t.Fatalf("expected all flags false initially, got %+v", pre)
	}

	// 2. Mkdir both
	req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/mkdir", bytes.NewBufferString(`{"side":"both"}`))
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pre); err != nil {
		t.Fatalf("decode mkdir resp failed: %v", err)
	}
	if !pre.LocalExists || !pre.RemoteExists {
		t.Fatalf("expected both dirs to exist, got %+v", pre)
	}
	if _, err := os.Stat(localSyncDir); err != nil {
		t.Fatalf("expected local dir created on disk: %v", err)
	}

	// 3. Seed canaries
	req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/seed-canaries", nil)
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("seed-canaries expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pre); err != nil {
		t.Fatalf("decode seed resp failed: %v", err)
	}
	if !pre.LocalCanary || !pre.RemoteCanary {
		t.Fatalf("expected both canaries present, got %+v", pre)
	}
	if _, err := os.Stat(filepath.Join(localSyncDir, "RCLONE_TEST")); err != nil {
		t.Fatalf("expected local RCLONE_TEST created: %v", err)
	}
}

func TestOnboarding_NotFoundAndInvalidSide(t *testing.T) {
	srv, _, prof := setupOnboardingTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"list": []any{}})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/profiles/missing/onboarding/preflight", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/mkdir", bytes.NewBufferString(`{"side":"invalid"}`))
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
