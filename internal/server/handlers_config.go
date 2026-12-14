package server

import (
	"fmt"
	"net/http"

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

	envUpdates := make(map[string]string)

	if req.GlobalDefaults != nil {
		if err := applyGlobalDefaultsUpdates(s.Config, req.GlobalDefaults, envUpdates); err != nil {
			writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
				Status: "error",
				Error:  err.Error(),
			})
			return
		}
	}

	applySubsystemConfigUpdates(s.Config, req, envUpdates)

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

	globals := s.getGlobalDefaults()
	resp := buildConfigResponse(s.Config, globals)
	writeJSON(w, http.StatusOK, resp)
}
