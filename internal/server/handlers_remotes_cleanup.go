package server

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
)

var (
	remoteCleanupMu    sync.Mutex
	remoteCleanupLocks = make(map[string]bool)
)

func acquireRemoteCleanupLock(cleanName string) bool {
	remoteCleanupMu.Lock()
	defer remoteCleanupMu.Unlock()
	if remoteCleanupLocks[cleanName] {
		return false
	}
	remoteCleanupLocks[cleanName] = true
	return true
}

func releaseRemoteCleanupLock(cleanName string) {
	remoteCleanupMu.Lock()
	defer remoteCleanupMu.Unlock()
	delete(remoteCleanupLocks, cleanName)
}

func (s *Server) recordRemoteCleanupAudit(actor, cleanName, result string, beforeBytes, afterBytes int64, errMsg string) {
	if s.AuditService == nil {
		return
	}
	details := map[string]any{
		"remote":               cleanName,
		"result":               result,
		"trashed_bytes_before": beforeBytes,
		"trashed_bytes_after":  afterBytes,
	}
	if errMsg != "" {
		details["error"] = errMsg
	}
	_, _ = s.AuditService.RecordEvent("", audit.ActionRemoteCleanedUp, actor, details)
}

func extractTrashedBytes(about map[string]interface{}) int64 {
	if about == nil {
		return 0
	}
	switch v := about["trashed"].(type) {
	case float64:
		if v > 0 {
			return int64(v)
		}
	case int64:
		if v > 0 {
			return v
		}
	case int:
		if v > 0 {
			return int64(v)
		}
	}
	return 0
}

// handleRemoteCleanup empties the trash/recycle bin for a validated configured remote.
func (s *Server) handleRemoteCleanup(w http.ResponseWriter, r *http.Request) {
	if s.Container == nil || s.Container.Client == nil {
		writeJSON(w, http.StatusServiceUnavailable, models.RemoteCleanupResponse{
			Status: "error",
			OK:     false,
			Error:  "rclone client unavailable",
		})
		return
	}

	rawName := strings.TrimSpace(r.PathValue("name"))
	cleanName := strings.TrimRight(rawName, ":")
	if strings.ContainsAny(cleanName, "/\\:") || remoteauth.ValidateRemoteName(cleanName) != nil {
		writeJSON(w, http.StatusBadRequest, models.RemoteCleanupResponse{
			Status: "error",
			OK:     false,
			Error:  "invalid remote name",
		})
		return
	}

	ctx := r.Context()
	actor := s.resolveActor(r)

	// Confirm remote is actually configured before invoking operations/cleanup.
	remotes, err := s.Container.Client.ListRemotes(ctx)
	if err != nil {
		s.recordRemoteCleanupAudit(actor, cleanName, "error", 0, 0, err.Error())
		writeJSON(w, http.StatusBadGateway, models.RemoteCleanupResponse{
			Status: "error",
			Remote: cleanName,
			OK:     false,
			Error:  fmt.Sprintf("failed to list configured remotes: %v", err),
		})
		return
	}
	found := false
	for _, rm := range remotes {
		if strings.TrimRight(strings.TrimSpace(rm), ":") == cleanName {
			found = true
			break
		}
	}
	if !found {
		s.recordRemoteCleanupAudit(actor, cleanName, "rejected_unknown_remote", 0, 0, "remote not configured")
		writeJSON(w, http.StatusNotFound, models.RemoteCleanupResponse{
			Status: "error",
			Remote: cleanName,
			OK:     false,
			Error:  fmt.Sprintf("remote %q is not configured", cleanName),
		})
		return
	}

	// Guard against concurrent cleanup on the same remote.
	if !acquireRemoteCleanupLock(cleanName) {
		writeJSON(w, http.StatusConflict, models.RemoteCleanupResponse{
			Status: "error",
			Remote: cleanName,
			OK:     false,
			Error:  fmt.Sprintf("cleanup is already in progress for remote %q", cleanName),
		})
		return
	}
	defer releaseRemoteCleanupLock(cleanName)

	// Guard against active sync targeting this remote.
	if s.SyncService != nil && s.SyncService.IsRemoteSyncActive(cleanName) {
		s.recordRemoteCleanupAudit(actor, cleanName, "rejected_sync_active", 0, 0, "active sync running")
		writeJSON(w, http.StatusConflict, models.RemoteCleanupResponse{
			Status: "error",
			Remote: cleanName,
			OK:     false,
			Error:  fmt.Sprintf("cannot empty trash for %q while a sync is running on it", cleanName),
		})
		return
	}

	beforeBytes := extractTrashedBytes(s.Container.Client.GetRemoteAbout(ctx, cleanName))

	if err := s.Container.Client.CleanupRemote(ctx, cleanName); err != nil {
		if s.TelemetryService != nil {
			s.TelemetryService.InvalidateQuota(cleanName)
		}
		s.recordRemoteCleanupAudit(actor, cleanName, "error", beforeBytes, beforeBytes, err.Error())
		writeJSON(w, http.StatusBadGateway, models.RemoteCleanupResponse{
			Status:             "error",
			Remote:             cleanName,
			OK:                 false,
			TrashedBytesBefore: beforeBytes,
			TrashedBytesAfter:  beforeBytes,
			Error:              err.Error(),
		})
		return
	}

	if s.TelemetryService != nil {
		s.TelemetryService.InvalidateQuota(cleanName)
	}
	afterBytes := extractTrashedBytes(s.Container.Client.GetRemoteAbout(ctx, cleanName))
	s.recordRemoteCleanupAudit(actor, cleanName, "success", beforeBytes, afterBytes, "")

	writeJSON(w, http.StatusOK, models.RemoteCleanupResponse{
		Status:             "success",
		Remote:             cleanName,
		OK:                 true,
		TrashedBytesBefore: beforeBytes,
		TrashedBytesAfter:  afterBytes,
		Message:            fmt.Sprintf("Trash emptied for remote %q", cleanName),
	})
}
