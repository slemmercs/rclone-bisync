package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	mcpserver "github.com/mark3labs/mcp-go/server"
	bisyncmcp "github.com/slemmercs/rclone-bisync/internal/mcp"
)

type stubMCPConfig struct {
	sseStatus  int
	serverName string
	toolsCount int
	wantAPIKey string
}

func newStubMCPServer(t *testing.T, cfg stubMCPConfig) *httptest.Server {
	t.Helper()
	if cfg.sseStatus == 0 {
		cfg.sseStatus = http.StatusOK
	}
	if cfg.serverName == "" {
		cfg.serverName = "bisync-hub"
	}

	var mu sync.Mutex
	var eventCh chan string

	mux := http.NewServeMux()
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		if cfg.wantAPIKey != "" && r.Header.Get("X-API-Key") != cfg.wantAPIKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if cfg.sseStatus != http.StatusOK {
			http.Error(w, "bad status", cfg.sseStatus)
			return
		}

		ch := make(chan string, 16)
		mu.Lock()
		eventCh = ch
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /message\n\n")
		flusher.Flush()

		for {
			select {
			case msg := <-ch:
				_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", msg)
				flusher.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})

	mux.HandleFunc("/message", func(w http.ResponseWriter, r *http.Request) {
		if cfg.wantAPIKey != "" && r.Header.Get("X-API-Key") != cfg.wantAPIKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		mu.Lock()
		ch := eventCh
		mu.Unlock()

		switch req.Method {
		case "initialize":
			ch <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"serverInfo":{"name":%q}}}`, req.ID, cfg.serverName)
		case "notifications/initialized":
			// Read-only notification; no response event.
		case "tools/list":
			tools := make([]map[string]string, cfg.toolsCount)
			for i := range tools {
				tools[i] = map[string]string{"name": fmt.Sprintf("tool_%d", i)}
			}
			b, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"tools": tools},
			})
			ch <- string(b)
		case "resources/list":
			b, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"resources": []map[string]string{{"uri": "bisync://status"}}},
			})
			ch <- string(b)
		default:
			http.Error(w, "unexpected method: "+req.Method, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})

	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestRun_AgainstRealMCPServer(t *testing.T) {
	srv, err := bisyncmcp.NewServer(nil, bisyncmcp.ServerConfig{
		Version:  "smoke-test",
		ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	sseSrv := mcpserver.NewSSEServer(srv.MCPServer())
	ts := httptest.NewServer(sseSrv)
	t.Cleanup(func() {
		_ = sseSrv.Shutdown(context.Background())
		ts.Close()
	})

	if err := run(ts.URL+"/sse", "", 5*time.Second); err != nil {
		t.Fatalf("mcpsmoke failed against real internal/mcp SSE server: %v", err)
	}
}

func TestRun_SuccessWithAPIKey(t *testing.T) {
	ts := newStubMCPServer(t, stubMCPConfig{
		serverName: "bisync-hub",
		toolsCount: 2,
		wantAPIKey: "secret-key",
	})
	if err := run(ts.URL+"/sse", "secret-key", 5*time.Second); err != nil {
		t.Fatalf("expected smoke test to pass, got: %v", err)
	}
}

func TestRun_ErrorCases(t *testing.T) {
	cases := []struct {
		name    string
		cfg     stubMCPConfig
		apiKey  string
		wantErr string
	}{
		{
			name:    "non-200 SSE status",
			cfg:     stubMCPConfig{sseStatus: http.StatusServiceUnavailable},
			wantErr: "HTTP 503",
		},
		{
			name:    "missing api key",
			cfg:     stubMCPConfig{wantAPIKey: "expected"},
			apiKey:  "wrong",
			wantErr: "HTTP 401",
		},
		{
			name:    "unexpected serverInfo.name",
			cfg:     stubMCPConfig{serverName: "other-server", toolsCount: 1},
			wantErr: "unexpected serverInfo.name",
		},
		{
			name:    "zero tools returned",
			cfg:     stubMCPConfig{serverName: "bisync-hub", toolsCount: 0},
			wantErr: "0 tools",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := newStubMCPServer(t, tc.cfg)
			err := run(ts.URL+"/sse", tc.apiKey, 5*time.Second)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestRunMutateSuite_LifecycleAndSafety(t *testing.T) {
	var createdID string
	var deleted bool
	var staged bool
	issuedToken := "tok-123"

	caller := func(name string, args map[string]any) (string, bool, error) {
		switch name {
		case "bisync_list_profiles":
			if deleted {
				return `{"profiles":[{"id":"prof_sandbox","remote":"testremote","local_path":"/tmp/local"},{"id":"prof_backup","remote":"backup_remote","local_path":"/tmp/projects"}]}`, false, nil
			}
			if createdID != "" {
				return fmt.Sprintf(`{"profiles":[{"id":"prof_sandbox","remote":"testremote","local_path":"/tmp/local"},{"id":"prof_backup","remote":"backup_remote","local_path":"/tmp/projects"},{"id":%q}]}`, createdID), false, nil
			}
			return `{"profiles":[{"id":"prof_sandbox","remote":"testremote","local_path":"/tmp/local"},{"id":"prof_backup","remote":"backup_remote","local_path":"/tmp/projects"}]}`, false, nil
		case "bisync_create_profile":
			createdID = "prof_temp"
			return `{"id":"prof_temp","name":"mcpsmoke-temp"}`, false, nil
		case "bisync_update_profile":
			return fmt.Sprintf(`{"id":%q,"name":%q}`, args["profile_id"], args["name"]), false, nil
		case "bisync_delete_profile":
			tok, _ := args["confirmation_token"].(string)
			if tok == "" {
				return fmt.Sprintf(`{"status":"confirmation_required","token":%q}`, issuedToken), false, nil
			}
			if tok != issuedToken {
				return "invalid token", true, nil
			}
			deleted = true
			return `{"status":"success"}`, false, nil
		case "bisync_delete_item":
			if args["path"] == "RCLONE_TEST" {
				return "canary protected", true, nil
			}
			tok, _ := args["confirmation_token"].(string)
			if tok == "" {
				return `{"status":"confirmation_required","token":"tok-del-item"}`, false, nil
			}
			return `{"status":"success"}`, false, nil
		case "bisync_inspect_conflict_session":
			return `{"active":true,"session":{"id":"rev-sandbox-2026","profile_id":"prof_sandbox","deletions":[{"id":"del-cand-1"}]}}`, false, nil
		case "bisync_resolve_review":
			execFlag, _ := args["execute"].(bool)
			if execFlag {
				if !staged {
					return "no staged decisions found", true, nil
				}
				return `{"status":"confirmation_required","token":"tok-rev"}`, false, nil
			}
			staged = true
			return `{"status":"success","staged":1}`, false, nil
		case "bisync_trigger_sync":
			if args["profile_id"] == "prof_sandbox" {
				return "sync blocked by active review session", true, nil
			}
			resync, _ := args["resync"].(bool)
			dryRun, _ := args["dry_run"].(bool)
			if resync && !dryRun {
				return `{"status":"confirmation_required","token":"tok-resync"}`, false, nil
			}
			return `{"status":"success"}`, false, nil
		case "bisync_rollback_profile":
			tok, _ := args["confirmation_token"].(string)
			if tok == "" {
				return `{"status":"confirmation_required","token":"tok-rb"}`, false, nil
			}
			return `{"status":"success"}`, false, nil
		case "bisync_mkdir", "bisync_copy_item", "bisync_move_item":
			return `{"status":"success"}`, false, nil
		case "bisync_explore_path":
			return `{"items":[{"name":"sample.txt","is_dir":false}]}`, false, nil
		case "bisync_purge_dir":
			tok, _ := args["confirmation_token"].(string)
			if tok == "" {
				return `{"status":"confirmation_required","token":"tok-purge"}`, false, nil
			}
			return `{"status":"success"}`, false, nil
		case "bisync_create_remote", "bisync_create_crypt_remote":
			return `{"status":"success"}`, false, nil
		case "bisync_delete_remote":
			tok, _ := args["confirmation_token"].(string)
			if tok == "" {
				return `{"status":"confirmation_required","token":"tok-rem"}`, false, nil
			}
			return `{"status":"success"}`, false, nil
		case "bisync_hasher_command":
			return "not a hasher remote", true, nil
		case "bisync_dedupe_by_hash":
			if args["mode"] == "list" {
				return `{"status":"success","duplicates":[]}`, false, nil
			}
			return `{"status":"confirmation_required","token":"tok-dedupe"}`, false, nil
		case "bisync_simulate_filters", "bisync_verify_integrity":
			return `{"status":"success"}`, false, nil
		default:
			return "unexpected tool: " + name, true, nil
		}
	}

	if err := runMutateSuite(caller); err != nil {
		t.Fatalf("expected runMutateSuite to pass, got: %v", err)
	}
	if !deleted {
		t.Fatalf("expected temporary profile to be deleted")
	}
	if !staged {
		t.Fatalf("expected review candidate to be staged")
	}
}
