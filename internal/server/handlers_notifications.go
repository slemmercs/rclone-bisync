package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var req models.NotificationTestRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&req); err != nil && err != io.EOF {
			writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
				Status: "error",
				Error:  "invalid request payload",
			})
			return
		}
	}

	cur := s.currentConfig()
	if cur == nil {
		writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{
			Status: "error",
			Error:  "server configuration not initialized",
		})
		return
	}

	appName := cur.NotificationAppName
	if appName == "" {
		appName = "Bisync Hub"
	}

	wcfg := notifier.WebhookConfig{
		Mode:          cur.WebhookMode,
		URL:           cur.WebhookURL,
		TimeoutSec:    cur.WebhookTimeoutSec,
		AppriseURLs:   cur.WebhookURLs,
		AppriseTag:    cur.WebhookTag,
		AppriseFormat: cur.WebhookFormat,
		Headers:       cur.WebhookHeaders,
		Template:      cur.WebhookTemplate,
	}

	// Never send test requests to an unsaved arbitrary URL (prevents SSRF).
	// Allow testing non-URL overrides (mode, format, tag, template) while preserving stored secrets.
	if v := strings.TrimSpace(req.WebhookURL); v != "" && v != "********" && v != strings.TrimSpace(cur.WebhookURL) {
		writeJSON(w, http.StatusBadRequest, models.NotificationTestResponse{
			Status:  "error",
			OK:      false,
			Mode:    wcfg.Mode,
			Message: "Save webhook URL settings before sending a test notification",
		})
		return
	}
	if req.WebhookTimeoutSec > 0 {
		wcfg.TimeoutSec = req.WebhookTimeoutSec
	}
	if v := strings.TrimSpace(req.WebhookMode); v != "" {
		wcfg.Mode = v
	}
	if v := strings.TrimSpace(req.WebhookURLs); v != "" && v != "********" {
		wcfg.AppriseURLs = v
	}
	if v := strings.TrimSpace(req.WebhookTag); v != "" {
		wcfg.AppriseTag = v
	}
	if v := strings.TrimSpace(req.WebhookFormat); v != "" {
		wcfg.AppriseFormat = v
	}
	if v := strings.TrimSpace(req.WebhookHeaders); v != "" && v != "********" {
		wcfg.Headers = v
	}
	if v := strings.TrimSpace(req.WebhookTemplate); v != "" {
		wcfg.Template = v
	}

	if strings.TrimSpace(wcfg.URL) == "" {
		writeJSON(w, http.StatusBadRequest, models.NotificationTestResponse{
			Status:  "error",
			OK:      false,
			Mode:    wcfg.Mode,
			Message: "No webhook URL configured",
		})
		return
	}

	d := notifier.NewDispatcher(appName, wcfg.URL, wcfg.TimeoutSec, false, 1.0, "")
	evt := notifier.WebhookEvent{
		Event:       "test_notification",
		Severity:    "info",
		Title:       appName + ": Test Notification",
		Message:     "Webhook endpoint reachability test succeeded.",
		ProfileID:   "test",
		ProfileName: "Test Profile",
		RunID:       "test-000",
		Stats:       "files=0 duration=0.0s",
	}

	if err := d.SendWebhookEventWithConfig(r.Context(), wcfg, evt); err != nil {
		writeJSON(w, http.StatusBadGateway, models.NotificationTestResponse{
			Status:  "error",
			OK:      false,
			Mode:    wcfg.Mode,
			Message: err.Error(),
		})
		return
	}

	mode := wcfg.Mode
	if mode == "" {
		mode = notifier.WebhookModeApprise
	}
	writeJSON(w, http.StatusOK, models.NotificationTestResponse{
		Status:  "success",
		OK:      true,
		Mode:    mode,
		Message: "Test notification delivered successfully",
	})
}
