package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCleanupRemoteAndDumpConfig(t *testing.T) {
	statusCode := http.StatusOK
	dumpBody := `{"gdrive":{"type":"drive"}}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statusCode)
		switch r.URL.Path {
		case "/operations/cleanup":
			_, _ = w.Write([]byte(`{}`))
		case "/config/dump":
			_, _ = w.Write([]byte(dumpBody))
		case "/config/get":
			_, _ = w.Write([]byte(`{"type":"drive","client_id":"cid","scope":"drive","client_secret":"sec","token":"{\"expiry\":\"2030-01-01T00:00:00Z\"}"}`))
		}
	}))
	defer ts.Close()

	cl := NewRcloneClient(ts.URL, "", "")
	ctx := context.Background()

	// Invalid remote names rejected locally.
	for _, bad := range []string{"", "   ", "a/b", "a:b", "a\\b"} {
		if err := cl.CleanupRemote(ctx, bad); err == nil {
			t.Fatalf("expected CleanupRemote(%q) to fail", bad)
		}
	}
	if err := cl.CleanupRemote(ctx, "gdrive:"); err != nil {
		t.Fatalf("expected CleanupRemote OK, got %v", err)
	}

	dump, err := cl.DumpConfig(ctx)
	if err != nil || dump["gdrive"]["type"] != "drive" {
		t.Fatalf("unexpected DumpConfig result: %+v err=%v", dump, err)
	}

	authCfg, err := cl.GetRemoteAuthConfig(ctx, "gdrive:")
	if err != nil || authCfg["has_client_secret"] != true {
		t.Fatalf("unexpected GetRemoteAuthConfig: %+v err=%v", authCfg, err)
	}

	// Invalid JSON on DumpConfig.
	dumpBody = "{bad"
	if _, err := cl.DumpConfig(ctx); err == nil {
		t.Fatal("expected DumpConfig error on invalid JSON")
	}

	// RC error status.
	statusCode = http.StatusInternalServerError
	dumpBody = `{"error":"boom"}`
	if err := cl.CleanupRemote(ctx, "gdrive"); err == nil {
		t.Fatal("expected CleanupRemote error on 500")
	}
	if _, err := cl.DumpConfig(ctx); err == nil {
		t.Fatal("expected DumpConfig error on 500")
	}
	if _, err := cl.GetRemoteAuthConfig(ctx, "gdrive"); err == nil {
		t.Fatal("expected GetRemoteAuthConfig error on 500")
	}
}
