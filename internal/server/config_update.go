package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func parseConfigUpdate(r *http.Request) (models.UpdateConfigRequest, error) {
	var req models.UpdateConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return req, fmt.Errorf("malformed request payload: %w", err)
	}
	return req, nil
}

func applyGlobalDefaultsUpdates(cfg *config.Config, gd *models.GlobalDefaults, envUpdates map[string]string) error {
	if gd.MaxDelete <= 0 || gd.MaxDelete > 100 {
		return fmt.Errorf("invalid max_delete percentage: must be between 1 and 100")
	}
	if gd.ConflictResolve != "" {
		validStrategies := map[string]bool{"newer": true, "older": true, "larger": true, "smaller": true, "path1": true, "path2": true, "none": true}
		if !validStrategies[strings.ToLower(gd.ConflictResolve)] {
			return fmt.Errorf("invalid conflict_resolve strategy: %s", gd.ConflictResolve)
		}
		envUpdates["GLOBAL_CONFLICT_RESOLVE"] = gd.ConflictResolve
	}
	if gd.CompareMode != "" {
		validModes := map[string]bool{
			"modtime":               true,
			"size,modtime":          true,
			"checksum":              true,
			"size,modtime,checksum": true,
		}
		if !validModes[strings.ToLower(gd.CompareMode)] {
			return fmt.Errorf("invalid compare_mode: %s", gd.CompareMode)
		}
		envUpdates["GLOBAL_COMPARE_MODE"] = gd.CompareMode
	}

	envUpdates["GLOBAL_MAX_DELETE"] = strconv.Itoa(gd.MaxDelete)
	envUpdates["GLOBAL_CANARY_VALIDATION"] = strconv.FormatBool(gd.CanaryValidation)
	envUpdates["GLOBAL_REMOVE_EMPTY_DIRS"] = strconv.FormatBool(gd.RemoveEmptyDirs)
	envUpdates["GLOBAL_CREATE_EMPTY_DIRS"] = strconv.FormatBool(gd.CreateEmptyDirs)
	envUpdates["GLOBAL_LOCK_EXPLORER_REMOTE"] = strconv.FormatBool(gd.LockExplorerRemote)

	if gd.CustomFlags != "" {
		cfg.RcloneCommonArgs = strings.Fields(gd.CustomFlags)
		envUpdates["RCLONE_COMMON_ARGS"] = gd.CustomFlags
	}
	if gd.DefaultLocalPath != "" {
		cfg.LocalPath = gd.DefaultLocalPath
		envUpdates["LOCAL_PATH"] = gd.DefaultLocalPath
	}
	if gd.DefaultRemotePath != "" {
		cfg.RemotePath = gd.DefaultRemotePath
		envUpdates["REMOTE_PATH"] = gd.DefaultRemotePath
	}
	cfg.GlobalDefaults = *gd
	return nil
}

func applySubsystemConfigUpdates(cfg *config.Config, req models.UpdateConfigRequest, envUpdates map[string]string) {
	applyDaemonUpdates(cfg, req.Daemon, envUpdates)
	applyLoggingUpdates(cfg, req.Logging, envUpdates)
	applyCleanupUpdates(cfg, req.Cleanup, envUpdates)
	applyTelemetryUpdates(cfg, req.Telemetry, envUpdates)
	applyNotificationsUpdates(cfg, req.Notifications, envUpdates)
	applyFeaturesUpdates(cfg, req.Features, envUpdates)
}
