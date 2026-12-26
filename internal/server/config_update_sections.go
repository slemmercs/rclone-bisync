package server

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
	"github.com/slemmercs/rclone-bisync/internal/core/preflight"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func applyDaemonPatch(cfg *config.Config, d *models.ConfigDaemonPatch, envUpdates map[string]string) error {
	if d == nil || cfg == nil {
		return nil
	}
	if d.JobTimeoutSeconds != nil && *d.JobTimeoutSeconds > 0 {
		cfg.JobTimeoutSeconds = *d.JobTimeoutSeconds
		envUpdates["JOB_TIMEOUT_SECONDS"] = strconv.Itoa(*d.JobTimeoutSeconds)
	}
	if d.LockStaleTimeoutSeconds != nil && *d.LockStaleTimeoutSeconds > 0 {
		cfg.LockStaleTimeoutSeconds = *d.LockStaleTimeoutSeconds
		envUpdates["LOCK_STALE_TIMEOUT_SECONDS"] = strconv.Itoa(*d.LockStaleTimeoutSeconds)
	}
	if d.JobPollInitialSleepSec != nil && *d.JobPollInitialSleepSec > 0 {
		cfg.JobPollInitialSleepSec = *d.JobPollInitialSleepSec
		envUpdates["JOB_POLL_INITIAL_SLEEP"] = strconv.FormatFloat(*d.JobPollInitialSleepSec, 'f', -1, 64)
	}
	if d.JobPollMaxSleepSec != nil && *d.JobPollMaxSleepSec > 0 {
		cfg.JobPollMaxSleepSec = *d.JobPollMaxSleepSec
		envUpdates["JOB_POLL_MAX_SLEEP"] = strconv.FormatFloat(*d.JobPollMaxSleepSec, 'f', -1, 64)
	}
	if d.JobPollBackoffMultiplier != nil && *d.JobPollBackoffMultiplier > 0 {
		cfg.JobPollBackoffMultiplier = *d.JobPollBackoffMultiplier
		envUpdates["JOB_POLL_BACKOFF_MULTIPLIER"] = strconv.FormatFloat(*d.JobPollBackoffMultiplier, 'f', -1, 64)
	}
	if d.RateLimitBackoffHours != nil && *d.RateLimitBackoffHours > 0 {
		cfg.RateLimitBackoffHours = *d.RateLimitBackoffHours
		envUpdates["RATE_LIMIT_BACKOFF_HOURS"] = strconv.FormatFloat(*d.RateLimitBackoffHours, 'f', -1, 64)
	}
	if d.CheckStaleLocks != nil {
		cfg.CheckStaleLocks = *d.CheckStaleLocks
		envUpdates["CHECK_STALE_LOCKS"] = strconv.FormatBool(*d.CheckStaleLocks)
	}
	if d.RateLimitRetryAfterBackoff != nil {
		cfg.RateLimitRetryAfterBackoff = *d.RateLimitRetryAfterBackoff
		envUpdates["RATE_LIMIT_RETRY_AFTER_BACKOFF"] = strconv.FormatBool(*d.RateLimitRetryAfterBackoff)
	}
	if d.MinFreeSpaceGB != nil {
		v := *d.MinFreeSpaceGB
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > preflight.MaxMinFreeSpaceGB {
			return fmt.Errorf("invalid min_free_space_gb: must be a finite number between 0 and %.0f", preflight.MaxMinFreeSpaceGB)
		}
		cfg.MinFreeSpaceGB = v
		envUpdates["MIN_FREE_SPACE_GB"] = strconv.FormatFloat(v, 'f', -1, 64)
	}
	if d.PreflightRemoteProbe != nil {
		cfg.PreflightRemoteProbe = *d.PreflightRemoteProbe
		envUpdates["PREFLIGHT_REMOTE_PROBE"] = strconv.FormatBool(*d.PreflightRemoteProbe)
	}
	return nil
}

func applyLoggingPatch(cfg *config.Config, l *models.ConfigLoggingPatch, envUpdates map[string]string) {
	if l == nil || cfg == nil {
		return
	}
	if l.MaxLogSizeMB != nil && *l.MaxLogSizeMB > 0 {
		cfg.MaxLogSizeMB = *l.MaxLogSizeMB
		envUpdates["MAX_LOG_SIZE_MB"] = strconv.Itoa(*l.MaxLogSizeMB)
	}
	if l.LogBackupCount != nil && *l.LogBackupCount > 0 {
		cfg.LogBackupCount = *l.LogBackupCount
		envUpdates["LOG_BACKUP_COUNT"] = strconv.Itoa(*l.LogBackupCount)
	}
}

