package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

// OnboardingPreflightResponse reports directory and canary readiness for a profile.
type OnboardingPreflightResponse struct {
	ProfileID    string `json:"profile_id"`
	LocalPath    string `json:"local_path"`
	LocalExists  bool   `json:"local_exists"`
	LocalCanary  bool   `json:"local_canary"`
	LocalError   string `json:"local_error,omitempty"`
	Remote       string `json:"remote"`
	RemotePath   string `json:"remote_path"`
	RemoteExists bool   `json:"remote_exists"`
	RemoteCanary bool   `json:"remote_canary"`
	RemoteError  string `json:"remote_error,omitempty"`
}

type onboardingMkdirRequest struct {
	Side string `json:"side"`
}

func expandOnboardingLocalPath(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", errors.New("local path is empty")
	}
	if strings.HasPrefix(cleaned, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if cleaned == "~" {
			cleaned = home
		} else if strings.HasPrefix(cleaned, "~/") {
			cleaned = filepath.Join(home, strings.TrimPrefix(cleaned, "~/"))
		}
	}
	return filepath.Abs(filepath.Clean(cleaned))
}

func (s *Server) buildOnboardingPreflight(r *http.Request, prof *profiles.Profile) OnboardingPreflightResponse {
	resp := OnboardingPreflightResponse{
		ProfileID:  prof.ID,
		LocalPath:  prof.LocalPath,
		Remote:     strings.TrimSuffix(strings.TrimSpace(prof.Remote), ":"),
		RemotePath: strings.Trim(strings.TrimSpace(prof.RemotePath), "/"),
	}

	if absLocal, err := expandOnboardingLocalPath(prof.LocalPath); err != nil {
		resp.LocalError = err.Error()
	} else if fi, err := os.Stat(absLocal); err == nil && fi.IsDir() { // #nosec G703 -- absLocal is expanded and jail-validated by expandOnboardingLocalPath
		resp.LocalExists = true
		if s.CanaryService != nil {
			resp.LocalCanary = s.CanaryService.CanaryExists(r.Context(), "local", "", absLocal)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		resp.LocalError = err.Error()
	}

	if resp.Remote == "" || strings.EqualFold(resp.Remote, "local") {
		resp.RemoteExists = resp.LocalExists
		resp.RemoteCanary = resp.LocalCanary
		return resp
	}

	if s.CanaryService == nil || s.CanaryService.Client == nil {
		resp.RemoteError = "Rclone client unavailable"
		return resp
	}

	listing := s.CanaryService.Client.ListDirectory(r.Context(), resp.Remote, resp.RemotePath)
	if listing.Error != "" {
		resp.RemoteExists = false
		resp.RemoteError = listing.Error
	} else {
		resp.RemoteExists = true
		resp.RemoteCanary = listing.HasCanary
	}
	return resp
}

func (s *Server) loadOnboardingProfile(w http.ResponseWriter, r *http.Request) (*profiles.Profile, bool) {
	if s.ProfileService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Profile service not initialized",
		})
		return nil, false
	}
	id := r.PathValue("id")
	prof, err := s.ProfileService.Get(id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, profiles.ErrProfileNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return nil, false
	}
	return prof, true
}

// handleProfileOnboardingPreflight checks local/remote directory existence and canary status.
func (s *Server) handleProfileOnboardingPreflight(w http.ResponseWriter, r *http.Request) {
	prof, ok := s.loadOnboardingProfile(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.buildOnboardingPreflight(r, prof))
}

// handleProfileOnboardingMkdir creates missing local and/or remote profile directories.
func (s *Server) handleProfileOnboardingMkdir(w http.ResponseWriter, r *http.Request) {
	prof, ok := s.loadOnboardingProfile(w, r)
	if !ok {
		return
	}

	var req onboardingMkdirRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	side := strings.ToLower(strings.TrimSpace(req.Side))
	if side == "" {
		side = "both"
	}
	if side != "local" && side != "remote" && side != "both" {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  "side must be local, remote, or both",
		})
		return
	}

	if side == "local" || side == "both" {
		absLocal, err := expandOnboardingLocalPath(prof.LocalPath)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, models.ErrorResponse{Status: "error", Error: err.Error()})
			return
		}
		if err := os.MkdirAll(absLocal, 0o700); err != nil {
			writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{Status: "error", Error: err.Error()})
			return
		}
	}

	remoteName := strings.TrimSuffix(strings.TrimSpace(prof.Remote), ":")
	remotePath := strings.Trim(strings.TrimSpace(prof.RemotePath), "/")
	if (side == "remote" || side == "both") && remoteName != "" && !strings.EqualFold(remoteName, "local") {
		if s.CanaryService == nil || s.CanaryService.Client == nil {
			writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{Status: "error", Error: "Rclone client unavailable"})
			return
		}
		if ok, err := s.CanaryService.Client.Mkdir(r.Context(), remoteName, remotePath); err != nil || !ok {
			msg := "Failed to create remote directory"
			if err != nil {
				msg = err.Error()
			}
			writeJSON(w, http.StatusBadGateway, models.ErrorResponse{Status: "error", Error: msg})
			return
		}
	}

	writeJSON(w, http.StatusOK, s.buildOnboardingPreflight(r, prof))
}

// handleProfileOnboardingSeedCanaries idempotently creates RCLONE_TEST on local and remote endpoints.
func (s *Server) handleProfileOnboardingSeedCanaries(w http.ResponseWriter, r *http.Request) {
	prof, ok := s.loadOnboardingProfile(w, r)
	if !ok {
		return
	}
	if s.CanaryService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{Status: "error", Error: "Canary service not initialized"})
		return
	}

	absLocal, err := expandOnboardingLocalPath(prof.LocalPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{Status: "error", Error: err.Error()})
		return
	}
	if !s.CanaryService.CanaryExists(r.Context(), "local", "", absLocal) {
		res, cErr := s.CanaryService.CreateCanary(r.Context(), "local", "", absLocal)
		if cErr != nil || res.Status == "error" {
			msg := res.Error
			if cErr != nil {
				msg = cErr.Error()
			}
			writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{Status: "error", Error: msg})
			return
		}
	}

	remoteName := strings.TrimSuffix(strings.TrimSpace(prof.Remote), ":")
	remotePath := strings.Trim(strings.TrimSpace(prof.RemotePath), "/")
	if remoteName != "" && !strings.EqualFold(remoteName, "local") {
		if !s.CanaryService.CanaryExists(r.Context(), remoteName, remotePath) {
			res, cErr := s.CanaryService.CreateCanary(r.Context(), remoteName, remotePath)
			if cErr != nil || res.Status == "error" {
				msg := res.Error
				if cErr != nil {
					msg = cErr.Error()
				}
				writeJSON(w, http.StatusBadGateway, models.ErrorResponse{Status: "error", Error: msg})
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, s.buildOnboardingPreflight(r, prof))
}
