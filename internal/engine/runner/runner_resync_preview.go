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
			if tokenID != "" {
				masked := tokenID
				if len(tokenID) > 8 {
					masked = tokenID[:8] + "..."
				}
				r.Logger.Info(r.formatLogMsg(fmt.Sprintf("Zero-Delta verified: Paths are identical. Issued 15m resync token %s", masked)))
			} else {
				r.Logger.Info(r.formatLogMsg("Zero-Delta verified: Paths are identical."))
			}
		}
	} else {
		if r.Logger != nil {
			if tokenID != "" {
				masked := tokenID
				if len(tokenID) > 8 {
					masked = tokenID[:8] + "..."
				}
				r.Logger.Warn(r.formatLogMsg(fmt.Sprintf("Resync baseline diff detected (%d candidate ops). Issued review token %s", len(fileOps), masked)))
			} else {
				r.Logger.Warn(r.formatLogMsg(fmt.Sprintf("Resync baseline diff detected (%d candidate ops).", len(fileOps))))
			}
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
		_ = state.WritePendingDeletions(r.Config.PendingDeletionsFile, state.PendingDeletionsData{
			AbortedAt:         float64(time.Now().Unix()),
			Condition:         "RESYNC_BASELINE",
			ErrorType:         "RESYNC_BASELINE",
			Message:           fmt.Sprintf("Resync baseline preview: %d differences detected", len(fileOps)),
			Files:             fileList,
			TotalCount:        len(fileList),
			ProfileID:         profID,
			ZeroDelta:         &zeroDelta,
			ConfirmationToken: tokenID,
			ExpiresAt:         expiresAt,
		})
	}
}
