package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) handleSyncSuccess(
	runID string,
	jobID int,
	origin string,
	startTime time.Time,
	duration float64,
	monitorRes client.MonitorJobResult,
	resync, force, dryRun, noNotify bool,
	notificationState state.NotificationState,
) bool {
	profID, profName := r.profileIdentity()
	action := actionLabel(dryRun, resync)

	var seqID int64
	actor := "SYSTEM"
	if origin == "dashboard" || origin == "cli" {
		actor = "USER"
	}

	// Emit SYNC_EXECUTED only when actual file operations occurred
	if !dryRun && (monitorRes.FilesSynced > 0 || resync) {
		if rec := r.recordAuditExecuted(runID, jobID, origin, duration, monitorRes.FilesSynced, resync, force, dryRun); rec != nil {
			seqID = rec.SeqID
			if rec.Actor != "" {
				actor = rec.Actor
			}
		}
	}

	fileOps := monitorRes.TransferredFiles
	if len(fileOps) == 0 && r.Config != nil && r.Config.BaseDir != "" && (monitorRes.FilesSynced > 0 || (dryRun && resync)) {
		daemonLog := filepath.Join(r.Config.BaseDir, "rclone-daemon.log")
		// #nosec G304 - reading configured daemon log file
		if tailData, err := os.ReadFile(filepath.Clean(daemonLog)); err == nil && len(tailData) > 0 {
			tailStr := string(tailData)
			if len(tailStr) > 65536 {
				tailStr = tailStr[len(tailStr)-65536:]
			}
			fileOps = client.ExtractTransferredFiles(tailStr, 50)
		}
	}

	r.logSuccessEntries(runID, jobID, origin, profID, profName, action, duration, startTime, seqID, actor, monitorRes, fileOps)

	if dryRun && resync {
		r.handleResyncPreviewOutcome(runID, profID, fileOps)
	} else if r.Config != nil {
		state.ClearPendingDeletions(r.Config.PendingDeletionsFile)
	}
	if r.Config != nil {
		state.ClearRateLimitBackoff(r.Config.RateLimitBackoffFile)
	}

	notificationState.LastSuccessTimestamp = float64(time.Now().Unix())
	notificationState.LastErrorType = ""
	notificationState.LastErrorTimestamp = 0
	if r.Config != nil {
		_ = state.WriteNotificationState(r.Config.NotificationStateFile, notificationState)

		if r.Config.EnableMetrics {
			_ = state.AppendMetricsEntry(r.Config.MetricsFile, state.MetricsEntry{
				Timestamp:       float64(time.Now().Unix()),
				Datetime:        time.Now().Format(time.RFC3339),
				RunID:           runID,
				JobID:           jobID,
				Origin:          origin,
				Success:         true,
				DurationSeconds: duration,
				FilesSynced:     monitorRes.FilesSynced,
			})
		}
	}

	if !noNotify && r.Notifier != nil {
		_ = r.Notifier.SendDesktop(r.notificationTitle("Rclone Bisync Successful"), fmt.Sprintf("Synced %d files in %.1fs", monitorRes.FilesSynced, duration), "normal")
	}

	if r.FSM != nil && r.FSM.Current() != engine.StateReviewRequired {
		_, _ = r.FSM.Transition(engine.StateCompleted, runID, fmt.Sprintf("%s succeeded in %.1fs", action, duration), "")
	}

	if !dryRun && r.Integrity != nil && profID != "" {
		go func() {
			_, _ = r.Integrity.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{
				ProfileID: profID,
			}, "SYSTEM")
		}()
	}

	return true
}
