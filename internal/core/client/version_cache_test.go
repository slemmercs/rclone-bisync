package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVersionCache_HitRefreshAndInvalidate(t *testing.T) {
	// Arrange
	var calls atomic.Int32
	versions := []string{"v1.68.0", "v1.69.0", "v1.70.0"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/core/version" {
			http.NotFound(w, r)
			return
		}
		idx := int(calls.Add(1) - 1)
		if idx >= len(versions) {
			idx = len(versions) - 1
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": versions[idx]})
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")

	// Act & Assert — miss then hit on same execute_id
	if got := c.RcloneVersion(context.Background(), "exec-1"); got != "v1.68.0" {
		t.Fatalf("expected v1.68.0, got %q", got)
	}
	if got := c.RcloneVersion(context.Background(), "exec-1"); got != "v1.68.0" {
		t.Fatalf("expected cached v1.68.0, got %q", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 /core/version call, got %d", calls.Load())
	}

	// Act & Assert — refresh when execute_id changes
	if got := c.RcloneVersion(context.Background(), "exec-2"); got != "v1.69.0" {
		t.Fatalf("expected refreshed v1.69.0 on execute_id change, got %q", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 /core/version calls, got %d", calls.Load())
	}

	// Act & Assert — refresh after InvalidateVersionCache
	c.InvalidateVersionCache()
	if got := c.RcloneVersion(context.Background(), "exec-2"); got != "v1.70.0" {
		t.Fatalf("expected refreshed v1.70.0 after invalidate, got %q", got)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 /core/version calls, got %d", calls.Load())
	}
}

func TestVersionCache_ConcurrentSingleflightNoDeadlock(t *testing.T) {
	// Arrange
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(25 * time.Millisecond)
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "v1.69.1"})
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")

	// Act — fire 12 concurrent lookups for the same execute_id while also reading cache
	var wg sync.WaitGroup
	results := make([]string, 12)
	for i := 0; i < len(results); i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = c.RcloneVersion(context.Background(), "exec-concurrent")
		}(i)
	}
	// Verify mutex is not held during HTTP I/O
	if _, ok := c.verCache.get("exec-concurrent"); ok {
		t.Fatal("expected cache miss while in-flight")
	}
	wg.Wait()

	// Assert
	for i, r := range results {
		if r != "v1.69.1" {
			t.Errorf("goroutine %d got %q, want v1.69.1", i, r)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected singleflight to coalesce into 1 HTTP call, got %d", got)
	}
}

func TestVersionCache_FailSoft(t *testing.T) {
	t.Run("nil client", func(t *testing.T) {
		var c *RcloneClient
		c.InvalidateVersionCache()
		if got := c.RcloneVersion(context.Background(), "exec-1"); got != "" {
			t.Fatalf("expected empty version for nil client, got %q", got)
		}
	})

	t.Run("http 500 returns empty string", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		c := NewRcloneClient(srv.URL, "", "")
		if got := c.RcloneVersion(context.Background(), "exec-err"); got != "" {
			t.Fatalf("expected empty version on HTTP 500, got %q", got)
		}
	})

	t.Run("invalid json returns empty string", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("{not-json"))
		}))
		defer srv.Close()

		c := NewRcloneClient(srv.URL, "", "")
		if got := c.RcloneVersion(context.Background(), "exec-badjson"); got != "" {
			t.Fatalf("expected empty version on invalid JSON, got %q", got)
		}
	})
}
