package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"text/template"
	"time"
)

const (
	// WebhookModeApprise sends standard caronc/apprise-api JSON payloads.
	WebhookModeApprise = "apprise"
	// WebhookModeCustom renders a Go text/template JSON payload (or default structured JSON).
	WebhookModeCustom = "custom"

	defaultWebhookTimeoutSec = 10
	maxWebhookTimeoutSec     = 30
)

// WebhookConfig configures outbound HTTP webhook and Apprise-compatible notifications.
type WebhookConfig struct {
	Mode          string
	URL           string
	TimeoutSec    int
	AppriseURLs   string
	AppriseTag    string
	AppriseFormat string
	Headers       string
	Template      string
}

// WebhookEvent represents a structured sync/FSM notification event.
type WebhookEvent struct {
	Event       string
	Severity    string // info | success | warning | failure
	Title       string
	Message     string
	ProfileID   string
	ProfileName string
	RunID       string
	Timestamp   string
	Stats       string
}

// SetWebhookConfig configures Apprise / custom webhook settings on the dispatcher.
func (d *Dispatcher) SetWebhookConfig(cfg WebhookConfig) {
	if d == nil {
		return
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		cfg.Mode = WebhookModeApprise
	}
	cfg.AppriseFormat = strings.ToLower(strings.TrimSpace(cfg.AppriseFormat))
	if cfg.AppriseFormat == "" {
		cfg.AppriseFormat = "text"
	}
	cfg.TimeoutSec = normalizeWebhookTimeout(cfg.TimeoutSec)
	d.webhookCfg = cfg
	d.WebhookURL = cfg.URL
	d.WebhookTimeoutSec = cfg.TimeoutSec
	d.httpClient = &http.Client{Timeout: time.Duration(cfg.TimeoutSec) * time.Second}
}

func normalizeWebhookTimeout(sec int) int {
	if sec <= 0 {
		return defaultWebhookTimeoutSec
	}
	if sec > maxWebhookTimeoutSec {
		return maxWebhookTimeoutSec
	}
	return sec
}

func normalizeSeverity(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "success", "ok":
		return "success"
	case "warning", "warn":
		return "warning"
	case "failure", "error", "critical", "fatal":
		return "failure"
	default:
		return "info"
	}
}

func validateWebhookURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("webhook delivery failed: invalid URL scheme or host")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("webhook delivery failed: invalid URL host")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return nil, fmt.Errorf("webhook delivery failed: blocked link-local or unspecified address")
	}
	return &url.URL{
		Scheme:   u.Scheme,
		User:     u.User,
		Host:     u.Host,
		Path:     u.Path,
		RawPath:  u.RawPath,
		RawQuery: u.RawQuery,
	}, nil
}

// ValidateWebhookHeaders validates that raw is empty or a valid JSON object of string header values.
func ValidateWebhookHeaders(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	headers := make(map[string]string)
	if err := json.Unmarshal([]byte(trimmed), &headers); err != nil {
		return nil, fmt.Errorf("invalid webhook_headers: must be a valid JSON object of string key/value pairs")
	}
	return headers, nil
}

// ValidateWebhookTemplate validates that raw is empty or parses cleanly as a Go text/template.
func ValidateWebhookTemplate(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	_, err := template.New("webhook").Funcs(webhookTemplateFuncs()).Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid webhook_template: %w", err)
	}
	return nil
}

func webhookTemplateFuncs() template.FuncMap {
	return template.FuncMap{
		"json": jsonStringContent,
	}
}

