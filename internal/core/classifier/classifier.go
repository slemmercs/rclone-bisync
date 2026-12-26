package classifier

import (
	"regexp"
	"strings"
)

// Category represents a standardized classification category for sync/rclone errors.
type Category string

const (
	CategoryUnknown           Category = "UNKNOWN"
	CategoryStaleLock         Category = "STALE_LOCK"
	CategoryNoListings        Category = "NO_LISTINGS"
	CategoryRateLimit         Category = "RATE_LIMIT"
	CategoryPermission        Category = "PERMISSION"
	CategoryNetwork           Category = "NETWORK"
	CategoryConflict          Category = "CONFLICT"
	CategoryDaemonError       Category = "DAEMON_ERROR"
	CategoryTooManyDeletes    Category = "TOO_MANY_DELETES"
	CategoryCheckAccessFailed Category = "CHECK_ACCESS_FAILED"
	CategoryResyncRequired    Category = "RESYNC_REQUIRED"
	CategoryDiskFull          Category = "DISK_FULL"
)

// ClassificationRule defines a single pattern matcher mapped to a category and reason.
type ClassificationRule struct {
	Category Category
	Reason   string
	Pattern  *regexp.Regexp
}

var classificationRules = []ClassificationRule{
	// 1. Critical safety aborts & canary access checks
	{
		Category: CategoryCheckAccessFailed,
		Reason:   "canary or access verification failure",
		Pattern:  regexp.MustCompile(`(?i)\b(rclone_test|checkaccess)\b`),
	},
	{
		Category: CategoryTooManyDeletes,
		Reason:   "safety delete limit exceeded",
		Pattern:  regexp.MustCompile(`(?i)\btoo many deletes\b`),
	},

	// 2. Specific lock & listings issues (must precede generic RESYNC_REQUIRED)
	{
		Category: CategoryStaleLock,
		Reason:   "prior bisync lock file found",
		Pattern:  regexp.MustCompile(`(?i)\bprior (?:bisync )?lock file found\b`),
	},
	{
		Category: CategoryNoListings,
		Reason:   "cannot find prior bisync listings",
		Pattern:  regexp.MustCompile(`(?i)\bcannot find prior\b`),
	},

	// 3. General bisync fatal abort requiring --resync
	{
		Category: CategoryResyncRequired,
		Reason:   "bisync fatal error requiring --resync",
		Pattern:  regexp.MustCompile(`(?i)\b(must run --resync|bisync aborted.*--resync|bisync aborted)\b`),
	},

	// 4. Daemon failures
	{
		Category: CategoryDaemonError,
		Reason:   "rclone daemon or rcd process failure",
		Pattern:  regexp.MustCompile(`(?i)\b(daemon connection refused|connection refused to daemon|rcd\b)`),
	},

	// 5. Rate limits and quota exhaustion
	{
		Category: CategoryRateLimit,
		Reason:   "rate limiting or quota exceeded",
		Pattern:  regexp.MustCompile(`(?i)\b(HTTP\s+429\b|429\s+Too Many Requests|rate\s*limit|quota\s*exceeded|storagequotaexceeded|too many requests)\b`),
	},

	// 6. Authentication, permissions, and access denial
	{
		Category: CategoryPermission,
		Reason:   "permission denied or authentication failure",
		Pattern:  regexp.MustCompile(`(?i)\b(HTTP\s+(401|403)\b|(401|403)\s+(Unauthorized|Forbidden)|permission denied|unauthorized|invalid_grant|token (expired|revoked)|access denied|forbidden)\b`),
	},

	// 7. Network connectivity, timeouts, DNS, EOF
	{
		Category: CategoryNetwork,
		Reason:   "network connectivity or transport timeout",
		Pattern:  regexp.MustCompile(`(?i)\b(timed?\s*out|timeout|connection (refused|reset)|network (unreachable|down)|tls handshake|no such host|i/o timeout|\bEOF\b|context deadline exceeded)\b`),
	},

	// 8. Disk full
	{
		Category: CategoryDiskFull,
		Reason:   "no disk space available",
		Pattern:  regexp.MustCompile(`(?i)\b(no space left on device|disk full|insufficient disk space|low_disk_space)\b`),
	},

	// 9. Conflicts (isolated word, not flags or options)
	{
		Category: CategoryConflict,
		Reason:   "sync conflict detected",
		Pattern:  regexp.MustCompile(`(?i)(^|[^\w\-])conflict([^\w\-]|$)|conflict detected|conflicting`),
	},
}

// ClassifyError classifies error message into categories for targeted automated recovery and alerting.
// It returns the standardized string representation of Category for backwards compatibility.
func ClassifyError(errorMsg string) string {
	cat, _ := ClassifyErrorWithReason(errorMsg)
	return string(cat)
}

// ClassifyErrorWithReason classifies an error message and returns both the Category and human-readable reason.
func ClassifyErrorWithReason(errorMsg string) (Category, string) {
	trimmed := strings.TrimSpace(errorMsg)
	if trimmed == "" {
		return CategoryUnknown, "empty error message"
	}

	// Cap input length to prevent excessive regex scanning on huge traces while preserving
	// the tail of the message where fatal abort and error reasons reside.
	const maxScanLen = 8192
	if len(trimmed) > maxScanLen {
		trimmed = trimmed[len(trimmed)-maxScanLen:]
	}

	for _, rule := range classificationRules {
		if rule.Pattern.MatchString(trimmed) {
			return rule.Category, rule.Reason
		}
	}

	return CategoryUnknown, "unrecognized error message"
}
