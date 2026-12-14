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
	s.configMu.RLock()
	cfg := s.Config
	globals := s.getGlobalDefaults()
	resp := buildConfigResponse(cfg, globals)
	s.configMu.RUnlock()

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

	s.configMu.Lock()
	defer s.configMu.Unlock()

	if s.Config == nil {
		writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{
			Status: "error",
			Error:  "Server configuration not initialized",
		})
		return
	}

	nextConfig, envUpdates, err := buildConfigPatch(s.Config, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	envPath := s.Config.EnvFilePath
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

	// Atomic copy-on-write pointer swap
	s.Config = nextConfig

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
	resp := buildConfigResponse(s.Config, globals)
	writeJSON(w, http.StatusOK, resp)
}
