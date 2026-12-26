package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func newCleanupTestServer(t *testing.T, handler http.HandlerFunc) (*Server, *services.AuditService) {
	t.Helper()
	rcSrv := httptest.NewServer(handler)
	t.Cleanup(rcSrv.Close)

	dir := t.TempDir()
	cfg := &config.Config{
		RCAPIURL:    rcSrv.URL,
		RemotePath:  "gdrive:",
		LocalPath:   dir,
		AuditDBPath: dir + "/audit.db",
	}
	container, err := app.NewContainer(cfg)
	if err != nil {
		t.Fatalf("NewContainer failed: %v", err)
	}
	container.Client = client.NewRcloneClient(rcSrv.URL, "", "")
	if container.TelemetryService != nil {
		container.TelemetryService.Client = container.Client
	}
	srv := NewServerWithContainer(container, nil)
	return srv, srv.AuditService
}

func TestHandleRemoteCleanup_Success(t *testing.T) {
	var cleanupFS atomic.Value
	var aboutCalls atomic.Int32
	srv, auditSvc := newCleanupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []string{"gdrive"}})
		case "/operations/about":
			n := aboutCalls.Add(1)
			trashed := 2048.0
			if n > 1 {
				trashed = 0.0
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 10000.0, "used": 4000.0, "free": 6000.0, "trashed": trashed})
		case "/operations/cleanup":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			cleanupFS.Store(body["fs"])
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	req := httptest.NewRequest(http.MethodPost, "/api/remotes/gdrive/cleanup", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp models.RemoteCleanupResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !resp.OK || resp.Remote != "gdrive" || resp.TrashedBytesBefore != 2048 || resp.TrashedBytesAfter != 0 {
		t.Fatalf("unexpected cleanup response: %+v", resp)
	}
	if got := cleanupFS.Load(); got != "gdrive:" {
		t.Fatalf("expected cleanup fs \"gdrive:\", got %v", got)
	}
	if auditSvc != nil {
		records, _, err := auditSvc.Query(audit.Filter{Limit: 10})
		if err != nil {
			t.Fatalf("Query failed: %v", err)
		}
		if len(records) == 0 || records[0].Action != audit.ActionRemoteCleanedUp {
			t.Fatalf("expected ActionRemoteCleanedUp audit record, got %+v", records)
		}
	}
}

func TestHandleRemoteCleanup_UnknownRemoteRejected(t *testing.T) {
	var cleanupCalled atomic.Bool
	srv, _ := newCleanupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []string{"gdrive"}})
		case "/operations/cleanup":
			cleanupCalled.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})

	req := httptest.NewRequest(http.MethodPost, "/api/remotes/unknown/cleanup", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	if cleanupCalled.Load() {
		t.Fatal("operations/cleanup must not be called for unknown remote")
	}
}

func TestHandleRemoteCleanup_InvalidNameRejected(t *testing.T) {
	srv, _ := newCleanupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/remotes/bad:path/cleanup", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRemoteCleanup_ConcurrentLocked(t *testing.T) {
	srv, _ := newCleanupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	if !acquireRemoteCleanupLock("busy") {
		t.Fatal("expected to acquire lock")
	}
	defer releaseRemoteCleanupLock("busy")

	// Still need listremotes to pass existence check
	rcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/listremotes" {
			_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []string{"busy"}})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer rcSrv.Close()
	srv.Container.Client = client.NewRcloneClient(rcSrv.URL, "", "")

	req := httptest.NewRequest(http.MethodPost, "/api/remotes/busy/cleanup", nil)
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict when cleanup already running, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExtractTrashedBytes(t *testing.T) {
	tests := []struct {
		name  string
		about map[string]interface{}
		want  int64
	}{
		{name: "nil map", about: nil, want: 0},
		{name: "missing key", about: map[string]interface{}{"free": 100}, want: 0},
		{name: "float64 positive", about: map[string]interface{}{"trashed": float64(4096)}, want: 4096},
		{name: "float64 zero", about: map[string]interface{}{"trashed": float64(0)}, want: 0},
		{name: "int64 positive", about: map[string]interface{}{"trashed": int64(2048)}, want: 2048},
		{name: "int positive", about: map[string]interface{}{"trashed": int(1024)}, want: 1024},
		{name: "negative ignored", about: map[string]interface{}{"trashed": int(-5)}, want: 0},
		{name: "unsupported type", about: map[string]interface{}{"trashed": "512"}, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractTrashedBytes(tc.about); got != tc.want {
				t.Fatalf("extractTrashedBytes() = %d, want %d", got, tc.want)
			}
		})
	}
}
