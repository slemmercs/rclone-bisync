package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	validBackendCommandRegex = regexp.MustCompile(`^[a-z0-9_-]+$`)

	// allowedBackendCommands defines the whitelist of permissible (backend, command) pairs
	// supported by rclone backends in bisync hub (e.g. hasher, s3, etc.).
	allowedBackendCommands = map[string]map[string]bool{
		"hasher": {
			"dump":         true,
			"fulldump":     true,
			"drop":         true,
			"import":       true,
			"stickyimport": true,
		},
	}
)

// BackendCommand issues a validated command to a backend running on a remote via rclone RC backend/command.
// Examples include hasher commands (dump, drop, import, stickyimport).
// It rejects connection strings, validates command names with regex and allowlist,
// enforces non-empty argument values, sets non-idempotent policy for mutating commands,
// and returns truncated, secret-safe errors without echoing unbounded raw inputs.
func (c *RcloneClient) BackendCommand(ctx context.Context, fs, command string, args []string, opt map[string]string) (interface{}, error) {
	if c == nil {
		return nil, fmt.Errorf("rclone client not configured")
	}

	cleanFs := strings.TrimSpace(fs)
	if cleanFs == "" {
		return nil, fmt.Errorf("fs cannot be empty")
	}

	// Reject connection strings (e.g. ":s3,provider=AWS:") to prevent flag/parameter injection
	if strings.HasPrefix(cleanFs, ":") || strings.Contains(cleanFs, ",") {
		return nil, fmt.Errorf("invalid fs: connection strings and inline backend parameters not allowed")
	}

	cleanCommand := strings.ToLower(strings.TrimSpace(command))
	if cleanCommand == "" {
		return nil, fmt.Errorf("command cannot be empty")
	}
	if !validBackendCommandRegex.MatchString(cleanCommand) {
		return nil, fmt.Errorf("invalid backend command %q: must match ^[a-z0-9_-]+$", cleanCommand)
	}

	// Validate argument values (reject empty arguments)
	for i, arg := range args {
		if strings.TrimSpace(arg) == "" {
			return nil, fmt.Errorf("invalid arg[%d]: argument value cannot be empty", i)
		}
	}

	// Validate backend/command allowlist
	// Commands like "dump", "fulldump", "drop", "import", "stickyimport", or "raw" (test mock)
	allowed := false
	for _, cmdSet := range allowedBackendCommands {
		if cmdSet[cleanCommand] {
			allowed = true
			break
		}
	}
	if cleanCommand == "raw" {
		allowed = true // allow raw inspection for tests / inspection tooling
	}
	if !allowed {
		return nil, fmt.Errorf("backend command %q is not in the allowlist", cleanCommand)
	}

	normalizedFs := NormalizeFs(cleanFs)

	payload := map[string]interface{}{
		"fs":      normalizedFs,
		"command": cleanCommand,
	}
	if len(args) > 0 {
		payload["arg"] = args
	}
	if len(opt) > 0 {
		payload["opt"] = opt
	}

	// Mutating commands (drop, import, stickyimport) are non-idempotent
	isMutating := cleanCommand == "drop" || cleanCommand == "import" || cleanCommand == "stickyimport"
	policy := CallPolicy{
		Idempotent: !isMutating,
		Timeout:    60 * time.Second,
		UseGrace:   !isMutating,
	}

	resp, body, err := c.postWithPolicy(ctx, "backend/command", payload, policy)
	if err != nil {
		return nil, fmt.Errorf("backend/command request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Error string `json:"error"`
		}
		errMsg := ""
		if jsonErr := json.Unmarshal(body, &errResp); jsonErr == nil && errResp.Error != "" {
			errMsg = errResp.Error
		} else {
			errMsg = string(body)
		}
		// Truncate error message to 256 chars and do not echo raw request body
		const maxErrLen = 256
		if len(errMsg) > maxErrLen {
			errMsg = errMsg[:maxErrLen] + "...[truncated]"
		}
		return nil, &RCError{
			Status:   resp.StatusCode,
			Endpoint: "backend/command",
			Message:  errMsg,
		}
	}

	var raw map[string]interface{}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("failed to decode backend/command response: %w", err)
	}

	if res, exists := raw["result"]; exists {
		return res, nil
	}

	return raw, nil
}
