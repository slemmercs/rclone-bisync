package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestOverlayTargetMatches(t *testing.T) {
	cases := []struct {
		target   string
		base     string
		expected bool
	}{
		{"myremote:path/to/folder", "myremote", true},
		{"myremote:", "myremote", true},
		{"myremote", "myremote", true},
		{" otherremote:folder ", "otherremote", true},
		{"otherremote:folder", "myremote", false},
		{"myremote_crypt:path", "myremote", false},
	}

	for _, c := range cases {
		got := overlayTargetMatches(c.target, c.base)
		if got != c.expected {
			t.Errorf("overlayTargetMatches(%q, %q) = %v; want %v", c.target, c.base, got, c.expected)
		}
	}
}

func TestFindDependentOverlays(t *testing.T) {
	t.Run("nil client returns error", func(t *testing.T) {
		svc := &RemoteWizardService{}
		_, err := svc.findDependentOverlays(context.Background(), "myremote")
		if err == nil {
			t.Fatal("expected error with nil client")
		}
	})

	t.Run("dump config success finds dependents", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/config/dump" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{
					"base_remote": {"type": "drive"},
					"enc_remote": {"type": "crypt", "remote": "base_remote:encrypted"},
					"hash_remote": {"type": "hasher", "remote": "enc_remote:"},
					"unrelated": {"type": "crypt", "remote": "other_remote:enc"}
				}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		svc := &RemoteWizardService{Client: rc}

		dependents, err := svc.findDependentOverlays(context.Background(), "base_remote")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(dependents) != 1 || dependents[0] != "enc_remote" {
			t.Fatalf("expected [enc_remote], got %v", dependents)
		}
	})

	t.Run("dump config failure falls back to list remotes", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/config/dump":
				http.Error(w, "dump unsupported", http.StatusInternalServerError)
			case "/config/listremotes":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"remotes": ["base_remote:", "enc_remote:", "other:"]}`))
			case "/config/get":
				w.Header().Set("Content-Type", "application/json")
				b, _ := io.ReadAll(r.Body)
				if strings.Contains(string(b), `"name":"enc_remote"`) || strings.Contains(string(b), `"enc_remote"`) {
					_, _ = w.Write([]byte(`{"remote": "base_remote:sub"}`))
				} else {
					_, _ = w.Write([]byte(`{"remote": "another:"}`))
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		svc := &RemoteWizardService{Client: rc}

		dependents, err := svc.findDependentOverlays(context.Background(), "base_remote")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(dependents) != 1 || dependents[0] != "enc_remote" {
			t.Fatalf("expected [enc_remote], got %v", dependents)
		}
	})

	t.Run("dump and list remotes failure returns error", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "error", http.StatusInternalServerError)
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		svc := &RemoteWizardService{Client: rc}

		_, err := svc.findDependentOverlays(context.Background(), "base_remote")
		if err == nil {
			t.Fatal("expected error when both dump and listremotes fail")
		}
	})
}

func TestApplyCryptOverlay(t *testing.T) {
	ctx := context.Background()

	t.Run("skip encryption if not requested", func(t *testing.T) {
		svc := &RemoteWizardService{}
		res := &models.CreateRemoteResult{Success: true}
		target, subpath, err := svc.applyCryptOverlay(ctx, models.CreateRemoteBridgeRequest{EncryptRemote: false}, "myremote", "sub", "actor", res)
		if err != nil || target != "myremote" || subpath != "sub" {
			t.Fatalf("unexpected result: target=%s, subpath=%s, err=%v", target, subpath, err)
		}
	})

	t.Run("skip encryption if crypt service nil", func(t *testing.T) {
		svc := &RemoteWizardService{}
		res := &models.CreateRemoteResult{Success: true}
		target, _, err := svc.applyCryptOverlay(ctx, models.CreateRemoteBridgeRequest{EncryptRemote: true, CryptPassword: "pass"}, "myremote", "", "actor", res)
		if err != nil || target != "myremote" {
			t.Fatalf("expected skip, got target=%s, err=%v", target, err)
		}
	})

	t.Run("skip encryption if password empty", func(t *testing.T) {
		svc := &RemoteWizardService{Crypt: &CryptService{}}
		res := &models.CreateRemoteResult{Success: true}
		target, _, err := svc.applyCryptOverlay(ctx, models.CreateRemoteBridgeRequest{EncryptRemote: true, CryptPassword: " "}, "myremote", "", "actor", res)
		if err != nil || target != "myremote" {
			t.Fatalf("expected skip, got target=%s, err=%v", target, err)
		}
	})

	t.Run("crypt overlay failure triggers rollback", func(t *testing.T) {
		var deleteCalled atomic.Bool
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/core/obscure":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"obscured": "obs123"}`))
			case "/config/create":
				http.Error(w, "create crypt failed", http.StatusBadRequest)
			case "/config/delete":
				deleteCalled.Store(true)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		cryptSvc := &CryptService{Client: rc}
		svc := &RemoteWizardService{Client: rc, Crypt: cryptSvc}
		res := &models.CreateRemoteResult{Success: true}
		req := models.CreateRemoteBridgeRequest{
			EncryptRemote: true,
			CryptPassword: "password123",
		}

		_, _, err := svc.applyCryptOverlay(ctx, req, "myremote", "subpath", "actor", res)
		if err == nil {
			t.Fatal("expected error when crypt wrap fails")
		}
		if res.Success {
			t.Fatal("expected res.Success to be false")
		}
		if !deleteCalled.Load() {
			t.Fatal("expected rollback delete to be called on base remote")
		}
	})

	t.Run("crypt overlay success returns new remote", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/core/obscure":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"obscured": "obs123"}`))
			case "/config/create":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		cryptSvc := &CryptService{Client: rc}
		svc := &RemoteWizardService{Client: rc, Crypt: cryptSvc}
		res := &models.CreateRemoteResult{Success: true}
		req := models.CreateRemoteBridgeRequest{
			EncryptRemote: true,
			CryptPassword: "password123",
		}

		target, subpath, err := svc.applyCryptOverlay(ctx, req, "myremote", "subpath", "actor", res)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if target != "myremote_crypt" || subpath != "" {
			t.Fatalf("expected target=myremote_crypt, subpath='', got %s, %s", target, subpath)
		}
	})
}

