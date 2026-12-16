package server

import (
	"bytes"
	"embed"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
)

func TestHandlersAuth_RemoteNameValidation(t *testing.T) {
	cfg := &config.Config{}
	authSvc := remoteauth.NewRemoteAuthService(cfg, nil, nil)
	srv := NewServer(cfg, nil, embed.FS{})
	srv.AuthService = authSvc

	invalidRemotes := []string{
		"--flag-inject",
		"-bad",
		"remote/../../etc",
		"remote;rm",
		".hidden",
		strings.Repeat("x", 65),
	}

	for _, invalidName := range invalidRemotes {
		escapedPath := url.PathEscape(invalidName)
		escapedQuery := url.QueryEscape(invalidName)

		t.Run("reconnect with "+invalidName, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/"+escapedPath+"/reconnect", nil)
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
			}
		})

		t.Run("cancel with "+invalidName, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/"+escapedPath+"/reconnect/cancel", nil)
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
			}
		})

		t.Run("credentials with "+invalidName, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/"+escapedPath+"/credentials", strings.NewReader(`{"client_id":"abc"}`))
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
			}
		})

		t.Run("validate with "+invalidName, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/"+escapedPath+"/validate", nil)
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
			}
		})

		t.Run("auth check with "+invalidName, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/auth/check?remote="+escapedQuery, nil)
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
			}
		})
	}
}

func TestHandlersAuth_BoundedJSONAndStrictFields(t *testing.T) {
	cfg := &config.Config{}
	authSvc := remoteauth.NewRemoteAuthService(cfg, nil, nil)
	srv := NewServer(cfg, nil, embed.FS{})
	srv.AuthService = authSvc

	// 1. Unknown fields rejected
	reqUnknown := httptest.NewRequest(http.MethodPost, "/api/remotes/myremote/credentials", strings.NewReader(`{"client_id":"abc","unknown_field":"evil"}`))
	reqUnknown.Header.Set("X-Dashboard-Request", "1")
	recUnknown := httptest.NewRecorder()
	srv.ServeHTTP(recUnknown, reqUnknown)
	if recUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown fields, got %d", recUnknown.Code)
	}

	// 2. Oversized body (>1MB) rejected
	oversizedBody := `{"client_id":"` + strings.Repeat("A", 1<<20+100) + `"}`
	reqOversized := httptest.NewRequest(http.MethodPost, "/api/remotes/myremote/credentials", strings.NewReader(oversizedBody))
	reqOversized.Header.Set("X-Dashboard-Request", "1")
	recOversized := httptest.NewRecorder()
	srv.ServeHTTP(recOversized, reqOversized)
	if recOversized.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for oversized payload, got %d", recOversized.Code)
	}
}

func TestHandlersAuth_NilServices(t *testing.T) {
	cfg := &config.Config{}
	srv := NewServer(cfg, nil, embed.FS{})
	srv.AuthService = nil
	srv.TelemetryService = nil

	// GET /api/remotes without TelemetryService
	reqRemotes := httptest.NewRequest(http.MethodGet, "/api/remotes", nil)
	recRemotes := httptest.NewRecorder()
	srv.ServeHTTP(recRemotes, reqRemotes)
	if recRemotes.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with empty summary, got %d", recRemotes.Code)
	}

	// GET /api/remotes/auth without AuthService
	reqAuth := httptest.NewRequest(http.MethodGet, "/api/remotes/auth", nil)
	recAuth := httptest.NewRecorder()
	srv.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with empty response, got %d", recAuth.Code)
	}

	// POST /api/remotes/drive/reconnect without AuthService
	reqReconnect := httptest.NewRequest(http.MethodPost, "/api/remotes/drive/reconnect", nil)
	reqReconnect.Header.Set("X-Dashboard-Request", "1")
	recReconnect := httptest.NewRecorder()
	srv.ServeHTTP(recReconnect, reqReconnect)
	if recReconnect.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when AuthService is nil, got %d", recReconnect.Code)
	}
}

func TestHandlersDedupe_ConcurrentLazyInit_Race(t *testing.T) {
	cfg := &config.Config{}
	srv := NewServer(cfg, nil, embed.FS{})
	// Ensure DedupeService starts nil to test concurrent lazy initialization
	srv.DedupeService = nil

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe/batch", strings.NewReader(`{"remote":"gdrive","actions":[]}`))
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
		}()
	}
	wg.Wait()

	if srv.DedupeService == nil {
		t.Fatal("expected DedupeService to be lazily initialized")
	}

	// Test unknown fields on dedupe batch
	reqUnknown := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe/batch", strings.NewReader(`{"remote":"gdrive","unknown_field":1}`))
	reqUnknown.Header.Set("X-Dashboard-Request", "1")
	recUnknown := httptest.NewRecorder()
	srv.ServeHTTP(recUnknown, reqUnknown)
	if recUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown fields on dedupe batch, got %d", recUnknown.Code)
	}
}

func TestHandlersCoreAndEncryption_BoundedJSON(t *testing.T) {
	cfg := &config.Config{}
	srv := NewServer(cfg, nil, embed.FS{})

	// 1. Bandwidth limit with unknown field
	reqBandwidth := httptest.NewRequest(http.MethodPost, "/api/core/bwlimit", strings.NewReader(`{"rate":"10M","unknown":"field"}`))
	reqBandwidth.Header.Set("X-Dashboard-Request", "1")
	recBandwidth := httptest.NewRecorder()
	srv.ServeHTTP(recBandwidth, reqBandwidth)
	if recBandwidth.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown fields in bandwidth limit, got %d", recBandwidth.Code)
	}

	// 2. Encryption set password with unknown field
	reqSetEnc := httptest.NewRequest(http.MethodPost, "/api/config/encryption/set", strings.NewReader(`{"password":"test","unknown":"field"}`))
	reqSetEnc.Header.Set("X-Dashboard-Request", "1")
	recSetEnc := httptest.NewRecorder()
	srv.ServeHTTP(recSetEnc, reqSetEnc)
	if recSetEnc.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown fields in set password, got %d", recSetEnc.Code)
	}

	// 3. Encryption remove password with unknown field
	reqRemEnc := httptest.NewRequest(http.MethodPost, "/api/config/encryption/remove", strings.NewReader(`{"password":"test","unknown":"field"}`))
	reqRemEnc.Header.Set("X-Dashboard-Request", "1")
	recRemEnc := httptest.NewRecorder()
	srv.ServeHTTP(recRemEnc, reqRemEnc)
	if recRemEnc.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown fields in remove password, got %d", recRemEnc.Code)
	}

	// 4. Save daemon passphrase with unknown field
	reqSavePass := httptest.NewRequest(http.MethodPost, "/api/config/encryption/save-passphrase", strings.NewReader(`{"password":"test","unknown":"field"}`))
	reqSavePass.Header.Set("X-Dashboard-Request", "1")
	recSavePass := httptest.NewRecorder()
	srv.ServeHTTP(recSavePass, reqSavePass)
	if recSavePass.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown fields in daemon passphrase, got %d", recSavePass.Code)
	}

	// 5. Oversized body on core bandwidth limit (>1MB)
	oversized := `{"rate":"` + strings.Repeat("9", 1<<20+100) + `"}`
	reqOversized := httptest.NewRequest(http.MethodPost, "/api/core/bwlimit", bytes.NewBufferString(oversized))
	reqOversized.Header.Set("X-Dashboard-Request", "1")
	recOversized := httptest.NewRecorder()
	srv.ServeHTTP(recOversized, reqOversized)
	if recOversized.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for oversized bandwidth body, got %d", recOversized.Code)
	}
}

