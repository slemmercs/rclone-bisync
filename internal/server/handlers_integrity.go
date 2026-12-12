package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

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
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  fmt.Sprintf("Invalid request body: %v", err),
		})
		return
	}
	if req.ProfileID == "" {
		req.ProfileID = id
	}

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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{
			Status: "error",
			Error:  fmt.Sprintf("Invalid request body: %v", err),
		})
		return
	}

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
	opts := profiles.SyncOptions{
		Resync: true,
		DryRun: true,
		Origin: s.resolveActor(r),
	}

	err := s.ProfileService.TriggerSyncWithOptions(r.Context(), id, opts)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, models.ErrorResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "resync_preview_scheduled",
		"profile_id": id,
		"msg":        fmt.Sprintf("Resync preview dry-run enqueued for profile %q", id),
	})
}
