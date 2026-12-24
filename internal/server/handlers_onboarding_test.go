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

func TestOnboarding_LocalOnlyAndErrorPaths(t *testing.T) {
	t.Run("expandOnboardingLocalPath cases", func(t *testing.T) {
		if _, err := expandOnboardingLocalPath("   "); err == nil {
			t.Fatal("expected error for empty local path")
		}
		home := t.TempDir()
		t.Setenv("HOME", home)
		got, err := expandOnboardingLocalPath("~")
		if err != nil || got != home {
			t.Fatalf("expected %q, got %q (err=%v)", home, got, err)
		}
		gotSub, err := expandOnboardingLocalPath("~/sub/dir")
		if err != nil || gotSub != filepath.Join(home, "sub", "dir") {
			t.Fatalf("expected subdir under home, got %q (err=%v)", gotSub, err)
		}
	})

	t.Run("service unavailable and remote errors", func(t *testing.T) {
		srv, localDir, prof := setupOnboardingTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/operations/mkdir":
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "permission denied"})
			case "/operations/list":
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "list failed"})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})

		// Mkdir remote failure -> 502
		req := httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/mkdir", bytes.NewBufferString(`{"side":"remote"}`))
		rec := httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 on remote mkdir failure, got %d", rec.Code)
		}

		// Mkdir default side ("") fails on remote too when remote fails.
		req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/mkdir", bytes.NewBufferString(`{}`))
		rec = httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 on default both mkdir, got %d", rec.Code)
		}

		// Seed canaries with nil CanaryService -> 503
		origCanary := srv.CanaryService
		srv.CanaryService = nil
		req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/seed-canaries", nil)
		rec = httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 without CanaryService, got %d", rec.Code)
		}

		// Mkdir remote with nil CanaryService -> 503
		req = httptest.NewRequest(http.MethodPost, "/api/profiles/"+prof.ID+"/onboarding/mkdir", bytes.NewBufferString(`{"side":"remote"}`))
		rec = httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 without CanaryService client, got %d", rec.Code)
		}
		srv.CanaryService = origCanary

		// Preflight with nil ProfileService -> 503
		origProf := srv.ProfileService
		srv.ProfileService = nil
		req = httptest.NewRequest(http.MethodGet, "/api/profiles/"+prof.ID+"/onboarding/preflight", nil)
		rec = httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 without ProfileService, got %d", rec.Code)
		}
		srv.ProfileService = origProf

		// Preflight for local-only profile mirrors local flags
		localProf := &profiles.Profile{
			ID: "prof_local_only", Name: "Local Only", LocalPath: localDir, Remote: "local", RemotePath: localDir,
		}
		pre := srv.buildOnboardingPreflight(httptest.NewRequest(http.MethodGet, "/", nil), localProf)
		if pre.RemoteExists != pre.LocalExists || pre.RemoteCanary != pre.LocalCanary {
			t.Fatalf("expected local remote flags mirrored, got %+v", pre)
		}
	})
}
