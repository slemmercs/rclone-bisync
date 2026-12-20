package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
)

func TestSSESecurity_HostAndAuth(t *testing.T) {
	s := &Server{
		cfg: ServerConfig{
			APIKey: "secret-mcp-key-1234",
		},
	}

	handler := s.wrapSSESecurity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	// 1. Invalid Host Header -> 403
	req := httptest.NewRequest(http.MethodGet, "http://evil.com/events", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid host, got %d", w.Code)
	}

	// 2. Cross-site Sec-Fetch-Site -> 403
	reqCross := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events", nil)
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	wCross := httptest.NewRecorder()
	handler.ServeHTTP(wCross, reqCross)
	if wCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site request, got %d", wCross.Code)
	}

	// 3. Missing API key -> 401
	reqNoAuth := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events", nil)
	wNoAuth := httptest.NewRecorder()
	handler.ServeHTTP(wNoAuth, reqNoAuth)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing auth, got %d", wNoAuth.Code)
	}

	// 4. Invalid API key -> 401
	reqBadAuth := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events", nil)
	reqBadAuth.Header.Set("X-API-Key", "wrong-key")
	wBadAuth := httptest.NewRecorder()
	handler.ServeHTTP(wBadAuth, reqBadAuth)
	if wBadAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad auth, got %d", wBadAuth.Code)
	}

	// 5. Valid X-API-Key -> 200
	reqValid := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events", nil)
	reqValid.Header.Set("X-API-Key", "secret-mcp-key-1234")
	wValid := httptest.NewRecorder()
	handler.ServeHTTP(wValid, reqValid)
	if wValid.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid X-API-Key, got %d", wValid.Code)
	}

	// 6. Valid Authorization: Bearer -> 200
	reqBearer := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events", nil)
	reqBearer.Header.Set("Authorization", "Bearer secret-mcp-key-1234")
	wBearer := httptest.NewRecorder()
	handler.ServeHTTP(wBearer, reqBearer)
	if wBearer.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid Bearer token, got %d", wBearer.Code)
	}

	// 7. Query parameter ?api_key=... rejected for credential hygiene -> 401
	reqQuery := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events?api_key=secret-mcp-key-1234", nil)
	wQuery := httptest.NewRecorder()
	handler.ServeHTTP(wQuery, reqQuery)
	if wQuery.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for api_key query param, got %d", wQuery.Code)
	}
}

func TestSSESecurity_HostnameAndEnv(t *testing.T) {
	t.Setenv("PUBLIC_HOST", "my-hub.example.org")
	t.Setenv("ALLOWED_HOSTS", "custom.domain, *.internal.net")

	validHosts := []string{
		"localhost",
		"sub.localhost",
		"device.local",
		"server.lan",
		"my-hub.example.org",
		"sub.my-hub.example.org",
		"custom.domain",
		"127.0.0.1",
		"::1",
		"10.0.0.5",
		"192.168.1.100",
		"100.64.0.1",
	}
	for _, h := range validHosts {
		if !isAllowedMCPHostname(h) {
			t.Errorf("expected hostname %q to be allowed", h)
		}
	}

	invalidHosts := []string{
		"",
		".leadingdot.com",
		"evil.com",
		"example.com",
		"sub.example.com",
		"8.8.8.8",
		"1.1.1.1",
	}
	for _, h := range invalidHosts {
		if isAllowedMCPHostname(h) {
			t.Errorf("expected hostname %q to be rejected", h)
		}
	}
}

func TestMCPOutput_Redaction(t *testing.T) {
	data := map[string]any{
		"status":   "success",
		"password": "super-secret-password",
		"token":    "ticket-abc-123",
		"nested": map[string]any{
			"api_key": "secret-key-xyz",
		},
	}
	res, err := jsonResult(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	text := res.Content[0].(mcp.TextContent).Text
	if strings.Contains(text, "super-secret-password") || strings.Contains(text, "secret-key-xyz") {
		t.Fatalf("secrets leaked in MCP output: %s", text)
	}
	// Ticket token should be preserved
	if !strings.Contains(text, "ticket-abc-123") {
		t.Fatalf("ticket token should be preserved in MCP output: %s", text)
	}

	// Verify valid JSON parsing
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatalf("jsonResult produced invalid JSON: %v, raw text: %s", err, text)
	}

	// Token with quotes should be safely encoded without breaking JSON
	dataWithQuotes := map[string]any{
		"token": `token"with"quotes\and\slashes`,
	}
	resQ, err := jsonResult(dataWithQuotes)
	if err != nil {
		t.Fatalf("unexpected error with quoted token: %v", err)
	}
	textQ := resQ.Content[0].(mcp.TextContent).Text
	var parsedQ map[string]any
	if err := json.Unmarshal([]byte(textQ), &parsedQ); err != nil {
		t.Fatalf("quoted token broke JSON structure: %v, raw text: %s", err, textQ)
	}
	if parsedQ["token"] != `token"with"quotes\and\slashes` {
		t.Fatalf("quoted token mismatch: got %v", parsedQ["token"])
	}
}

func TestSSESecurity_GetAPIKey(t *testing.T) {
	// 1. Server config takes priority
	s1 := &Server{
		cfg: ServerConfig{APIKey: "key-from-cfg"},
	}
	if key := s1.getAPIKey(); key != "key-from-cfg" {
		t.Fatalf("expected key-from-cfg, got %q", key)
	}

	// 2. Fall back to container DashboardAPIKey
	cnt, _ := app.NewContainer(&config.Config{DashboardAPIKey: "key-from-container"})
	s2 := &Server{
		container: cnt,
	}
	if key := s2.getAPIKey(); key != "key-from-container" {
		t.Fatalf("expected key-from-container, got %q", key)
	}

	// 3. No key configured returns empty
	s3 := &Server{}
	if key := s3.getAPIKey(); key != "" {
		t.Fatalf("expected empty key, got %q", key)
	}
}
