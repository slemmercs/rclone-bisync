package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// handleRemoteProviders retrieves categorized Rclone storage backends and schemas.
func (s *Server) handleRemoteProviders(w http.ResponseWriter, r *http.Request) {
	if s.RemoteWizardService == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "remote wizard service unavailable",
		})
		return
	}

	refresh := r.URL.Query().Get("refresh") == "true" || r.URL.Query().Get("refresh") == "1"
	catalog, err := s.RemoteWizardService.GetProvidersCatalog(r.Context(), refresh)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"providers":  catalog.Providers,
		"categories": catalog.Categories,
	})
}

// handleCreateRemote handles remote creation with optional profile provisioning.
func (s *Server) handleCreateRemote(w http.ResponseWriter, r *http.Request) {
	if s.RemoteWizardService == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "remote wizard service unavailable",
		})
		return
	}

	var req models.CreateRemoteBridgeRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid request payload: " + err.Error(),
		})
		return
	}

	actor := s.resolveActor(r)
	res, err := s.RemoteWizardService.CreateRemote(r.Context(), req, actor)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "cannot be empty") ||
			strings.Contains(err.Error(), "already exists") ||
			strings.Contains(err.Error(), "invalid remote name") {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{
			"error": err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusCreated, res)
}

// handleDeleteRemote removes a configured remote with profile dependency conflict guards.
func (s *Server) handleDeleteRemote(w http.ResponseWriter, r *http.Request) {
	if s.RemoteWizardService == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "remote wizard service unavailable",
		})
		return
	}

	remoteName := r.PathValue("name")
	cleanName := strings.TrimRight(strings.TrimSpace(remoteName), ":")
	if cleanName == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "remote name is required",
		})
		return
	}

	force := r.URL.Query().Get("force") == "true" || r.URL.Query().Get("force") == "1"
	actor := s.resolveActor(r)

	// Pre-flight profile dependency check if !force
	if !force && s.ProfileService != nil {
		profs := s.ProfileService.List(false)
		for _, p := range profs {
			if strings.TrimRight(p.Remote, ":") == cleanName {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error": fmt.Sprintf("cannot delete remote %q: referenced by active profile %q", cleanName, p.ID),
				})
				return
			}
		}
	}

	token := r.URL.Query().Get("confirmation_token")
	if token == "" {
		token = r.Header.Get("X-Confirmation-Token")
	}

	expectedParams := map[string]string{
		"force": strconv.FormatBool(force),
	}

	if token == "" {
		ticket := s.getTicketManager().CreateTicket("remote:delete", cleanName, expectedParams)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":                "confirmation_required",
			"confirmation_required": true,
			"message":               fmt.Sprintf("Deleting remote %q requires explicit confirmation.", cleanName),
			"remote":                cleanName,
			"ticket_id":             ticket.ID,
			"token":                 ticket.ID,
			"expires_at":            ticket.ExpiresAt.Format(time.RFC3339),
			"ttl_seconds":           int(time.Until(ticket.ExpiresAt).Seconds()),
		})
		return
	}

	if _, err := s.getTicketManager().ConsumeTicket(token, "remote:delete", cleanName, expectedParams); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "invalid or expired confirmation token: " + err.Error(),
		})
		return
	}

	if err := s.RemoteWizardService.DeleteRemote(r.Context(), cleanName, force, actor); err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "referenced by active profile") {
			status = http.StatusConflict
		} else if strings.Contains(err.Error(), "cannot be empty") {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{
			"error": err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Remote deleted successfully",
	})
}
