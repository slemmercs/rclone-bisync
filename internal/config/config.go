package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config represents runtime settings for rclone-bisync.
type Config struct {
	EnvFilePath        string
	BaseDir            string
	LocalPath          string
	LocalPathExplicit  bool
	RemotePath         string
	RemotePathExplicit bool
	ProfileID          string
	ProfileName        string

	LogFile               string
	LockFile              string
	NotificationStateFile string
	MetricsFile           string
	RateLimitBackoffFile  string
	DaemonHealthFile      string
	PendingDeletionsFile  string
	ReviewDir             string
	ActiveReviewFile      string
	ReviewBackupsDir      string
	ReviewBackupTTLHours  float64
	MCPStatusFile         string
	AuditDBPath           string
	ProfilesFile          string
	ProfilesHistoryFile   string

	RCHost        string
	RCPort        int
	RCAPIURL      string
	RCAuthEnabled bool
	RCUser        string
	RCPass        string
	SecretsFile   string

	NotificationAppName            string
	SuccessNotificationIntervalMin float64
	ErrorNotificationRepeatHours   float64

	RcloneCommonArgs []string
	RcloneConfigFile string

	MaxLogSizeMB   int
	LogBackupCount int

	DaemonStartupTimeoutSec  int
	DaemonHealthCheckRetries int
	RetryDelaySec            float64

	JobPollInitialSleepSec   float64
	JobPollMaxSleepSec       float64
	JobPollBackoffMultiplier float64
	JobTimeoutSeconds        int

	RateLimitBackoffHours      float64
	RateLimitRetryAfterBackoff bool

	LockStaleTimeoutSeconds int
	CheckStaleLocks         bool

	EnableMetrics     bool
	MetricsMaxEntries int
	MetricsMaxBackups int

	FilesToCleanup []string

	ValidateConfigOnStartup bool
	RequireLocalPathExists  bool

	// MinFreeSpaceGB configures the pre-flight local disk free-space threshold before lock acquisition (0 disables).
	MinFreeSpaceGB float64
	// PreflightRemoteProbe enables a lightweight pre-flight OAuth/reachability check before launching bisync.
	PreflightRemoteProbe bool

	DebugMode          bool
	MCPReadOnly        bool
	MCPEnabled         bool
	MCPHost            string
	MCPPort            int
	DashboardAPIKey    string
	WebhookURL         string
	WebhookTimeoutSec  int
	WebhookMode        string
	WebhookURLs        string
	WebhookTag         string
	WebhookFormat      string
	WebhookHeaders     string
	WebhookTemplate    string
	WatchdogPingURL    string
	WatchdogTimeoutSec int

	GlobalDefaults GlobalDefaults

	Features map[string]bool

	TrustedProxies []string

	// AllowedLocalRoots restricts local filesystem access for ad-hoc transfers
	// and explorer operations when non-empty (parsed from ALLOWED_LOCAL_ROOTS).
	// Unset/empty leaves bare-metal installs unrestricted outside protected
	// control-plane directories; Docker defaults this to /data.
	AllowedLocalRoots []string
}

// Clone returns a deep copy of the Config struct, ensuring slice and map fields are isolated.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	cp := *c

	if c.RcloneCommonArgs != nil {
		cp.RcloneCommonArgs = make([]string, len(c.RcloneCommonArgs))
		copy(cp.RcloneCommonArgs, c.RcloneCommonArgs)
	}
	if c.FilesToCleanup != nil {
		cp.FilesToCleanup = make([]string, len(c.FilesToCleanup))
		copy(cp.FilesToCleanup, c.FilesToCleanup)
	}
	if c.TrustedProxies != nil {
		cp.TrustedProxies = make([]string, len(c.TrustedProxies))
		copy(cp.TrustedProxies, c.TrustedProxies)
	}
	if c.AllowedLocalRoots != nil {
		cp.AllowedLocalRoots = make([]string, len(c.AllowedLocalRoots))
		copy(cp.AllowedLocalRoots, c.AllowedLocalRoots)
	}
	if c.Features != nil {
		cp.Features = make(map[string]bool, len(c.Features))
		for k, v := range c.Features {
			cp.Features[k] = v
		}
	}
	return &cp
}

