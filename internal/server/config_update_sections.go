package server

import (
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func applyDaemonUpdates(cfg *config.Config, d *models.ConfigDaemonSettings, envUpdates map[string]string) {
	if d == nil || cfg == nil {
		return
	}
	if d.JobTimeoutSeconds > 0 {
		cfg.JobTimeoutSeconds = d.JobTimeoutSeconds
		envUpdates["JOB_TIMEOUT_SECONDS"] = strconv.Itoa(d.JobTimeoutSeconds)
	}
	if d.LockStaleTimeoutSeconds > 0 {
		cfg.LockStaleTimeoutSeconds = d.LockStaleTimeoutSeconds
		envUpdates["LOCK_STALE_TIMEOUT_SECONDS"] = strconv.Itoa(d.LockStaleTimeoutSeconds)
	}
	if d.JobPollInitialSleepSec > 0 {
		cfg.JobPollInitialSleepSec = d.JobPollInitialSleepSec
		envUpdates["JOB_POLL_INITIAL_SLEEP"] = strconv.FormatFloat(d.JobPollInitialSleepSec, 'f', -1, 64)
	}
	if d.JobPollMaxSleepSec > 0 {
		cfg.JobPollMaxSleepSec = d.JobPollMaxSleepSec
		envUpdates["JOB_POLL_MAX_SLEEP"] = strconv.FormatFloat(d.JobPollMaxSleepSec, 'f', -1, 64)
	}
	if d.JobPollBackoffMultiplier > 0 {
		cfg.JobPollBackoffMultiplier = d.JobPollBackoffMultiplier
		envUpdates["JOB_POLL_BACKOFF_MULTIPLIER"] = strconv.FormatFloat(d.JobPollBackoffMultiplier, 'f', -1, 64)
	}
	if d.RateLimitBackoffHours > 0 {
		cfg.RateLimitBackoffHours = d.RateLimitBackoffHours
		envUpdates["RATE_LIMIT_BACKOFF_HOURS"] = strconv.FormatFloat(d.RateLimitBackoffHours, 'f', -1, 64)
	}
	cfg.CheckStaleLocks = d.CheckStaleLocks
	envUpdates["CHECK_STALE_LOCKS"] = strconv.FormatBool(d.CheckStaleLocks)
	cfg.RateLimitRetryAfterBackoff = d.RateLimitRetryAfterBackoff
	envUpdates["RATE_LIMIT_RETRY_AFTER_BACKOFF"] = strconv.FormatBool(d.RateLimitRetryAfterBackoff)
}

func applyLoggingUpdates(cfg *config.Config, l *models.ConfigLoggingSettings, envUpdates map[string]string) {
	if l == nil || cfg == nil {
		return
	}
	if l.MaxLogSizeMB > 0 {
		cfg.MaxLogSizeMB = l.MaxLogSizeMB
		envUpdates["MAX_LOG_SIZE_MB"] = strconv.Itoa(l.MaxLogSizeMB)
	}
	if l.LogBackupCount > 0 {
		cfg.LogBackupCount = l.LogBackupCount
		envUpdates["LOG_BACKUP_COUNT"] = strconv.Itoa(l.LogBackupCount)
	}
}

func applyCleanupUpdates(cfg *config.Config, c *models.ConfigCleanupSettings, envUpdates map[string]string) {
	if c == nil || cfg == nil {
		return
	}
	raw := strings.TrimSpace(c.FilesToCleanup)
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

func applyTelemetryUpdates(cfg *config.Config, t *models.ConfigTelemetrySettings, envUpdates map[string]string) {
	if t == nil || cfg == nil {
		return
	}
	cfg.EnableMetrics = t.EnableMetrics
	envUpdates["ENABLE_METRICS"] = strconv.FormatBool(t.EnableMetrics)
	if t.MetricsMaxEntries > 0 {
		cfg.MetricsMaxEntries = t.MetricsMaxEntries
		envUpdates["METRICS_MAX_ENTRIES"] = strconv.Itoa(t.MetricsMaxEntries)
	}
	if t.MetricsMaxBackups > 0 {
		cfg.MetricsMaxBackups = t.MetricsMaxBackups
		envUpdates["METRICS_MAX_BACKUPS"] = strconv.Itoa(t.MetricsMaxBackups)
	}
}

func applyNotificationsUpdates(cfg *config.Config, n *models.ConfigNotificationSettings, envUpdates map[string]string) {
	if n == nil || cfg == nil {
		return
	}
	if n.AppName != "" {
		cfg.NotificationAppName = n.AppName
		envUpdates["NOTIFICATION_APP_NAME"] = n.AppName
	}
	if n.SuccessIntervalMin > 0 {
		cfg.SuccessNotificationIntervalMin = n.SuccessIntervalMin
		envUpdates["SUCCESS_NOTIFICATION_INTERVAL_MIN"] = strconv.FormatFloat(n.SuccessIntervalMin, 'f', -1, 64)
	}
	if n.ErrorRepeatHours > 0 {
		cfg.ErrorNotificationRepeatHours = n.ErrorRepeatHours
		envUpdates["ERROR_NOTIFICATION_REPEAT_HOURS"] = strconv.FormatFloat(n.ErrorRepeatHours, 'f', -1, 64)
	}
	if n.WebhookURL != "" && n.WebhookURL != "********" {
		cfg.WebhookURL = strings.TrimSpace(n.WebhookURL)
		envUpdates["WEBHOOK_URL"] = cfg.WebhookURL
	}
	if n.WatchdogPingURL != "" && n.WatchdogPingURL != "********" {
		cfg.WatchdogPingURL = strings.TrimSpace(n.WatchdogPingURL)
		envUpdates["WATCHDOG_PING_URL"] = cfg.WatchdogPingURL
	}
	if n.WebhookTimeoutSec > 0 {
		cfg.WebhookTimeoutSec = n.WebhookTimeoutSec
		envUpdates["WEBHOOK_TIMEOUT"] = strconv.Itoa(n.WebhookTimeoutSec)
	}
	if n.WatchdogTimeoutSec > 0 {
		cfg.WatchdogTimeoutSec = n.WatchdogTimeoutSec
		envUpdates["WATCHDOG_TIMEOUT"] = strconv.Itoa(n.WatchdogTimeoutSec)
	}
}

func applyFeaturesUpdates(cfg *config.Config, f *models.ConfigFeatureSettings, envUpdates map[string]string) {
	if f == nil || cfg == nil {
		return
	}
	cfg.DebugMode = f.DebugMode
	envUpdates["DEBUG_MODE"] = strconv.FormatBool(f.DebugMode)
	cfg.MCPReadOnly = f.MCPReadOnly
	envUpdates["MCP_READ_ONLY"] = strconv.FormatBool(f.MCPReadOnly)

	if cfg.Features == nil {
		cfg.Features = make(map[string]bool)
	}
	cfg.Features["stale_lock_detection"] = f.StaleLockDetection
	envUpdates["FEATURE_STALE_LOCK_DETECTION"] = strconv.FormatBool(f.StaleLockDetection)
	cfg.Features["rate_limit_backoff"] = f.RateLimitBackoff
	envUpdates["FEATURE_RATE_LIMIT_BACKOFF"] = strconv.FormatBool(f.RateLimitBackoff)
	cfg.Features["daemon_health_check"] = f.DaemonHealthCheck
	envUpdates["FEATURE_DAEMON_HEALTH_CHECK"] = strconv.FormatBool(f.DaemonHealthCheck)
	cfg.Features["metrics_collection"] = f.MetricsCollection
	envUpdates["FEATURE_METRICS_COLLECTION"] = strconv.FormatBool(f.MetricsCollection)
	cfg.Features["smart_notifications"] = f.SmartNotifications
	envUpdates["FEATURE_SMART_NOTIFICATIONS"] = strconv.FormatBool(f.SmartNotifications)
	cfg.Features["webhook_alerts"] = f.WebhookAlerts
	envUpdates["FEATURE_WEBHOOK_ALERTS"] = strconv.FormatBool(f.WebhookAlerts)
}
