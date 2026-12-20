package server

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	var req models.ActionRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.ActionResponse{Status: "error", Msg: "Invalid request body: " + err.Error(), Error: "Invalid request body"})
		return
	}

	targetProfileID := req.ProfileID
	if targetProfileID == "" && s.ProfileService != nil {
		if p, err := s.ProfileService.Get("default"); err == nil && p != nil {
			targetProfileID = "default"
		}
	}

	if targetProfileID != "" && s.ProfileService != nil {
		switch req.Action {
		case "start_sync", "resync", "force_resync", "force_sync", "dry_run":
			origin := s.resolveActor(r)
			if origin == "USER" {
				origin = "dashboard"
			}
			if req.Action == "start_sync" {
				prof, err := s.ProfileService.Get(targetProfileID)
				if err == nil && prof != nil && (prof.State.LastSync == nil || prof.State.LastSync.IsZero()) {
					if l := s.getLogger(); l != nil {
						_ = l.RecordSyncRun(models.BisyncLogEntry{
							Time:      time.Now().Format(time.RFC3339),
							Level:     "notice",
							Type:      "sync",
							ProfileID: targetProfileID,
							Status:    "REQUIRES_RESYNC",
							Msg:       fmt.Sprintf("[%s] Profile has never been synchronized. Initial synchronization requires --resync confirmation to establish baseline listings.", targetProfileID),
							Origin:    origin,
						})
					}
					writeJSON(w, http.StatusOK, map[string]any{
						"status":          "requires_resync",
						"requires_resync": true,
						"msg":             fmt.Sprintf("Profile %q has never been synchronized. Initial synchronization requires --resync to establish baseline listings.", targetProfileID),
						"profile_id":      targetProfileID,
					})
					return
				}
			}

			confirmationToken := req.ConfirmationToken
			if confirmationToken == "" {
				confirmationToken = req.TicketID
			}
			opts := profiles.SyncOptions{
				Force:             req.Action == "force_sync",
				Resync:            req.Action == "resync" || req.Action == "force_resync",
				DryRun:            req.Action == "dry_run",
				ConfirmationToken: confirmationToken,
				ConfirmResync:     false, // CLI-only override flag; strictly rejected via API
				Origin:            origin,
			}
			if s.ReviewService != nil && s.ReviewService.HasBlockingReview(targetProfileID) {
				writeJSON(w, http.StatusOK, models.ActionResponse{
					Status: "error",
					Msg:    fmt.Sprintf("Sync blocked for profile %q: unresolved interactive review session requires action. Review pending deletions or dismiss the session.", targetProfileID),
					Error:  "unresolved interactive review session",
				})
				return
			}
			if err := s.ProfileService.TriggerSyncWithOptions(r.Context(), targetProfileID, opts); err != nil {
				var gateErr *profiles.ResyncGateError
				if errors.As(err, &gateErr) {
					writeJSON(w, http.StatusOK, gateErr.Response)
					return
				}
				writeJSON(w, http.StatusOK, models.ActionResponse{Status: "error", Msg: err.Error(), Error: err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, models.ActionResponse{Status: "success", Msg: fmt.Sprintf("Action %s initiated for profile %s", req.Action, targetProfileID)})
			return
		}
	}

	if s.SyncService == nil {
		writeJSON(w, http.StatusOK, models.ActionResponse{Status: "error", Msg: "SyncService not initialized", Error: "SyncService not initialized"})
		return
	}
	if s.ReviewService != nil && s.ReviewService.HasBlockingReview() {
		writeJSON(w, http.StatusOK, models.ActionResponse{
			Status: "error",
			Msg:    "Sync blocked: unresolved interactive review session requires action. Review pending deletions or dismiss the session.",
			Error:  "unresolved interactive review session",
		})
		return
	}
	if req.Action == "resync" || req.Action == "force_resync" {
		confirmationToken := req.ConfirmationToken
		if confirmationToken == "" {
			confirmationToken = req.TicketID
		}
		if confirmationToken == "" {
			ticket := s.getTicketManager().CreateTicket("resync", "global", nil)
			writeJSON(w, http.StatusOK, map[string]any{
				"status":      "confirmation_required",
				"msg":         "Resync baseline operation requires confirmation token.",
				"ticket_id":   ticket.ID,
				"token":       ticket.ID,
				"expires_at":  ticket.ExpiresAt.Format(time.RFC3339),
				"ttl_seconds": int(time.Until(ticket.ExpiresAt).Seconds()),
			})
			return
		}
		if _, err := s.getTicketManager().ConsumeTicket(confirmationToken, "resync", "global"); err != nil {
			writeJSON(w, http.StatusOK, models.ActionResponse{
				Status: "error",
				Msg:    "invalid or expired confirmation token: " + err.Error(),
				Error:  "invalid or expired confirmation token",
			})
			return
		}
	}
	res, err := s.SyncService.HandleAction(r.Context(), req.Action)
	if err != nil {
		writeJSON(w, http.StatusOK, models.ActionResponse{Status: "error", Msg: err.Error(), Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePendingDeletions(w http.ResponseWriter, r *http.Request) {
	if s.DeletionService == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	data := s.DeletionService.GetPendingDeletions()
	writeJSON(w, http.StatusOK, data)
}