// LoadConfig discovers configuration files and loads runtime settings.
func LoadConfig(searchDirs ...string) (*Config, error) {
	home, _ := os.UserHomeDir()
	baseDir := filepath.Join(home, "rclone-bisync")

	var dirs []string
	for _, d := range searchDirs {
		if strings.TrimSpace(d) != "" {
			dirs = append(dirs, strings.TrimSpace(d))
		}
	}
	if len(dirs) == 0 {
		dirs = []string{
			baseDir,
			".",
		}
	}

	var secretsFile string
	var envFilePath string
	for _, d := range dirs {
		fi, err := os.Stat(d)
		if err == nil && !fi.IsDir() {
			_ = LoadEnvFile(d)
			if envFilePath == "" {
				envFilePath = d
			}
			secCandidate := filepath.Join(filepath.Dir(d), "rc-secrets.env")
			if _, serr := os.Stat(secCandidate); serr == nil && secretsFile == "" {
				secretsFile = secCandidate
			}
			_ = LoadEnvFile(secCandidate)
			baseDir = filepath.Dir(d)
			continue
		}
		secCandidate := filepath.Join(d, "rc-secrets.env")
		if _, serr := os.Stat(secCandidate); serr == nil && secretsFile == "" {
			secretsFile = secCandidate
		}
		_ = LoadEnvFile(secCandidate)
		bisyncCandidate := filepath.Join(d, "bisync.env")
		if _, berr := os.Stat(bisyncCandidate); berr == nil && envFilePath == "" {
			envFilePath = bisyncCandidate
		}
		_ = LoadEnvFile(bisyncCandidate)
		if err == nil && fi.IsDir() && d != "." {
			baseDir = d
		}
	}

	baseDir = getEnv("BASE_DIR", baseDir)
	if envFilePath == "" {
		envFilePath = filepath.Join(baseDir, "bisync.env")
	}
	if secretsFile == "" {
		secretsFile = filepath.Join(baseDir, "rc-secrets.env")
	}

	rcPass := os.Getenv("RC_PASS")
	rcAuthEnabled := true
	if rcAuthEnabled && rcPass == "" {
		return nil, fmt.Errorf("RC_PASS is not set in environment, bisync.env, or rc-secrets.env. Please configure RC_PASS to ensure authenticated access to Rclone RC")
	}

	localPathExplicit := strings.TrimSpace(os.Getenv("LOCAL_PATH")) != ""
	remotePathExplicit := strings.TrimSpace(os.Getenv("REMOTE_PATH")) != ""
	localPathRaw := getEnv("LOCAL_PATH", "~/gdrive")
	if strings.HasPrefix(localPathRaw, "~/") {
		localPathRaw = filepath.Join(home, localPathRaw[2:])
	}

	rcPort := getEnvInt("RC_PORT", 5572)
	rcHost := getEnv("RC_HOST", "localhost")
	rcAPIURL := fmt.Sprintf("http://%s:%d", rcHost, rcPort)

	defaultArgs := "--use-json-log --color NEVER " +
		"--check-access --check-first --track-renames --remove-empty-dirs --resilient --recover " +
		"--retries 4 --retries-sleep 15s --low-level-retries 10 --tpslimit 10 --tpslimit-burst 10 " +
		"--fast-list --buffer-size 32M --conflict-resolve newer --conflict-loser num"
	rawArgs := getEnv("RCLONE_COMMON_ARGS", defaultArgs)

	var filesToCleanup []string
	if rawClean := os.Getenv("FILES_TO_CLEANUP"); rawClean != "" {
		for _, p := range strings.Split(rawClean, ",") {
			if s := strings.TrimSpace(p); s != "" {
				filesToCleanup = append(filesToCleanup, s)
			}
		}
	}

	features := map[string]bool{
		"stale_lock_detection": getEnvBool("FEATURE_STALE_LOCK_DETECTION", true),
		"rate_limit_backoff":   getEnvBool("FEATURE_RATE_LIMIT_BACKOFF", true),
		"daemon_health_check":  getEnvBool("FEATURE_DAEMON_HEALTH_CHECK", true),
		"metrics_collection":   getEnvBool("FEATURE_METRICS_COLLECTION", true),
		"smart_notifications":  getEnvBool("FEATURE_SMART_NOTIFICATIONS", true),
		"webhook_alerts":       getEnvBool("FEATURE_WEBHOOK_ALERTS", false),
	}

	cfg := &Config{
		EnvFilePath:        envFilePath,
		BaseDir:            baseDir,
		LocalPath:          localPathRaw,
		LocalPathExplicit:  localPathExplicit,
		RemotePath:         getEnv("REMOTE_PATH", "gdrive:"),
		RemotePathExplicit: remotePathExplicit,

		LogFile:               getEnv("LOG_FILE", filepath.Join(baseDir, "bisync.log")),
		LockFile:              filepath.Join(baseDir, "bisync_gdrive.lock"),
		NotificationStateFile: filepath.Join(baseDir, "notification_state.json"),
		MetricsFile:           filepath.Join(baseDir, "metrics.jsonl"),
		RateLimitBackoffFile:  filepath.Join(baseDir, "rate_limit.flag"),
		DaemonHealthFile:      filepath.Join(baseDir, "daemon_health.json"),
		PendingDeletionsFile:  filepath.Join(baseDir, "pending_deletions.json"),
		ReviewDir:             filepath.Join(baseDir, "review_sessions"),
		ActiveReviewFile:      filepath.Join(baseDir, "active_review_session.json"),
		ReviewBackupsDir:      filepath.Join(baseDir, "review_backups"),
		ReviewBackupTTLHours:  getEnvFloat("REVIEW_BACKUP_TTL_HOURS", 48.0),
		MCPStatusFile:         filepath.Join(baseDir, "mcp_status.json"),
		AuditDBPath:           getEnv("AUDIT_DB_PATH", filepath.Join(baseDir, "audit.db")),
		ProfilesFile:          getEnv("PROFILES_FILE", filepath.Join(baseDir, "profiles.json")),
		ProfilesHistoryFile:   getEnv("PROFILES_HISTORY_FILE", filepath.Join(baseDir, "profiles_history.json")),

		RCHost:        rcHost,
		RCPort:        rcPort,
		RCAPIURL:      rcAPIURL,
		RCAuthEnabled: rcAuthEnabled,
		RCUser:        getEnv("RC_USER", "rclone"),
		RCPass:        rcPass,
		SecretsFile:   secretsFile,

		NotificationAppName:            getEnv("NOTIFICATION_APP_NAME", "Rclone Bisync"),
		SuccessNotificationIntervalMin: getEnvFloat("SUCCESS_NOTIFICATION_INTERVAL_MIN", 30),
		ErrorNotificationRepeatHours:   getEnvFloat("ERROR_NOTIFICATION_REPEAT_HOURS", 6),

		RcloneCommonArgs: splitArgs(rawArgs),
		RcloneConfigFile: getEnv("RCLONE_CONFIG", ""),

		MaxLogSizeMB:   getEnvInt("MAX_LOG_SIZE_MB", 5),
		LogBackupCount: getEnvInt("LOG_BACKUP_COUNT", 5),

		DaemonStartupTimeoutSec:  getEnvInt("DAEMON_STARTUP_TIMEOUT_SEC", 30),
		DaemonHealthCheckRetries: getEnvInt("DAEMON_HEALTH_CHECK_RETRIES", 2),
		RetryDelaySec:            getEnvFloat("RETRY_DELAY", 1),

		JobPollInitialSleepSec:   getEnvFloat("JOB_POLL_INITIAL_SLEEP", 2),
		JobPollMaxSleepSec:       getEnvFloat("JOB_POLL_MAX_SLEEP", 10),
		JobPollBackoffMultiplier: getEnvFloat("JOB_POLL_BACKOFF_MULTIPLIER", 1.5),
		JobTimeoutSeconds:        getEnvInt("JOB_TIMEOUT_SECONDS", 1800),

		RateLimitBackoffHours:      getEnvFloat("RATE_LIMIT_BACKOFF_HOURS", 1),
		RateLimitRetryAfterBackoff: getEnvBool("RATE_LIMIT_RETRY_AFTER_BACKOFF", true),

		LockStaleTimeoutSeconds: getEnvInt("LOCK_STALE_TIMEOUT_SECONDS", 3600),
		CheckStaleLocks:         getEnvBool("CHECK_STALE_LOCKS", true),

		EnableMetrics:     getEnvBool("ENABLE_METRICS", true),
		MetricsMaxEntries: getEnvInt("METRICS_MAX_ENTRIES", 1000),
		MetricsMaxBackups: getEnvInt("METRICS_MAX_BACKUPS", 5),

		FilesToCleanup: filesToCleanup,

		ValidateConfigOnStartup: getEnvBool("VALIDATE_CONFIG_ON_STARTUP", true),
		RequireLocalPathExists:  getEnvBool("REQUIRE_LOCAL_PATH_EXISTS", true),

		MinFreeSpaceGB:       getEnvFloat("MIN_FREE_SPACE_GB", 0),
		PreflightRemoteProbe: getEnvBool("PREFLIGHT_REMOTE_PROBE", false),

		DebugMode:          getEnvBool("DEBUG_MODE", false),
		MCPReadOnly:        getEnvBool("MCP_READ_ONLY", false),
		MCPEnabled:         getEnvBool("MCP_ENABLED", true),
		MCPHost:            getEnv("MCP_HOST", "127.0.0.1"),
		MCPPort:            getEnvInt("MCP_PORT", 8081),
		DashboardAPIKey:    getEnv("DASHBOARD_API_KEY", ""),
		WebhookURL:         os.Getenv("WEBHOOK_URL"),
		WebhookTimeoutSec:  getEnvInt("WEBHOOK_TIMEOUT", 10),
		WebhookMode:        getEnv("WEBHOOK_MODE", "apprise"),
		WebhookURLs:        os.Getenv("WEBHOOK_URLS"),
		WebhookTag:         os.Getenv("WEBHOOK_TAG"),
		WebhookFormat:      getEnv("WEBHOOK_FORMAT", "text"),
		WebhookHeaders:     os.Getenv("WEBHOOK_HEADERS"),
		WebhookTemplate:    os.Getenv("WEBHOOK_TEMPLATE"),
		WatchdogPingURL:    os.Getenv("WATCHDOG_PING_URL"),
		WatchdogTimeoutSec: getEnvInt("WATCHDOG_TIMEOUT", 5),

		GlobalDefaults: GlobalDefaults{
			MaxDelete:          getEnvInt("GLOBAL_MAX_DELETE", 50),
			CanaryValidation:   getEnvBool("GLOBAL_CANARY_VALIDATION", true),
			ConflictResolve:    getEnv("GLOBAL_CONFLICT_RESOLVE", "newer"),
			CompareMode:        getEnv("GLOBAL_COMPARE_MODE", "size,modtime"),
			RemoveEmptyDirs:    getEnvBool("GLOBAL_REMOVE_EMPTY_DIRS", true),
			CreateEmptyDirs:    getEnvBool("GLOBAL_CREATE_EMPTY_DIRS", true),
			LockExplorerRemote: getEnvBool("GLOBAL_LOCK_EXPLORER_REMOTE", true),
			CustomFlags:        getEnv("GLOBAL_CUSTOM_FLAGS", ""),
			DefaultLocalPath:   getEnv("GLOBAL_DEFAULT_LOCAL_PATH", ""),
			DefaultRemotePath:  getEnv("GLOBAL_DEFAULT_REMOTE_PATH", ""),
		},

		Features: features,

		TrustedProxies:    parseCommaList(getEnv("TRUSTED_PROXIES", os.Getenv("TRUSTED_PROXY_SUBNETS"))),
		AllowedLocalRoots: parseCommaList(getEnv("ALLOWED_LOCAL_ROOTS", "")),
	}

	return cfg, nil
}
