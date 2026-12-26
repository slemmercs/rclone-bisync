package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

// Dispatcher handles desktop notifications, optional webhooks, and watchdog pings.
type Dispatcher struct {
	AppName                   string
	WebhookURL                string
	WebhookTimeoutSec         int
	webhookCfg                WebhookConfig
	WatchdogPingURL           string
	WatchdogTimeoutSec        int
	EnabledSmartNotifications bool
	EnabledWebhookAlerts      bool
	ErrorRepeatHours          float64
	IconPath                  string
	expireMs                  int // Optional expire-time in ms (used in tests so critical notifications auto-dismiss)
	httpClient                *http.Client
}

// NewDispatcher creates a new notification Dispatcher.
func NewDispatcher(appName, webhookURL string, webhookTimeoutSec int, smartNotifications bool, errorRepeatHours float64, iconPath string) *Dispatcher {
	if appName == "" {
		appName = "Rclone Bisync"
	}
	if webhookTimeoutSec <= 0 {
		webhookTimeoutSec = 5
	}
	if errorRepeatHours <= 0 {
		errorRepeatHours = 6.0
	}

	d := &Dispatcher{
		AppName:                   appName,
		WebhookURL:                webhookURL,
		WebhookTimeoutSec:         webhookTimeoutSec,
		EnabledSmartNotifications: smartNotifications,
		EnabledWebhookAlerts:      true,
		ErrorRepeatHours:          errorRepeatHours,
		IconPath:                  iconPath,
		httpClient: &http.Client{
			Timeout: time.Duration(webhookTimeoutSec) * time.Second,
		},
	}

	if d.IconPath == "" {
		d.IconPath = d.resolveIcon()
	}

	return d
}

func (d *Dispatcher) resolveIcon() string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, "rclone-bisync", "icons", "favicon.svg"),
		filepath.Join(home, "rclone-bisync", "dashboard", "frontend", "favicon.svg"),
		"icons/favicon.svg",
		"dashboard/frontend/favicon.svg",
		"favicon.svg",
		filepath.Join(home, "rclone-bisync", "icons", "cloud-sync-light.svg"),
		filepath.Join(home, "rclone-bisync", "dashboard", "frontend", "cloud-sync-light.svg"),
		"icons/cloud-sync-light.svg",
		"dashboard/frontend/cloud-sync-light.svg",
		"cloud-sync-light.svg",
	}

	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "sync-synchronizing"
}

// SendDesktop triggers a desktop notification via notify-send.
// In headless or containerized environments, desktop notifications are suppressed.
func (d *Dispatcher) SendDesktop(title, message, urgency string) error {
	if IsHeadless() {
		return nil
	}

	notifyBin, err := exec.LookPath("notify-send")
	if err != nil {
		// notify-send not available in PATH
		return nil
	}

	u := "normal"
	if urgency == "critical" {
		u = "critical"
	}

	expireMs := d.expireMs
	if os.Getenv("BISYNC_TEST_NOTIFICATIONS") == "1" {
		// Many desktop notification daemons ignore -t when urgency is critical, leaving test alerts sticky.
		u = "normal"
		if expireMs <= 0 {
			expireMs = 3000
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	args := []string{"-a", d.AppName, "-u", u, "-i", d.IconPath}
	if expireMs > 0 {
		args = append(args, "-t", fmt.Sprintf("%d", expireMs))
	}
	args = append(args, "--", title, message)
	// #nosec G204 - desktop notifications via resolved notify-send binary; pass "--" to prevent flag injection
	cmd := exec.CommandContext(ctx, notifyBin, args...)
	return cmd.Run()
}

// ShouldNotifyError determines if an error notification should be dispatched based on state.
func (d *Dispatcher) ShouldNotifyError(errType string, lastErrorType string, lastErrorTimestamp float64) bool {
	if !d.EnabledSmartNotifications {
		return true
	}

	if errType != lastErrorType {
		return true
	}

	hoursSince := (float64(time.Now().Unix()) - lastErrorTimestamp) / 3600.0
	return hoursSince >= d.ErrorRepeatHours
}

// SendWebhook delivers a sanitized JSON payload to the configured webhook endpoint.
func (d *Dispatcher) SendWebhook(eventType string, data map[string]interface{}) error {
	if !d.EnabledWebhookAlerts || d.WebhookURL == "" {
		return nil
	}

	redactedData := security.RedactSecrets(data)

	payload := map[string]interface{}{
		"event":     eventType,
		"timestamp": time.Now().Unix(),
		"app":       d.AppName,
		"data":      redactedData,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, d.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := d.httpClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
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

// SetWatchdog configures the dead-man's-switch heartbeat ping endpoint and timeout.
func (d *Dispatcher) SetWatchdog(pingURL string, timeoutSec int) {
	if d == nil {
		return
	}
	d.WatchdogPingURL = strings.TrimSpace(pingURL)
	if timeoutSec > 0 {
		d.WatchdogTimeoutSec = timeoutSec
	} else {
		d.WatchdogTimeoutSec = 5
	}
}

// SendWatchdogPing sends an HTTP GET heartbeat to the configured watchdog URL.
// Errors are intentionally sanitized so secret URL paths/tokens are never leaked to logs.
func (d *Dispatcher) SendWatchdogPing(ctx context.Context) error {
	if d == nil {
		return nil
	}
	target := strings.TrimSpace(d.WatchdogPingURL)
	if target == "" {
		return nil
	}

	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("watchdog ping failed: invalid URL scheme or host")
	}

	timeoutSec := d.WatchdogTimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pingCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(pingCtx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("watchdog ping failed: unable to build request")
	}
	if d.AppName != "" {
		req.Header.Set("User-Agent", d.AppName)
	}

	client := &http.Client{Timeout: time.Duration(timeoutSec) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(pingCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("watchdog ping timed out after %ds", timeoutSec)
		}
		return fmt.Errorf("watchdog ping failed: network error")
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("watchdog responded with non-2xx status: %d", resp.StatusCode)
	}
	return nil
}
