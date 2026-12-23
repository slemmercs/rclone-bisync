package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
)

func handleJSONRPC(t *testing.T, srv *Server, payload string) map[string]any {
	t.Helper()
	raw := srv.MCPServer().HandleMessage(context.Background(), json.RawMessage(payload))
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("failed to marshal HandleMessage response: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("failed to unmarshal HandleMessage response %q: %v", string(data), err)
	}
	return out
}

func TestMCPProtocol_InitializeAndToolsListSchema(t *testing.T) {
	srv, err := NewServer(nil, ServerConfig{
		Version:             "v2.0.0-test",
		RequireConfirmation: true,
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	// 1. initialize handshake
	initResp := handleJSONRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"protocol-test","version":"1.0"}}}`)
	result, ok := initResp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected initialize result object, got %#v", initResp)
	}
	serverInfo, _ := result["serverInfo"].(map[string]any)
	if serverInfo["name"] != "bisync-hub" {
		t.Fatalf("expected serverInfo.name=bisync-hub, got %#v", serverInfo)
	}
	if _, ok := result["capabilities"].(map[string]any); !ok {
		t.Fatalf("expected capabilities object in initialize response, got %#v", result)
	}

	// 2. tools/list schema integrity
	listResp := handleJSONRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	listRes, ok := listResp["result"].(map[string]any)
	if !ok {
		t.Fatalf("expected tools/list result object, got %#v", listResp)
	}
	tools, ok := listRes["tools"].([]any)
	if !ok || len(tools) == 0 {
		t.Fatalf("expected non-empty tools list, got %#v", listRes)
	}

	seen := make(map[string]bool, len(tools))
	for _, rawTool := range tools {
		tool, ok := rawTool.(map[string]any)
		if !ok {
			t.Fatalf("tool entry is not an object: %#v", rawTool)
		}
		name, _ := tool["name"].(string)
		if name == "" {
			t.Fatalf("tool missing name: %#v", tool)
		}
		if seen[name] {
			t.Fatalf("duplicate tool name %q", name)
		}
		seen[name] = true

		desc, _ := tool["description"].(string)
		if strings.TrimSpace(desc) == "" {
			t.Fatalf("tool %q missing description", name)
		}

		schema, ok := tool["inputSchema"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q missing inputSchema object", name)
		}
		if schema["type"] != "object" {
			t.Fatalf("tool %q inputSchema.type must be 'object', got %#v", name, schema["type"])
		}
	}
}

func TestMCPProtocol_MalformedAndUnknownRequests(t *testing.T) {
	srv, err := NewServer(nil, ServerConfig{})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	badJSON := handleJSONRPC(t, srv, `{not-valid-json`)
	if badJSON["error"] == nil {
		t.Fatalf("expected JSON-RPC error for malformed payload, got %#v", badJSON)
	}

	unknownMethod := handleJSONRPC(t, srv, `{"jsonrpc":"2.0","id":10,"method":"nonexistent/method","params":{}}`)
	errObj, ok := unknownMethod["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error object for unknown method, got %#v", unknownMethod)
	}
	if code, _ := errObj["code"].(float64); code != -32601 {
		t.Fatalf("expected method-not-found code -32601, got %#v", errObj)
	}

	unknownTool := handleJSONRPC(t, srv, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"does_not_exist","arguments":{}}}`)
	if unknownTool["error"] == nil {
		res, _ := unknownTool["result"].(map[string]any)
		if isErr, _ := res["isError"].(bool); !isErr {
			t.Fatalf("expected error or isError=true for unknown tool, got %#v", unknownTool)
		}
	}
}

func TestMCPProtocol_ConfirmationGateAndSecretRedaction(t *testing.T) {
	ctr := &app.Container{
		Config: &config.Config{
			RCPass:         "SUPER_SECRET_RC_PASS_999",
			WebhookHeaders: "Authorization: Bearer SUPER_SECRET_WEBHOOK_888",
		},
	}
	srv, err := NewServer(ctr, ServerConfig{
		RequireConfirmation: true,
		APIKey:              "test-api-key",
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	// Secret redaction check on config read tool
	cfgResp := handleJSONRPC(t, srv, `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"bisync_get_config","arguments":{}}}`)
	rawCfg, _ := json.Marshal(cfgResp)
	if strings.Contains(string(rawCfg), "SUPER_SECRET_RC_PASS_999") || strings.Contains(string(rawCfg), "SUPER_SECRET_WEBHOOK_888") {
		t.Fatalf("secret leaked in bisync_get_config response: %s", string(rawCfg))
	}

	// Destructive ticket gate: invalid ticket must be rejected
	if _, err := srv.TicketManager().ConsumeTicket("bogus-ticket", "delete_file", "remote:file.txt"); err == nil {
		t.Fatalf("expected bogus confirmation ticket to be rejected")
	}

	// SSE transport hardening
	secHandler := srv.wrapSSESecurity(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, tc := range []struct {
		name string
		host string
		sfs  string
		key  string
		want int
	}{
		{"evil_host", "evil.example.com", "", "test-api-key", http.StatusForbidden},
		{"cross_site", "127.0.0.1:8081", "cross-site", "test-api-key", http.StatusForbidden},
		{"missing_key", "127.0.0.1:8081", "", "", http.StatusUnauthorized},
		{"authorized", "127.0.0.1:8081", "same-origin", "test-api-key", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/sse", nil)
			req.Host = tc.host
			if tc.sfs != "" {
				req.Header.Set("Sec-Fetch-Site", tc.sfs)
			}
			if tc.key != "" {
				req.Header.Set("X-API-Key", tc.key)
			}
			w := httptest.NewRecorder()
			secHandler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("expected HTTP %d, got %d", tc.want, w.Code)
			}
		})
	}
}
