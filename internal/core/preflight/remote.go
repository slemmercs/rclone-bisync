package preflight

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

var (
	querySecretRegex  = regexp.MustCompile(`([?&](?:token|access_token|refresh_token|key|api_key|sig|signature|x-amz-signature|x-amz-security-token|password|secret|auth)=)[^&\s"'<>]+`)
	bearerHeaderRegex = regexp.MustCompile(`(?i)(Bearer\s+)[A-Za-z0-9\-._~+/]+=*`)
)

func sanitizeProbeError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, pat := range security.SensitiveValueRegexes {
		s = pat.ReplaceAllString(s, security.RedactedString)
	}
	s = querySecretRegex.ReplaceAllString(s, "${1}"+security.RedactedString)
	s = bearerHeaderRegex.ReplaceAllString(s, "${1}"+security.RedactedString)
	return s
}

// DefaultRemoteProbeTimeout bounds the lightweight pre-flight remote reachability probe.
const DefaultRemoteProbeTimeout = 5 * time.Second

// RemoteProbeClient defines the minimal Rclone RC operations needed for a pre-flight probe.
type RemoteProbeClient interface {
	GetRemoteAboutWithError(ctx context.Context, remote string) (map[string]interface{}, error)
	ListDirectory(ctx context.Context, remote, path string) client.DirectoryListing
}

// RemoteProbeResult describes the outcome of a lightweight remote OAuth/reachability check.
type RemoteProbeResult struct {
	Remote   string              `json:"remote"`
	OK       bool                `json:"ok"`
	Skipped  bool                `json:"skipped,omitempty"`
	Category classifier.Category `json:"category,omitempty"`
	Message  string              `json:"message"`
	Guidance string              `json:"guidance,omitempty"`
	Err      error               `json:"-"`
}

// ExtractRemoteName parses the remote name from a remote path such as "gdrive:docs".
// Returns "" for empty or local filesystem paths.
func ExtractRemoteName(remotePath string) string {
	trimmed := strings.TrimSpace(remotePath)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../") {
		return ""
	}
	idx := strings.Index(trimmed, ":")
	if idx <= 0 {
		return ""
	}
	name := strings.TrimSpace(trimmed[:idx])
	if name == "" || strings.ContainsAny(name, "/\\") {
		return ""
	}
	return name
}

// ProbeRemoteHealth executes a lightweight, short-timeout check against the remote.
// It tries operations/about first and falls back to operations/list on non-auth errors.
func ProbeRemoteHealth(ctx context.Context, remotePath string, probeClient RemoteProbeClient, timeout time.Duration) RemoteProbeResult {
	remote := ExtractRemoteName(remotePath)
	if remote == "" {
		return RemoteProbeResult{
			OK:      true,
			Skipped: true,
			Message: "remote probe skipped (local or empty remote path)",
		}
	}
	if probeClient == nil {
		err := fmt.Errorf("remote probe client is not configured for %q", remote)
		return RemoteProbeResult{
			Remote:   remote,
			OK:       false,
			Category: classifier.CategoryDaemonError,
			Message:  err.Error(),
			Guidance: "Ensure the Rclone RC daemon is running and reachable.",
			Err:      err,
		}
	}
	if timeout <= 0 {
		timeout = DefaultRemoteProbeTimeout
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 1. Primary lightweight probe: operations/about
	if _, err := probeClient.GetRemoteAboutWithError(probeCtx, remote); err == nil {
		return RemoteProbeResult{
			Remote:  remote,
			OK:      true,
			Message: fmt.Sprintf("remote %q reachable and authentication valid", remote),
		}
	} else {
		// Fast-fail on clear auth/credential errors without redundant list call.
		if cat, _ := classifier.ClassifyErrorWithReason(err.Error()); cat == classifier.CategoryPermission {
			return classifyProbeFailure(remote, err.Error())
		}
	}

	// 2. Fallback probe: operations/list root (for backends that do not implement about)
	listing := probeClient.ListDirectory(probeCtx, remote, "")
	if listing.Error == "" {
		return RemoteProbeResult{
			Remote:  remote,
			OK:      true,
			Message: fmt.Sprintf("remote %q reachable and authentication valid", remote),
		}
	}

	return classifyProbeFailure(remote, listing.Error)
}

func classifyProbeFailure(remote, rawErr string) RemoteProbeResult {
	cat, reason := classifier.ClassifyErrorWithReason(rawErr)
	safeErr := sanitizeProbeError(rawErr)
	var guidance string
	switch cat {
	case classifier.CategoryPermission:
		guidance = fmt.Sprintf("Remote '%s' OAuth token expired or unauthorized — reconnect in Storage Remotes", remote)
	case classifier.CategoryNetwork:
		guidance = fmt.Sprintf("Remote '%s' is unreachable (%s) — check network connectivity, DNS, or retry shortly", remote, reason)
	case classifier.CategoryRateLimit:
		guidance = fmt.Sprintf("Remote '%s' is rate limited — wait before retrying sync", remote)
	case classifier.CategoryDaemonError:
		guidance = fmt.Sprintf("Rclone daemon error probing remote '%s' — verify daemon health", remote)
	default:
		guidance = fmt.Sprintf("Remote '%s' pre-flight probe failed (%s)", remote, reason)
	}
	err := fmt.Errorf("%s (%s)", guidance, safeErr)
	return RemoteProbeResult{
		Remote:   remote,
		OK:       false,
		Category: cat,
		Message:  guidance,
		Guidance: guidance,
		Err:      err,
	}
}
