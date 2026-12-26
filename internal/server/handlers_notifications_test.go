package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestHandleTestNotification(t *testing.T) {
	var gotPayload map[string]string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	s := &Server{
		Config: &config.Config{
			NotificationAppName: "BisyncHubTest",
			WebhookMode:         "apprise",
			WebhookURL:          target.URL + "/notify/bisync",
			WebhookTimeoutSec:   5,
			WebhookTag:          "homelab",
		},
		Mux: http.NewServeMux(),
	}
	s.Mux.HandleFunc("POST /api/notifications/test", s.handleTestNotification)

	req := httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewReader([]byte(`{}`)))
	rr := httptest.NewRecorder()
	s.Mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp models.NotificationTestResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid response JSON: %v", err)
	}
	if !resp.OK || resp.Mode != "apprise" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if gotPayload["tag"] != "homelab" || gotPayload["type"] != "info" {
		t.Fatalf("unexpected Apprise test payload: %+v", gotPayload)
	}
}

func TestHandleTestNotification_MissingURL(t *testing.T) {
	s := &Server{
		Config: &config.Config{NotificationAppName: "BisyncHubTest"},
		Mux:    http.NewServeMux(),
	}
	s.Mux.HandleFunc("POST /api/notifications/test", s.handleTestNotification)

	req := httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewReader([]byte(`{}`)))
	rr := httptest.NewRecorder()
	s.Mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", rr.Code)
	}
}

func TestHandleTestNotification_EdgeCases(t *testing.T) {
	s := &Server{
		Config: &config.Config{
			WebhookURL:  "http://127.0.0.1:9/notify",
			WebhookMode: "apprise",
		},
		Mux: http.NewServeMux(),
	}
	s.Mux.HandleFunc("POST /api/notifications/test", s.handleTestNotification)

	// Invalid JSON payload -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewBufferString("{bad"))
	rr := httptest.NewRecorder()
	s.Mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON, got %d", rr.Code)
	}

	// Unsaved arbitrary URL override -> 400 (SSRF guard)
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewBufferString(`{"webhook_url":"http://evil.example/hook"}`))
	rr = httptest.NewRecorder()
	s.Mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsaved webhook_url, got %d", rr.Code)
	}

	// Non-URL overrides + unreachable target -> 502 Bad Gateway
	payload := `{"webhook_timeout_sec":1,"webhook_mode":"webhook","webhook_urls":"mailto://a@b.c","webhook_tag":"ops","webhook_format":"text","webhook_headers":"X-A: 1","webhook_template":"{{.Message}}"}`
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewBufferString(payload))
	rr = httptest.NewRecorder()
	s.Mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for unreachable webhook, got %d: %s", rr.Code, rr.Body.String())
	}

	// Nil config -> 500
	nilCfgSrv := &Server{}
	req = httptest.NewRequest(http.MethodPost, "/api/notifications/test", bytes.NewBufferString(`{}`))
	rr = httptest.NewRecorder()
	nilCfgSrv.handleTestNotification(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil config, got %d", rr.Code)
	}
}
