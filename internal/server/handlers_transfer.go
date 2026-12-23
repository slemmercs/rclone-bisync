package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/transfer"
)

func (s *Server) handleTransferDryRun(w http.ResponseWriter, r *http.Request) {
	if s.TransferOrchestrator == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "transfer engine not initialized"})
		return
	}
	var req models.TransferRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	req.Actor = "dashboard-api"
	preview, err := s.TransferOrchestrator.DryRun(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": logger.RedactString(err.Error())})
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleCreateTransfer(w http.ResponseWriter, r *http.Request) {
	if s.TransferOrchestrator == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "transfer engine not initialized"})
		return
	}
	var req models.TransferRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	req.Actor = "dashboard-api"
	job, err := s.TransferOrchestrator.Submit(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, transfer.ErrDryRunRequired) || errors.Is(err, transfer.ErrTokenInvalidOrExpired) {
			status = http.StatusPreconditionRequired
		}
		writeJSON(w, status, map[string]string{"error": logger.RedactString(err.Error())})
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleListTransfers(w http.ResponseWriter, r *http.Request) {
	if s.TransferOrchestrator == nil {
		writeJSON(w, http.StatusOK, models.TransferListResponse{Jobs: []models.TransferJob{}, Total: 0})
		return
	}
	var statuses []models.TransferStatus
	if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if st := strings.TrimSpace(part); st != "" {
				statuses = append(statuses, models.TransferStatus(st))
			}
		}
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid limit query parameter"})
			return
		}
		if n > 500 {
			n = 500
		}
		limit = n
	}
	jobs, err := s.TransferOrchestrator.ListJobs(r.Context(), statuses, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list transfer jobs"})
		return
	}
	writeJSON(w, http.StatusOK, models.TransferListResponse{Jobs: jobs, Total: len(jobs)})
}

func (s *Server) handleGetTransfer(w http.ResponseWriter, r *http.Request) {
	if s.TransferOrchestrator == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "transfer engine not initialized"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	job, err := s.TransferOrchestrator.GetJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, transfer.ErrJobNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load transfer job"})
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCancelTransfer(w http.ResponseWriter, r *http.Request) {
	if s.TransferOrchestrator == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "transfer engine not initialized"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	job, err := s.TransferOrchestrator.Cancel(r.Context(), id)
	if err != nil {
		if errors.Is(err, transfer.ErrJobNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to cancel transfer job"})
		return
	}
	writeJSON(w, http.StatusOK, job)
}
