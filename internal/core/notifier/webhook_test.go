package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSendWebhookEvent_ApprisePreset(t *testing.T) {
	var gotPayload map[string]string
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d := NewDispatcher("BisyncHub", "", 10, false, 1.0, "")
	d.SetWebhookConfig(WebhookConfig{
		Mode:          WebhookModeApprise,
		URL:           srv.URL + "/notify/bisync",
		TimeoutSec:    5,
		AppriseURLs:   "discord://id/tok",
		AppriseTag:    "bisync",
		AppriseFormat: "markdown",
		Headers:       `{"Authorization":"Basic dXNlcjpwYXNz"}`,
	})

	err := d.SendWebhookEvent(context.Background(), WebhookEvent{
		Event:       "review_required",
		Severity:    "warning",
		Title:       "Bisync Hub: Review Required (work-docs)",
		Message:     "Run #42 halted: 18 deletes exceed threshold.",
		ProfileID:   "work-docs",
		ProfileName: "Work Docs",
		RunID:       "42",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "Basic dXNlcjpwYXNz" {
		t.Fatalf("expected Authorization header, got %q", gotAuth)
	}
	if gotPayload["type"] != "warning" || gotPayload["tag"] != "bisync" || gotPayload["format"] != "markdown" {
		t.Fatalf("unexpected Apprise payload: %+v", gotPayload)
	}
	if gotPayload["urls"] != "discord://id/tok" {
		t.Fatalf("expected urls field, got %+v", gotPayload)
	}
}

func TestSendWebhookEvent_CustomTemplateEscapesJSON(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("rendered template was not valid JSON: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d := NewDispatcher("BisyncHub", "", 10, false, 1.0, "")
	d.SetWebhookConfig(WebhookConfig{
		Mode:       WebhookModeCustom,
		URL:        srv.URL,
		TimeoutSec: 5,
		Template:   `{"event":"{{.Event}}","severity":"{{.Severity}}","msg":"{{.Message}}","profile":"{{.ProfileName}}"}`,
	})

	err := d.SendWebhookEvent(context.Background(), WebhookEvent{
		Event:       "sync_failed",
		Severity:    "critical",
		Title:       "Fail",
		Message:     "line1\nline2 \"quoted\" \\slash",
		ProfileName: "My \"Profile\"",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["severity"] != "failure" {
		t.Fatalf("expected critical mapped to failure, got %q", got["severity"])
	}
	if got["msg"] != "line1\nline2 \"quoted\" \\slash" {
		t.Fatalf("unexpected unescaped message: %q", got["msg"])
	}
}

func TestSendWebhookEvent_ValidationAndSanitizedErrors(t *testing.T) {
	const secret = "super-secret-webhook-token"

	t.Run("rejects non-http scheme without leaking secret", func(t *testing.T) {
		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		err := d.SendWebhookEventWithConfig(context.Background(), WebhookConfig{
			URL: "file:///etc/passwd?" + secret,
		}, WebhookEvent{Event: "test", Message: "hi"})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("expected sanitized error, got %v", err)
		}
	})

	t.Run("timeout returns sanitized error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		d := NewDispatcher("BisyncHub", "", 5, false, 1.0, "")
		err := d.SendWebhookEventWithConfig(context.Background(), WebhookConfig{
			URL:        srv.URL + "/" + secret,
			TimeoutSec: 1,
		}, WebhookEvent{Event: "test", Message: "hi"})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("expected sanitized timeout error, got %v", err)
		}
	})
}

func TestValidateWebhookTemplate(t *testing.T) {
	if err := ValidateWebhookTemplate(""); err != nil {
		t.Fatalf("expected empty template valid, got %v", err)
	}
	if err := ValidateWebhookTemplate("   "); err != nil {
		t.Fatalf("expected whitespace template valid, got %v", err)
	}
	if err := ValidateWebhookTemplate(`{"msg":"{{json .Message}}","event":"{{.Event}}"}`); err != nil {
		t.Fatalf("expected valid template with json helper, got %v", err)
	}
	if err := ValidateWebhookTemplate(`{"msg":"{{.Unclosed`); err == nil {
		t.Fatal("expected invalid template error")
	}
}

func TestWebhookAlertsToggle_GatesDelivery(t *testing.T) {
	called := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	d := NewDispatcher("BisyncHub", srv.URL, 5, false, 1.0, "")
	d.EnabledWebhookAlerts = false

	if d.HasWebhook() {
		t.Fatal("expected HasWebhook() to be false when EnabledWebhookAlerts is false")
	}
	if err := d.SendWebhook("sync_failed", map[string]interface{}{"k": "v"}); err != nil {
		t.Fatalf("expected nil error when disabled: %v", err)
	}
	if err := d.SendWebhookEvent(context.Background(), WebhookEvent{Event: "sync_failed"}); err != nil {
		t.Fatalf("expected nil error when disabled: %v", err)
	}
	if called != 0 {
		t.Fatalf("expected 0 outbound webhook calls while disabled, got %d", called)
	}

	// SendWebhookEventWithConfig (used by POST /api/notifications/test) still works for testing before enabling.
	if err := d.SendWebhookEventWithConfig(context.Background(), WebhookConfig{Mode: WebhookModeApprise, URL: srv.URL}, WebhookEvent{Event: "test"}); err != nil {
		t.Fatalf("expected SendWebhookEventWithConfig to succeed: %v", err)
	}
	if called != 1 {
		t.Fatalf("expected 1 test call, got %d", called)
	}

	// Once enabled, HasWebhook() and SendWebhookEvent() deliver normally.
	d.EnabledWebhookAlerts = true
	if !d.HasWebhook() {
		t.Fatal("expected HasWebhook() to be true when enabled and URL is set")
	}
	if err := d.SendWebhookEvent(context.Background(), WebhookEvent{Event: "sync_failed"}); err != nil {
		t.Fatalf("expected SendWebhookEvent to succeed when enabled: %v", err)
	}
	if called != 2 {
		t.Fatalf("expected 2 calls after enabling, got %d", called)
	}
}
