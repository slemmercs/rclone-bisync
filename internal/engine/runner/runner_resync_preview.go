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
				r.Logger.Info(r.formatLogMsg("Zero-Delta verified: Paths are identical. Issued 15m resync confirmation token."))
			} else {
				r.Logger.Info(r.formatLogMsg("Zero-Delta verified: Paths are identical."))
			}
		}
		if r.FSM != nil && tokenID != "" {
			_, _ = r.FSM.Transition(engine.StateReviewRequired, runID, "resync baseline preview: zero-delta verified, awaiting confirmation", "RESYNC_BASELINE")
		}
	} else {
		if r.Logger != nil {
			if tokenID != "" {
				r.Logger.Warn(r.formatLogMsg(fmt.Sprintf("Resync baseline diff detected (%d candidate ops). Issued review confirmation token.", len(fileOps))))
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
			TicketID:          tokenID,
			ConfirmationToken: tokenID,
			ExpiresAt:         expiresAt,
		})
	}
}