func applyCleanupPatch(cfg *config.Config, c *models.ConfigCleanupPatch, envUpdates map[string]string) {
	if c == nil || cfg == nil || c.FilesToCleanup == nil {
		return
	}
	raw := strings.TrimSpace(*c.FilesToCleanup)
	var cleaned []string
	if raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if tr := strings.TrimSpace(item); tr != "" {
				cleaned = append(cleaned, tr)
			}
		}
	}
	cfg.FilesToCleanup = cleaned
	envUpdates["FILES_TO_CLEANUP"] = strings.Join(cleaned, ", ")
}

func applyTelemetryPatch(cfg *config.Config, t *models.ConfigTelemetryPatch, envUpdates map[string]string) {
	if t == nil || cfg == nil {
		return
	}
	if t.EnableMetrics != nil {
		cfg.EnableMetrics = *t.EnableMetrics
		envUpdates["ENABLE_METRICS"] = strconv.FormatBool(*t.EnableMetrics)
	}
	if t.MetricsMaxEntries != nil && *t.MetricsMaxEntries > 0 {
		cfg.MetricsMaxEntries = *t.MetricsMaxEntries
		envUpdates["METRICS_MAX_ENTRIES"] = strconv.Itoa(*t.MetricsMaxEntries)
	}
	if t.MetricsMaxBackups != nil && *t.MetricsMaxBackups > 0 {
		cfg.MetricsMaxBackups = *t.MetricsMaxBackups
		envUpdates["METRICS_MAX_BACKUPS"] = strconv.Itoa(*t.MetricsMaxBackups)
	}
}

