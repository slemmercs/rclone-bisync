package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

const resyncPreviewTimeout = 30 * time.Second

var syncErrorCodePattern = regexp.MustCompile(`\[([A-Z0-9_]{3,64})\]`)

func sanitizeResyncPreviewError(err error) string {
	if err == nil {
		return "Resync dry-run preview failed"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Resync dry-run preview timed out; inspect daemon logs for details"
	}
	if match := syncErrorCodePattern.FindStringSubmatch(err.Error()); len(match) == 2 {
		return fmt.Sprintf("Resync dry-run preview failed [%s]; inspect daemon logs for details", match[1])
	}
	return "Resync dry-run preview failed; inspect daemon logs for details"
}

// handleProfileVerify initiates an asynchronous deep integrity verification check for a profile.
func (s *Server) handleProfileVerify(w http.ResponseWriter, r *http.Request) {
	if s.IntegrityService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Integrity service not initialized",
		})
		return
	}

	id := r.PathValue("id")
	var req models.IntegrityCheckRequest
	if err := decodeOptionalJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{Status: "error", Error: "Invalid request payload: " + err.Error()})
		return
	}
	if req.ProfileID == "" {
		req.ProfileID = id
	}

	actor := s.resolveActor(r)
	result, err := s.IntegrityService.StartIntegrityCheck(r.Context(), req, actor)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// handleProfileVerifyStatus retrieves the latest integrity verification check status for a profile.
func (s *Server) handleProfileVerifyStatus(w http.ResponseWriter, r *http.Request) {
	if s.IntegrityService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Integrity service not initialized",
		})
		return
	}

	id := r.PathValue("id")
	result, err := s.IntegrityService.GetIntegrityStatus(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, models.ErrorResponse{
			Status: "not_found",
			Error:  err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// handleProfileFilterSimulate evaluates filter and exclude rules within a specific profile context.
func (s *Server) handleProfileFilterSimulate(w http.ResponseWriter, r *http.Request) {
	if s.FilterSimulatorService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Filter simulator service not initialized",
		})
		return
	}

	id := r.PathValue("id")
	var req models.FilterSimulationRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  fmt.Sprintf("Invalid request body: %v", err),
		})
		return
	}
	if req.ProfileID != "" && req.ProfileID != id {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  "profile_id in request body does not match URL path parameter",
		})
		return
	}
	req.ProfileID = id

	cleanSub, err := sanitizeSubPath(req.SubPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}
	req.SubPath = cleanSub
	req.LocalPath = ""
	req.Remote = ""
	req.RemotePath = ""

	if s.ProfileService == nil || req.ProfileID == "" {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  "Valid profile ID is required",
		})
		return
	}
	p, pErr := s.ProfileService.Get(req.ProfileID)
	if pErr != nil || p == nil {
		writeJSON(w, http.StatusNotFound, models.ErrorResponse{
			Status: "error",
			Error:  "Profile not found",
		})
		return
	}
	req.LocalPath = p.LocalPath
	req.Remote = p.Remote
	req.RemotePath = p.RemotePath

	resp, err := s.FilterSimulatorService.Simulate(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// handleFilterSimulate evaluates filter and exclude rules globally or for a payload-specified target.
func (s *Server) handleFilterSimulate(w http.ResponseWriter, r *http.Request) {
	if s.FilterSimulatorService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Filter simulator service not initialized",
		})
		return
	}

	var req models.FilterSimulationRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  fmt.Sprintf("Invalid request body: %v", err),
		})
		return
	}

	cleanSub, err := sanitizeSubPath(req.SubPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}
	req.SubPath = cleanSub
	req.LocalPath = ""
	req.Remote = ""
	req.RemotePath = ""

	if s.ProfileService == nil || req.ProfileID == "" {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  "Valid profile ID is required",
		})
		return
	}
	p, pErr := s.ProfileService.Get(req.ProfileID)
	if pErr != nil || p == nil {
		writeJSON(w, http.StatusNotFound, models.ErrorResponse{
			Status: "error",
			Error:  "Profile not found",
		})
		return
	}
	req.LocalPath = p.LocalPath
	req.Remote = p.Remote
	req.RemotePath = p.RemotePath

	resp, err := s.FilterSimulatorService.Simulate(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func sanitizeSubPath(sub string) (string, error) {
	if hasPathTraversal(sub) || strings.Contains(sub, "\\") {
		return "", fmt.Errorf("directory traversal forbidden")
	}
	clean := filepath.Clean(strings.Trim(sub, "/\\"))
	if clean == "." || clean == "/" || clean == "\\" {
		return "", nil
	}
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("directory traversal forbidden")
	}
	return clean, nil
}

// handleProfileResyncPreview explicitly enqueues a baseline dry-run preview for an unconfirmed profile.
func (s *Server) handleProfileResyncPreview(w http.ResponseWriter, r *http.Request) {
	if s.ProfileService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{
			Status: "error",
			Error:  "Profile service not initialized",
		})
		return
	}

	id := r.PathValue("id")
	origin := s.resolveActor(r)
	if origin == "USER" {
		origin = "dashboard"
	}
	opts := profiles.SyncOptions{
		Resync: true,
		DryRun: true,
		Origin: origin,
	}

	ctx, cancel := context.WithTimeout(r.Context(), resyncPreviewTimeout)
	defer cancel()

	err := s.ProfileService.TriggerSyncWithOptions(ctx, id, opts)
	if err != nil {
		status := http.StatusInternalServerError
		msg := ""
		if errors.Is(err, profiles.ErrProfileNotFound) || errors.Is(err, profiles.ErrProfileNotActive) {
			status = http.StatusNotFound
			msg = err.Error()
		} else if errors.Is(err, profiles.ErrSyncInProgress) {
			status = http.StatusConflict
			msg = err.Error()
		} else {
			slog.Error("resync dry-run preview failed", "profile_id", id, "origin", origin, "error", err)
			msg = sanitizeResyncPreviewError(err)
		}
		writeJSON(w, status, models.ErrorResponse{
			Status: "error",
			Error:  msg,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "resync_preview_scheduled",
		"profile_id": id,
		"msg":        fmt.Sprintf("Resync preview dry-run enqueued for profile %q", id),
	})
}
