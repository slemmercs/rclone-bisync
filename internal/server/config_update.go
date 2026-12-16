package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

func parseConfigUpdate(r *http.Request) (models.UpdateConfigRequest, error) {
	var req models.UpdateConfigRequest
	// Limit request payload to 1MB to prevent memory exhaustion attacks
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, fmt.Errorf("malformed request payload: %w", err)
	}
	// Check for extraneous trailing tokens after the JSON object
	if dec.More() {
		return req, fmt.Errorf("malformed request payload: unexpected trailing content")
	}
	var trailingToken json.Token
	if err := dec.Decode(&trailingToken); err != io.EOF {
		if err != nil {
			return req, fmt.Errorf("malformed request payload: %w", err)
		}
		return req, fmt.Errorf("malformed request payload: unexpected trailing tokens")
	}
	return req, nil
}

func applyGlobalDefaultsPatch(cfg *config.Config, p *models.GlobalDefaultsPatch, envUpdates map[string]string) error {
	if p == nil || cfg == nil {
		return nil
	}
	if p.MaxDelete != nil {
		val := *p.MaxDelete
		if val <= 0 || val > 100 {
			return fmt.Errorf("invalid max_delete percentage: must be between 1 and 100")
		}
		cfg.GlobalDefaults.MaxDelete = val
		envUpdates["GLOBAL_MAX_DELETE"] = strconv.Itoa(val)
	}
	if p.CanaryValidation != nil {
		cfg.GlobalDefaults.CanaryValidation = *p.CanaryValidation
		envUpdates["GLOBAL_CANARY_VALIDATION"] = strconv.FormatBool(*p.CanaryValidation)
	}
	if p.ConflictResolve != nil {
		cr := strings.ToLower(strings.TrimSpace(*p.ConflictResolve))
		if !profiles.IsValidConflictMode(cr) {
			return fmt.Errorf("invalid conflict_resolve strategy: %s", *p.ConflictResolve)
		}
		cfg.GlobalDefaults.ConflictResolve = cr
		envUpdates["GLOBAL_CONFLICT_RESOLVE"] = cr
	}
	if p.CompareMode != nil {
		cm := strings.ToLower(strings.TrimSpace(*p.CompareMode))
		if !profiles.IsValidCompareMode(cm) {
			return fmt.Errorf("invalid compare_mode: %s", *p.CompareMode)
		}
		cfg.GlobalDefaults.CompareMode = cm
		envUpdates["GLOBAL_COMPARE_MODE"] = cm
	}
	if p.RemoveEmptyDirs != nil {
		cfg.GlobalDefaults.RemoveEmptyDirs = *p.RemoveEmptyDirs
		envUpdates["GLOBAL_REMOVE_EMPTY_DIRS"] = strconv.FormatBool(*p.RemoveEmptyDirs)
	}
	if p.CreateEmptyDirs != nil {
		cfg.GlobalDefaults.CreateEmptyDirs = *p.CreateEmptyDirs
		envUpdates["GLOBAL_CREATE_EMPTY_DIRS"] = strconv.FormatBool(*p.CreateEmptyDirs)
	}
	if p.LockExplorerRemote != nil {
		cfg.GlobalDefaults.LockExplorerRemote = *p.LockExplorerRemote
		envUpdates["GLOBAL_LOCK_EXPLORER_REMOTE"] = strconv.FormatBool(*p.LockExplorerRemote)
	}
	if p.CustomFlags != nil {
		flagsStr := strings.TrimSpace(*p.CustomFlags)
		if flagsStr != "" {
			parsedArgs, err := profiles.ValidateCustomFlags(flagsStr)
			if err != nil {
				return fmt.Errorf("invalid custom_flags: %w", err)
			}
			cfg.RcloneCommonArgs = parsedArgs
		} else {
			cfg.RcloneCommonArgs = nil
		}
		cfg.GlobalDefaults.CustomFlags = flagsStr
		envUpdates["RCLONE_COMMON_ARGS"] = flagsStr
	}
	if p.DefaultLocalPath != nil {
		raw := strings.TrimSpace(*p.DefaultLocalPath)
		if raw != "" {
			if strings.HasPrefix(raw, "-") {
				return fmt.Errorf("invalid default_local_path: leading flag characters not allowed")
			}
			if strings.Contains(raw, "..") {
				return fmt.Errorf("invalid default_local_path: path traversal not allowed")
			}
		}
		cfg.LocalPath = *p.DefaultLocalPath
		cfg.GlobalDefaults.DefaultLocalPath = *p.DefaultLocalPath
		envUpdates["LOCAL_PATH"] = *p.DefaultLocalPath
	}
	if p.DefaultRemotePath != nil {
		raw := strings.TrimSpace(*p.DefaultRemotePath)
		if raw != "" {
			if strings.HasPrefix(raw, "-") {
				return fmt.Errorf("invalid default_remote_path: leading flag characters not allowed")
			}
			if strings.Contains(raw, "..") {
				return fmt.Errorf("invalid default_remote_path: path traversal not allowed")
			}
		}
		cfg.RemotePath = *p.DefaultRemotePath
		cfg.GlobalDefaults.DefaultRemotePath = *p.DefaultRemotePath
		envUpdates["REMOTE_PATH"] = *p.DefaultRemotePath
	}
	return nil
}

func buildConfigPatch(cur *config.Config, req models.UpdateConfigRequest) (*config.Config, map[string]string, error) {
	if cur == nil {
		return nil, nil, fmt.Errorf("server configuration not initialized")
	}
	next := cur.Clone()
	envUpdates := make(map[string]string)

	if req.GlobalDefaults != nil {
		if err := applyGlobalDefaultsPatch(next, req.GlobalDefaults, envUpdates); err != nil {
			return nil, nil, err
		}
	}

	applyDaemonPatch(next, req.Daemon, envUpdates)
	applyLoggingPatch(next, req.Logging, envUpdates)
	applyCleanupPatch(next, req.Cleanup, envUpdates)
	applyTelemetryPatch(next, req.Telemetry, envUpdates)
	if err := applyNotificationsPatch(next, req.Notifications, envUpdates); err != nil {
		return nil, nil, err
	}
	applyFeaturesPatch(next, req.Features, envUpdates)

	return next, envUpdates, nil
}
