package server

import (
	"fmt"
	"net/http"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// Config type aliases pointing to models for backward compatibility.
type ConfigDaemonSettings = models.ConfigDaemonSettings
type ConfigLoggingSettings = models.ConfigLoggingSettings
type ConfigCleanupSettings = models.ConfigCleanupSettings
type ConfigTelemetrySettings = models.ConfigTelemetrySettings
type ConfigFeatureSettings = models.ConfigFeatureSettings
type ConfigNotificationSettings = models.ConfigNotificationSettings
type GlobalConfigResponse = models.GlobalConfigResponse
type UpdateConfigRequest = models.UpdateConfigRequest

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	globals := s.getGlobalDefaults()
	resp := buildConfigResponse(cfg, globals)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	req, err := parseConfigUpdate(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	curCfg := s.currentConfig()
	if curCfg == nil {
		writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{
			Status: "error",
			Error:  "Server configuration not initialized",
		})
		return
	}

	nextConfig, envUpdates, err := buildConfigPatch(curCfg, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	envPath := curCfg.EnvFilePath
	if envPath == "" {
		envPath = "bisync.env"
	}
	if len(envUpdates) > 0 {
		if err := config.UpdateEnvKeys(envPath, envUpdates); err != nil {
			writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{
				Status: "error",
				Error:  fmt.Sprintf("Failed to persist configuration to %s: %v", envPath, err),
			})
			return
		}
	}

	// Atomic copy-on-write pointer swap across server, container, and domain services
	s.inflightMu.Lock()
	s.configMu.Lock()
	s.propagateConfigLocked(nextConfig)
	s.configMu.Unlock()
	s.inflightMu.Unlock()

	if s.AuditService != nil && len(envUpdates) > 0 {
		keys := make([]string, 0, len(envUpdates))
		for k := range envUpdates {
			keys = append(keys, k)
		}
		_, _ = s.AuditService.RecordEvent("", audit.ActionConfigUpdated, s.resolveActor(r), map[string]any{
			"updated_keys": keys,
			"env_path":     envPath,
		})
	}

	globals := s.getGlobalDefaults()
	resp := buildConfigResponse(s.currentConfig(), globals)
	writeJSON(w, http.StatusOK, resp)
}