// jsonStringContent returns a JSON-escaped string WITHOUT surrounding quotes so it is safe inside `"{{.Field}}"`.
func jsonStringContent(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

func (d *Dispatcher) effectiveWebhookConfig() WebhookConfig {
	cfg := d.webhookCfg
	if cfg.URL == "" {
		cfg.URL = strings.TrimSpace(d.WebhookURL)
	}
	if cfg.Mode == "" {
		cfg.Mode = WebhookModeApprise
	}
	if cfg.TimeoutSec <= 0 {
		cfg.TimeoutSec = normalizeWebhookTimeout(d.WebhookTimeoutSec)
	}
	if cfg.AppriseFormat == "" {
		cfg.AppriseFormat = "text"
	}
	return cfg
}

// HasWebhook returns true when webhook alerts are enabled and a webhook endpoint URL is configured.
func (d *Dispatcher) HasWebhook() bool {
	if d == nil || !d.EnabledWebhookAlerts {
		return false
	}
	return strings.TrimSpace(d.effectiveWebhookConfig().URL) != ""
}

// SendWebhookEvent delivers a structured event using Apprise API preset or custom template mode.
// Errors are sanitized so URLs, tokens, headers, and Apprise target URLs are never leaked.
func (d *Dispatcher) SendWebhookEvent(ctx context.Context, evt WebhookEvent) error {
	if d == nil || !d.EnabledWebhookAlerts {
		return nil
	}
	return d.SendWebhookEventWithConfig(ctx, d.effectiveWebhookConfig(), evt)
}

// SendWebhookEventWithConfig delivers an event with the provided webhook configuration.
func (d *Dispatcher) SendWebhookEventWithConfig(ctx context.Context, cfg WebhookConfig, evt WebhookEvent) error {
	target := strings.TrimSpace(cfg.URL)
	if target == "" {
		return nil
	}
	targetURL, err := validateWebhookURL(target)
	if err != nil {
		return err
	}

	headers, err := ValidateWebhookHeaders(cfg.Headers)
	if err != nil {
		return fmt.Errorf("webhook delivery failed: invalid custom headers")
	}

	if evt.Timestamp == "" {
		evt.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	evt.Severity = normalizeSeverity(evt.Severity)
	if evt.Title == "" && d != nil && d.AppName != "" {
		evt.Title = d.AppName
	}

	body, err := renderWebhookPayload(cfg, evt)
	if err != nil {
		return err
	}

	timeoutSec := normalizeWebhookTimeout(cfg.TimeoutSec)
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("webhook delivery failed: unable to build request")
	}
	req.Header.Set("Content-Type", "application/json")
	if d != nil && d.AppName != "" {
		req.Header.Set("User-Agent", d.AppName)
	}
	for k, v := range headers {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || lk == "host" || lk == "content-length" {
			continue
		}
		req.Header.Set(k, v)
	}

	client := &http.Client{
		Timeout: time.Duration(timeoutSec) * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("webhook delivery timed out after %ds", timeoutSec)
		}
		return fmt.Errorf("webhook delivery failed: network error")
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook responded with non-2xx status: %d", resp.StatusCode)
	}
	return nil
}

func renderWebhookPayload(cfg WebhookConfig, evt WebhookEvent) ([]byte, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = WebhookModeApprise
	}

	if mode == WebhookModeCustom {
		if strings.TrimSpace(cfg.Template) == "" {
			return json.Marshal(map[string]string{
				"event":        evt.Event,
				"severity":     evt.Severity,
				"title":        evt.Title,
				"message":      evt.Message,
				"profile_id":   evt.ProfileID,
				"profile_name": evt.ProfileName,
				"run_id":       evt.RunID,
				"timestamp":    evt.Timestamp,
				"stats":        evt.Stats,
			})
		}

		tmpl, err := template.New("webhook").Funcs(webhookTemplateFuncs()).Parse(cfg.Template)
		if err != nil {
			return nil, fmt.Errorf("webhook delivery failed: invalid payload template")
		}
		escaped := WebhookEvent{
			Event:       jsonStringContent(evt.Event),
			Severity:    jsonStringContent(evt.Severity),
			Title:       jsonStringContent(evt.Title),
			Message:     jsonStringContent(evt.Message),
			ProfileID:   jsonStringContent(evt.ProfileID),
			ProfileName: jsonStringContent(evt.ProfileName),
			RunID:       jsonStringContent(evt.RunID),
			Timestamp:   jsonStringContent(evt.Timestamp),
			Stats:       jsonStringContent(evt.Stats),
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, escaped); err != nil {
			return nil, fmt.Errorf("webhook delivery failed: template execution error")
		}
		return buf.Bytes(), nil
	}

	// Default: Apprise API preset payload
	payload := map[string]string{
		"title": evt.Title,
		"body":  evt.Message,
		"type":  evt.Severity,
	}
	if tag := strings.TrimSpace(cfg.AppriseTag); tag != "" {
		payload["tag"] = tag
	}
	if urls := strings.TrimSpace(cfg.AppriseURLs); urls != "" {
		payload["urls"] = urls
	}
	if format := strings.TrimSpace(cfg.AppriseFormat); format != "" && format != "text" {
		payload["format"] = format
	}
	return json.Marshal(payload)
}
