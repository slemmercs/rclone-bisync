package runner

import (
	"fmt"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) handleResyncPreviewOutcome(runID, profID string, fileOps []models.SyncFileOp) {
	tokenID := ""
	expiresAt := ""
	zeroDelta := len(fileOps) == 0

	if r.Tickets != nil {
		zdStr := "false"
		if zeroDelta {
			zdStr = "true"
		}
		ticket := r.Tickets.CreateTicketWithTTL("resync", profID, map[string]string{
			"profile_id": profID,
			"zero_delta": zdStr,
		}, 15*time.Minute)
		tokenID = ticket.ID
		expiresAt = ticket.ExpiresAt.Format(time.RFC3339)
	}

	if zeroDelta {
		if r.Logger != nil {
			r.Logger.Info(r.formatLogMsg(fmt.Sprintf("Zero-Delta verified: Paths are identical. Issued 15m resync token %s", tokenID)))
		}
	} else {
		if r.Logger != nil {
			r.Logger.Warn(r.formatLogMsg(fmt.Sprintf("Resync baseline diff detected (%d candidate ops). Issued review token %s", len(fileOps), tokenID)))
		}
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateReviewRequired, runID, fmt.Sprintf("resync baseline preview: %d diffs detected", len(fileOps)), "RESYNC_BASELINE")
		}
	}

	if r.Config != nil && r.Config.PendingDeletionsFile != "" {
		var fileList []string
		for _, op := range fileOps {
			fileList = append(fileList, op.Path)
		}
		_ = state.WriteJSONAtomic(r.Config.PendingDeletionsFile, map[string]interface{}{
			"aborted_at":         float64(time.Now().Unix()),
			"condition":          "RESYNC_BASELINE",
			"error_type":         "RESYNC_BASELINE",
			"message":            fmt.Sprintf("Resync baseline preview: %d differences detected", len(fileOps)),
			"files":              fileList,
			"total_count":        len(fileList),
			"profile_id":         profID,
			"zero_delta":         zeroDelta,
			"confirmation_token": tokenID,
			"expires_at":         expiresAt,
		})
	}
}
