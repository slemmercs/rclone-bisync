package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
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

	// 6. Valid query parameter ?api_key=... -> 200
	reqQuery := httptest.NewRequest(http.MethodGet, "http://localhost:8081/events?api_key=secret-mcp-key-1234", nil)
	wQuery := httptest.NewRecorder()
	handler.ServeHTTP(wQuery, reqQuery)
	if wQuery.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid api_key query param, got %d", wQuery.Code)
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
}
