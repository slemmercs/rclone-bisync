package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
)

func validateProfilePathsAndFlags(p *profiles.Profile) error {
	if p == nil {
		return fmt.Errorf("profile cannot be nil")
	}
	if hasPathTraversal(p.LocalPath) || strings.HasPrefix(strings.TrimSpace(p.LocalPath), "-") {
		return fmt.Errorf("path traversal or leading hyphen forbidden in local path")
	}
	if hasPathTraversal(p.RemotePath) || strings.HasPrefix(strings.TrimSpace(p.RemotePath), "-") {
		return fmt.Errorf("path traversal or leading hyphen forbidden in remote path")
	}
	cleanRemote := strings.TrimRight(strings.TrimSpace(p.Remote), ":")
	if cleanRemote != "" && !strings.EqualFold(cleanRemote, "local") {
		if err := remoteauth.ValidateRemoteName(cleanRemote); err != nil {
			return fmt.Errorf("invalid remote name %q: %w", p.Remote, err)
		}
	}
	if p.Flags.CustomFlags != "" {
		if _, err := profiles.ValidateCustomFlags(p.Flags.CustomFlags); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) handleProfileSync(w http.ResponseWriter, r *http.Request) {
	if s.ProfileService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{Status: "error", Error: "Profile service not initialized"})
		return
	}
	id := r.PathValue("id")
	var req struct {
		Force             bool   `json:"force"`
		Resync            bool   `json:"resync"`
		DryRun            bool   `json:"dry_run"`
		TicketID          string `json:"ticket_id,omitempty"`
		ConfirmationToken string `json:"confirmation_token,omitempty"`
	}
	if err := decodeOptionalJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ErrorResponse{Status: "error", Error: "Invalid request payload: " + err.Error()})
		return
	}

	if s.ReviewService != nil && s.ReviewService.HasBlockingReview(id) {
		writeJSON(w, http.StatusOK, models.ActionResponse{
			Status: "error",
			Msg:    fmt.Sprintf("Sync blocked for profile %q: unresolved interactive review session requires action. Review pending deletions or dismiss the session.", id),
			Error:  "unresolved interactive review session",
		})
		return
	}

	prof, err := s.ProfileService.Get(id)
	if err != nil {
		status := http.StatusNotFound
		writeJSON(w, status, models.ErrorResponse{Status: "error", Error: err.Error()})
		return
	}

	origin := s.resolveActor(r)
	if origin == "USER" {
		origin = "dashboard"
	}

	// Detect if profile has never run a baseline sync and resync wasn't requested
	if (prof.State.LastSync == nil || prof.State.LastSync.IsZero()) && !req.Resync {
		if l := s.getLogger(); l != nil {
			_ = l.RecordSyncRun(models.BisyncLogEntry{
				Time:      time.Now().Format(time.RFC3339),
				Level:     "notice",
				Type:      "sync",
				ProfileID: id,
				Status:    "REQUIRES_RESYNC",
				Msg:       fmt.Sprintf("[%s] Profile has never been synchronized. Initial synchronization requires --resync confirmation to establish baseline listings.", id),
				Origin:    origin,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":          "requires_resync",
			"requires_resync": true,
			"msg":             fmt.Sprintf("Profile %q has never been synchronized. Initial synchronization requires --resync to establish baseline listings.", id),
			"profile_id":      id,
		})
		return
	}

	confirmationToken := req.ConfirmationToken
	if confirmationToken == "" {
		confirmationToken = req.TicketID
	}
	opts := profiles.SyncOptions{
		Force:             req.Force,
		Resync:            req.Resync,
		DryRun:            req.DryRun,
		ConfirmationToken: confirmationToken,
		ConfirmResync:     false, // CLI-only override flag; strictly rejected via API
		Origin:            origin,
	}
	err = s.ProfileService.EnqueueSyncWithOptions(r.Context(), id, opts)
	if err != nil {
		var gateErr *profiles.ResyncGateError
		if errors.As(err, &gateErr) {
			writeJSON(w, http.StatusOK, gateErr.Response)
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, profiles.ErrProfileNotActive) || errors.Is(err, profiles.ErrProfileNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, profiles.ErrSyncInProgress) {
			status = http.StatusConflict
		}
		writeJSON(w, status, models.ErrorResponse{Status: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "success",
		"msg":    fmt.Sprintf("Sync triggered for profile %s", id),
	})
}

func (s *Server) handleProfileHistory(w http.ResponseWriter, r *http.Request) {
	if s.ProfileService == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.ErrorResponse{Status: "error", Error: "Profile service not initialized"})
		return
	}
	id := r.PathValue("id")
	history, err := s.ProfileService.GetHistory(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, models.ErrorResponse{Status: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "success",
		"history": history,
	})
}
