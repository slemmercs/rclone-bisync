package server

import (
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// buildConfigResponse constructs a GlobalConfigResponse from active config and defaults,
// masking sensitive webhook and watchdog URLs if present.
func buildConfigResponse(cfg *config.Config, globals models.GlobalDefaults) models.GlobalConfigResponse {
	daemonSettings := models.ConfigDaemonSettings{
		JobPollInitialSleepSec:     2,
		JobPollMaxSleepSec:         10,
		JobPollBackoffMultiplier:   1.5,
		JobTimeoutSeconds:          1800,
		LockStaleTimeoutSeconds:    3600,
		RateLimitBackoffHours:      1,
		RateLimitRetryAfterBackoff: true,
		CheckStaleLocks:            true,
	}

	loggingSettings := models.ConfigLoggingSettings{
		MaxLogSizeMB:   5,
		LogBackupCount: 5,
	}

	cleanupSettings := models.ConfigCleanupSettings{}

	telemetrySettings := models.ConfigTelemetrySettings{
		EnableMetrics:     true,
		MetricsMaxEntries: 1000,
		MetricsMaxBackups: 5,
	}

	notifSettings := models.ConfigNotificationSettings{
		AppName:            "Rclone Bisync",
		SuccessIntervalMin: 30,
		ErrorRepeatHours:   6,
		WebhookTimeoutSec:  10,
		WebhookMode:        "apprise",
		WebhookFormat:      "text",
		WatchdogTimeoutSec: 5,
	}

	featureSettings := models.ConfigFeatureSettings{
		DebugMode:          false,
		MCPReadOnly:        false,
		StaleLockDetection: true,
		RateLimitBackoff:   true,
		DaemonHealthCheck:  true,
		MetricsCollection:  true,
		SmartNotifications: true,
		WebhookAlerts:      false,
	}

	if cfg != nil {
		globals.DefaultLocalPath = cfg.LocalPath
		globals.DefaultRemotePath = cfg.RemotePath
		if globals.CustomFlags == "" && len(cfg.RcloneCommonArgs) > 0 {
			globals.CustomFlags = strings.Join(cfg.RcloneCommonArgs, " ")
		}

		if cfg.JobPollInitialSleepSec > 0 {
			daemonSettings.JobPollInitialSleepSec = cfg.JobPollInitialSleepSec
		}
		if cfg.JobPollMaxSleepSec > 0 {
			daemonSettings.JobPollMaxSleepSec = cfg.JobPollMaxSleepSec
		}
		if cfg.JobPollBackoffMultiplier > 0 {
			daemonSettings.JobPollBackoffMultiplier = cfg.JobPollBackoffMultiplier
		}
		if cfg.JobTimeoutSeconds > 0 {
			daemonSettings.JobTimeoutSeconds = cfg.JobTimeoutSeconds
		}
		if cfg.LockStaleTimeoutSeconds > 0 {
			daemonSettings.LockStaleTimeoutSeconds = cfg.LockStaleTimeoutSeconds
		}
		if cfg.RateLimitBackoffHours > 0 {
			daemonSettings.RateLimitBackoffHours = cfg.RateLimitBackoffHours
		}
		daemonSettings.RateLimitRetryAfterBackoff = cfg.RateLimitRetryAfterBackoff
		daemonSettings.CheckStaleLocks = cfg.CheckStaleLocks
		if cfg.MinFreeSpaceGB >= 0 {
			daemonSettings.MinFreeSpaceGB = cfg.MinFreeSpaceGB
		}
		daemonSettings.PreflightRemoteProbe = cfg.PreflightRemoteProbe

		if cfg.MaxLogSizeMB > 0 {
			loggingSettings.MaxLogSizeMB = cfg.MaxLogSizeMB
		}
		if cfg.LogBackupCount > 0 {
			loggingSettings.LogBackupCount = cfg.LogBackupCount
		}

		cleanupSettings.FilesToCleanup = strings.Join(cfg.FilesToCleanup, ", ")

		telemetrySettings.EnableMetrics = cfg.EnableMetrics
		if cfg.MetricsMaxEntries > 0 {
			telemetrySettings.MetricsMaxEntries = cfg.MetricsMaxEntries
		}
		if cfg.MetricsMaxBackups > 0 {
			telemetrySettings.MetricsMaxBackups = cfg.MetricsMaxBackups
		}

		if cfg.NotificationAppName != "" {
			notifSettings.AppName = cfg.NotificationAppName
		}
		if cfg.SuccessNotificationIntervalMin > 0 {
			notifSettings.SuccessIntervalMin = cfg.SuccessNotificationIntervalMin
		}
		if cfg.ErrorNotificationRepeatHours > 0 {
			notifSettings.ErrorRepeatHours = cfg.ErrorNotificationRepeatHours
		}
		if cfg.WebhookURL != "" {
			notifSettings.WebhookURL = "********"
		}
		if cfg.WebhookTimeoutSec > 0 {
			notifSettings.WebhookTimeoutSec = cfg.WebhookTimeoutSec
		}
		if cfg.WebhookMode != "" {
			notifSettings.WebhookMode = cfg.WebhookMode
		}
		if cfg.WebhookURLs != "" {
			notifSettings.WebhookURLs = "********"
		}
		if cfg.WebhookTag != "" {
			notifSettings.WebhookTag = cfg.WebhookTag
		}
		if cfg.WebhookFormat != "" {
			notifSettings.WebhookFormat = cfg.WebhookFormat
		}
		if cfg.WebhookHeaders != "" {
			notifSettings.WebhookHeaders = "********"
		}
		if cfg.WebhookTemplate != "" {
			notifSettings.WebhookTemplate = cfg.WebhookTemplate
		}
		if cfg.WatchdogPingURL != "" {
			notifSettings.WatchdogPingURL = "********"
		}
		if cfg.WatchdogTimeoutSec > 0 {
			notifSettings.WatchdogTimeoutSec = cfg.WatchdogTimeoutSec
		}

		featureSettings.DebugMode = cfg.DebugMode
		featureSettings.MCPReadOnly = cfg.MCPReadOnly
		if cfg.Features != nil {
			if v, ok := cfg.Features["stale_lock_detection"]; ok {
				featureSettings.StaleLockDetection = v
			}
			if v, ok := cfg.Features["rate_limit_backoff"]; ok {
				featureSettings.RateLimitBackoff = v
			}
			if v, ok := cfg.Features["daemon_health_check"]; ok {
				featureSettings.DaemonHealthCheck = v
			}
			if v, ok := cfg.Features["metrics_collection"]; ok {
				featureSettings.MetricsCollection = v
			}
			if v, ok := cfg.Features["smart_notifications"]; ok {
				featureSettings.SmartNotifications = v
			}
			if v, ok := cfg.Features["webhook_alerts"]; ok {
				featureSettings.WebhookAlerts = v
			}
		}
	}

	return models.GlobalConfigResponse{
		Status:         "success",
		GlobalDefaults: globals,
		Daemon:         daemonSettings,
		Logging:        loggingSettings,
		Cleanup:        cleanupSettings,
		Telemetry:      telemetrySettings,
		Notifications:  notifSettings,
		Features:       featureSettings,
	}
}
