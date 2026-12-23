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
