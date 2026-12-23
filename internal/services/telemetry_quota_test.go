package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
)

func TestQuota_FsInfoSkipsAboutWhenUnsupported(t *testing.T) {
	var aboutCalls atomic.Int32
	rcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/listremotes":
			_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []string{"s3mock"}})
		case "/config/get":
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "s3"})
		case "/operations/fsinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"Features": map[string]any{"About": false}})
		case "/operations/about":
			aboutCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer rcSrv.Close()

	svc := NewTelemetryService(&config.Config{}, client.NewRcloneClient(rcSrv.URL, "", ""))
	resp, err := svc.GetRemotesSummaryCached(context.Background(), true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if aboutCalls.Load() != 0 {
		t.Fatalf("expected operations/about to be skipped when Features.About is false, got %d calls", aboutCalls.Load())
	}
	if len(resp.Remotes) != 1 || resp.Remotes[0]["quota_status"] != "unsupported" {
		t.Fatalf("expected quota_status=unsupported, got %+v", resp.Remotes)
	}
}

func TestQuota_CacheUnmeteredAndErrorTTL(t *testing.T) {
	var aboutCalls atomic.Int32
	mode := "ok"
	var modeMu sync.Mutex

	rcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/operations/about":
			aboutCalls.Add(1)
			modeMu.Lock()
			cur := mode
			modeMu.Unlock()
			switch cur {
			case "ok":
				_ = json.NewEncoder(w).Encode(map[string]any{"total": 1000, "used": 250, "free": 750})
			case "unmetered":
				_ = json.NewEncoder(w).Encode(map[string]any{"used": 120})
			case "error":
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "rate limited"})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer rcSrv.Close()

	svc := NewTelemetryService(&config.Config{}, client.NewRcloneClient(rcSrv.URL, "", ""))
	fsinfo := map[string]any{"Features": map[string]any{"About": true}}

	// Concurrent singleflight coalescing on cold cache
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry := svc.fetchRemoteQuota(context.Background(), "gdrive", fsinfo, false)
			if entry.Status != "ok" {
				t.Errorf("expected status ok, got %q", entry.Status)
			}
		}()
	}
	wg.Wait()
	if aboutCalls.Load() != 1 {
		t.Fatalf("expected singleflight to coalesce into 1 call, got %d", aboutCalls.Load())
	}

	// Unmetered detection on forceRefresh
	modeMu.Lock()
	mode = "unmetered"
	modeMu.Unlock()
	entry := svc.fetchRemoteQuota(context.Background(), "gdrive", fsinfo, true)
	if entry.Status != "unmetered" {
		t.Fatalf("expected unmetered, got %q", entry.Status)
	}

	// Error status cached
	modeMu.Lock()
	mode = "error"
	modeMu.Unlock()
	entry = svc.fetchRemoteQuota(context.Background(), "gdrive", fsinfo, true)
	if entry.Status != "error" || entry.Error == "" {
		t.Fatalf("expected error status with message, got %+v", entry)
	}
	callsBefore := aboutCalls.Load()
	_ = svc.fetchRemoteQuota(context.Background(), "gdrive", fsinfo, false)
	if aboutCalls.Load() != callsBefore {
		t.Fatalf("expected error TTL cache hit without calling /operations/about again")
	}
}