func applyNotificationsPatch(cfg *config.Config, n *models.ConfigNotificationPatch, envUpdates map[string]string) error {
	if n == nil || cfg == nil {
		return nil
	}
	if n.AppName != nil {
		cfg.NotificationAppName = *n.AppName
		envUpdates["NOTIFICATION_APP_NAME"] = *n.AppName
	}
	if n.SuccessIntervalMin != nil && *n.SuccessIntervalMin > 0 {
		cfg.SuccessNotificationIntervalMin = *n.SuccessIntervalMin
		envUpdates["SUCCESS_NOTIFICATION_INTERVAL_MIN"] = strconv.FormatFloat(*n.SuccessIntervalMin, 'f', -1, 64)
	}
	if n.ErrorRepeatHours != nil && *n.ErrorRepeatHours > 0 {
		cfg.ErrorNotificationRepeatHours = *n.ErrorRepeatHours
		envUpdates["ERROR_NOTIFICATION_REPEAT_HOURS"] = strconv.FormatFloat(*n.ErrorRepeatHours, 'f', -1, 64)
	}
	if n.WebhookURL != nil {
		val := strings.TrimSpace(*n.WebhookURL)
		if val != "" && val != "********" {
			u, err := url.Parse(val)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("invalid webhook_url: must be a valid http or https URL")
			}
			cfg.WebhookURL = val
			envUpdates["WEBHOOK_URL"] = val
		} else if val == "" {
			cfg.WebhookURL = ""
			envUpdates["WEBHOOK_URL"] = ""
		}
	}
	if n.WatchdogPingURL != nil {
		val := strings.TrimSpace(*n.WatchdogPingURL)
		if val != "" && val != "********" {
			u, err := url.Parse(val)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("invalid watchdog_ping_url: must be a valid http or https URL")
			}
			cfg.WatchdogPingURL = val
			envUpdates["WATCHDOG_PING_URL"] = val
		} else if val == "" {
			cfg.WatchdogPingURL = ""
			envUpdates["WATCHDOG_PING_URL"] = ""
		}
	}
	if n.WebhookTimeoutSec != nil && *n.WebhookTimeoutSec > 0 {
		timeout := *n.WebhookTimeoutSec
		if timeout > 30 {
			timeout = 30
		}
		cfg.WebhookTimeoutSec = timeout
		envUpdates["WEBHOOK_TIMEOUT"] = strconv.Itoa(timeout)
	}
	if n.WebhookMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*n.WebhookMode))
		if mode != "" && mode != "apprise" && mode != "custom" {
			return fmt.Errorf("invalid webhook_mode: must be 'apprise' or 'custom'")
		}
		if mode == "" {
			mode = "apprise"
		}
		cfg.WebhookMode = mode
		envUpdates["WEBHOOK_MODE"] = mode
	}
	if n.WebhookURLs != nil {
		val := strings.TrimSpace(*n.WebhookURLs)
		if val != "********" {
			cfg.WebhookURLs = val
			envUpdates["WEBHOOK_URLS"] = val
		}
	}
	if n.WebhookTag != nil {
		val := strings.TrimSpace(*n.WebhookTag)
		cfg.WebhookTag = val
		envUpdates["WEBHOOK_TAG"] = val
	}
	if n.WebhookFormat != nil {
		format := strings.ToLower(strings.TrimSpace(*n.WebhookFormat))
		if format != "" && format != "text" && format != "markdown" && format != "html" {
			return fmt.Errorf("invalid webhook_format: must be 'text', 'markdown', or 'html'")
		}
		if format == "" {
			format = "text"
		}
		cfg.WebhookFormat = format
		envUpdates["WEBHOOK_FORMAT"] = format
	}
	if n.WebhookHeaders != nil {
		val := strings.TrimSpace(*n.WebhookHeaders)
		if val != "********" {
			if _, err := notifier.ValidateWebhookHeaders(val); err != nil {
				return err
			}
			cfg.WebhookHeaders = val
			envUpdates["WEBHOOK_HEADERS"] = val
		}
	}
	if n.WebhookTemplate != nil {
		val := *n.WebhookTemplate
		if err := notifier.ValidateWebhookTemplate(val); err != nil {
			return err
		}
		cfg.WebhookTemplate = val
		envUpdates["WEBHOOK_TEMPLATE"] = val
	}
	if n.WatchdogTimeoutSec != nil && *n.WatchdogTimeoutSec > 0 {
		cfg.WatchdogTimeoutSec = *n.WatchdogTimeoutSec
		envUpdates["WATCHDOG_TIMEOUT"] = strconv.Itoa(*n.WatchdogTimeoutSec)
	}
	return nil
}

func applyFeaturesPatch(cfg *config.Config, f *models.ConfigFeaturePatch, envUpdates map[string]string) {
	if f == nil || cfg == nil {
		return
	}
	if f.DebugMode != nil {
		cfg.DebugMode = *f.DebugMode
		envUpdates["DEBUG_MODE"] = strconv.FormatBool(*f.DebugMode)
	}
	if f.MCPReadOnly != nil {
		cfg.MCPReadOnly = *f.MCPReadOnly
		envUpdates["MCP_READ_ONLY"] = strconv.FormatBool(*f.MCPReadOnly)
	}
	if cfg.Features == nil {
		cfg.Features = make(map[string]bool)
	}
	applyFeatureToggle(cfg, "stale_lock_detection", "FEATURE_STALE_LOCK_DETECTION", f.StaleLockDetection, envUpdates)
	applyFeatureToggle(cfg, "rate_limit_backoff", "FEATURE_RATE_LIMIT_BACKOFF", f.RateLimitBackoff, envUpdates)
	applyFeatureToggle(cfg, "daemon_health_check", "FEATURE_DAEMON_HEALTH_CHECK", f.DaemonHealthCheck, envUpdates)
	applyFeatureToggle(cfg, "metrics_collection", "FEATURE_METRICS_COLLECTION", f.MetricsCollection, envUpdates)
	applyFeatureToggle(cfg, "smart_notifications", "FEATURE_SMART_NOTIFICATIONS", f.SmartNotifications, envUpdates)
	applyFeatureToggle(cfg, "webhook_alerts", "FEATURE_WEBHOOK_ALERTS", f.WebhookAlerts, envUpdates)
}

func applyFeatureToggle(cfg *config.Config, key, envKey string, ptr *bool, envUpdates map[string]string) {
	if ptr != nil {
		cfg.Features[key] = *ptr
		envUpdates[envKey] = strconv.FormatBool(*ptr)
	}
}
