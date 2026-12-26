package models

// Ptr returns a pointer to the given value of any type.
func Ptr[T any](v T) *T {
	return &v
}

// GlobalDefaultsPatch represents a partial update for baseline operational settings.
type GlobalDefaultsPatch struct {
	MaxDelete          *int    `json:"max_delete,omitempty"`
	CanaryValidation   *bool   `json:"canary_validation,omitempty"`
	ConflictResolve    *string `json:"conflict_resolve,omitempty"`
	CompareMode        *string `json:"compare_mode,omitempty"`
	RemoveEmptyDirs    *bool   `json:"remove_empty_dirs,omitempty"`
	CreateEmptyDirs    *bool   `json:"create_empty_dirs,omitempty"`
	LockExplorerRemote *bool   `json:"lock_explorer_remote,omitempty"`
	CustomFlags        *string `json:"custom_flags,omitempty"`
	DefaultLocalPath   *string `json:"default_local_path,omitempty"`
	DefaultRemotePath  *string `json:"default_remote_path,omitempty"`
}

// ConfigDaemonPatch represents a partial update for daemon scheduling, timeout, and backoff settings.
type ConfigDaemonPatch struct {
	JobPollInitialSleepSec     *float64 `json:"job_poll_initial_sleep_sec,omitempty"`
	JobPollMaxSleepSec         *float64 `json:"job_poll_max_sleep_sec,omitempty"`
	JobPollBackoffMultiplier   *float64 `json:"job_poll_backoff_multiplier,omitempty"`
	JobTimeoutSeconds          *int     `json:"job_timeout_seconds,omitempty"`
	LockStaleTimeoutSeconds    *int     `json:"lock_stale_timeout_seconds,omitempty"`
	RateLimitBackoffHours      *float64 `json:"rate_limit_backoff_hours,omitempty"`
	RateLimitRetryAfterBackoff *bool    `json:"rate_limit_retry_after_backoff,omitempty"`
	CheckStaleLocks            *bool    `json:"check_stale_locks,omitempty"`
	MinFreeSpaceGB             *float64 `json:"min_free_space_gb,omitempty"`
	PreflightRemoteProbe       *bool    `json:"preflight_remote_probe,omitempty"`
}

// ConfigLoggingPatch represents a partial update for log file size and backup retention.
type ConfigLoggingPatch struct {
	MaxLogSizeMB   *int `json:"max_log_size_mb,omitempty"`
	LogBackupCount *int `json:"log_backup_count,omitempty"`
}

// ConfigCleanupPatch represents a partial update for post-sync file cleanup globs.
type ConfigCleanupPatch struct {
	FilesToCleanup *string `json:"files_to_cleanup,omitempty"`
}

// ConfigTelemetryPatch represents a partial update for telemetry and metrics collection settings.
type ConfigTelemetryPatch struct {
	EnableMetrics     *bool `json:"enable_metrics,omitempty"`
	MetricsMaxEntries *int  `json:"metrics_max_entries,omitempty"`
	MetricsMaxBackups *int  `json:"metrics_max_backups,omitempty"`
}

// ConfigFeaturePatch represents a partial update for subsystem feature flags and debug toggles.
type ConfigFeaturePatch struct {
	DebugMode          *bool `json:"debug_mode,omitempty"`
	MCPReadOnly        *bool `json:"mcp_read_only,omitempty"`
	StaleLockDetection *bool `json:"stale_lock_detection,omitempty"`
	RateLimitBackoff   *bool `json:"rate_limit_backoff,omitempty"`
	DaemonHealthCheck  *bool `json:"daemon_health_check,omitempty"`
	MetricsCollection  *bool `json:"metrics_collection,omitempty"`
	SmartNotifications *bool `json:"smart_notifications,omitempty"`
	WebhookAlerts      *bool `json:"webhook_alerts,omitempty"`
}

// ConfigNotificationPatch represents a partial update for alerting webhook endpoints and throttling.
type ConfigNotificationPatch struct {
	AppName            *string  `json:"app_name,omitempty"`
	SuccessIntervalMin *float64 `json:"success_interval_min,omitempty"`
	ErrorRepeatHours   *float64 `json:"error_repeat_hours,omitempty"`
	WebhookURL         *string  `json:"webhook_url,omitempty"`
	WebhookTimeoutSec  *int     `json:"webhook_timeout_sec,omitempty"`
	WebhookMode        *string  `json:"webhook_mode,omitempty"`
	WebhookURLs        *string  `json:"webhook_urls,omitempty"`
	WebhookTag         *string  `json:"webhook_tag,omitempty"`
	WebhookFormat      *string  `json:"webhook_format,omitempty"`
	WebhookHeaders     *string  `json:"webhook_headers,omitempty"`
	WebhookTemplate    *string  `json:"webhook_template,omitempty"`
	WatchdogPingURL    *string  `json:"watchdog_ping_url,omitempty"`
	WatchdogTimeoutSec *int     `json:"watchdog_timeout_sec,omitempty"`
}