func TestApplyHasherOverlay(t *testing.T) {
	ctx := context.Background()

	t.Run("skip hasher if not requested", func(t *testing.T) {
		svc := &RemoteWizardService{}
		res := &models.CreateRemoteResult{Success: true}
		target, subpath, err := svc.applyHasherOverlay(ctx, models.CreateRemoteBridgeRequest{AccelerateHasher: false}, "base", "target", "sub", "actor", res)
		if err != nil || target != "target" || subpath != "sub" {
			t.Fatalf("unexpected result: target=%s, subpath=%s, err=%v", target, subpath, err)
		}
	})

	t.Run("skip hasher if hasher service nil", func(t *testing.T) {
		svc := &RemoteWizardService{}
		res := &models.CreateRemoteResult{Success: true}
		target, _, err := svc.applyHasherOverlay(ctx, models.CreateRemoteBridgeRequest{AccelerateHasher: true}, "base", "target", "", "actor", res)
		if err != nil || target != "target" {
			t.Fatalf("expected skip, got target=%s, err=%v", target, err)
		}
	})

	t.Run("hasher overlay failure triggers rollback", func(t *testing.T) {
		var deleteCount atomic.Int32
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/config/create":
				http.Error(w, "create hasher failed", http.StatusBadRequest)
			case "/config/delete":
				deleteCount.Add(1)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		hasherSvc := &HasherService{Client: rc}
		svc := &RemoteWizardService{Client: rc, Hasher: hasherSvc}
		res := &models.CreateRemoteResult{Success: true}
		req := models.CreateRemoteBridgeRequest{
			AccelerateHasher: true,
			EncryptRemote:    true,
		}

		_, _, err := svc.applyHasherOverlay(ctx, req, "mybase", "mybase_crypt", "", "actor", res)
		if err == nil {
			t.Fatal("expected error when hasher wrap fails")
		}
		if res.Success {
			t.Fatal("expected res.Success to be false")
		}
		if deleteCount.Load() != 2 {
			t.Fatalf("expected both base and intermediate remotes rolled back, got %d deletes", deleteCount.Load())
		}
	})

	t.Run("hasher overlay success", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/config/create" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer ts.Close()

		rc := client.NewRcloneClient(ts.URL, "", "")
		hasherSvc := &HasherService{Client: rc}
		svc := &RemoteWizardService{Client: rc, Hasher: hasherSvc}
		res := &models.CreateRemoteResult{Success: true}
		req := models.CreateRemoteBridgeRequest{
			AccelerateHasher: true,
			HasherHashes:     []string{"md5", "sha1"},
		}

		target, subpath, err := svc.applyHasherOverlay(ctx, req, "myremote", "myremote", "sub", "actor", res)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if target != "myremote_hasher" || subpath != "" {
			t.Fatalf("expected target=myremote_hasher, subpath='', got %s, %s", target, subpath)
		}
	})
}

func TestGetInt(t *testing.T) {
	if got := getInt(nil, "key"); got != 0 {
		t.Errorf("expected 0 for nil map, got %d", got)
	}
	m := map[string]interface{}{
		"float": float64(42),
		"int":   int(17),
		"int64": int64(99),
		"str":   "not an int",
	}
	if got := getInt(m, "missing"); got != 0 {
		t.Errorf("expected 0 for missing key, got %d", got)
	}
	if got := getInt(m, "float"); got != 42 {
		t.Errorf("expected 42 for float64, got %d", got)
	}
	if got := getInt(m, "int"); got != 17 {
		t.Errorf("expected 17 for int, got %d", got)
	}
	if got := getInt(m, "int64"); got != 99 {
		t.Errorf("expected 99 for int64, got %d", got)
	}
	if got := getInt(m, "str"); got != 0 {
		t.Errorf("expected 0 for default type, got %d", got)
	}
}
