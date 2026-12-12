package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine"
	"github.com/slemmercs/rclone-bisync/internal/engine/review"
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
	profID := ""
	profName := ""
	if r.Config != nil {
		profID = r.Config.ProfileID
		profName = r.Config.ProfileName
	}
	action := "Sync"
	if dryRun {
		action = "Dry run"
	} else if resync {
		action = "Resync"
	}

	var seqID int64
	actor := "SYSTEM"
	if origin == "dashboard" || origin == "cli" {
		actor = "USER"
	}

	// Emit SYNC_EXECUTED only when actual file operations occurred:
	// FilesSynced > 0 (or successful non-dry-run resync operations that alter trees).
	// Dry-run executions and 0-transfer runs (regardless of dashboard or cli origin)
	// do NOT perform file operations on disk and must not pollute the immutable audit ledger.
	// Routine 0-transfer runs remain purely in bisync.log telemetry.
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

	if r.Logger != nil {
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "info",
			Type:        "sync",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("%s succeeded in %.1fs (%d file(s) transferred)", action, duration, monitorRes.FilesSynced)),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "SUCCESS",
			Action:      "SYNC_EXECUTED",
			DurationSec: duration,
			FilesSynced: monitorRes.FilesSynced,
			StartTime:   startTime.Format(time.RFC3339),
			EndTime:     time.Now().Format(time.RFC3339),
			SeqID:       seqID,
			Actor:       actor,
		})

		maxLogged := 50
		for i, op := range fileOps {
			if i >= maxLogged {
				break
			}
			_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
				Time:        time.Now().Format(time.RFC3339),
				Level:       "info",
				Type:        "sync_file",
				ProfileID:   profID,
				ProfileName: profName,
				Msg:         r.formatLogMsg(op.Msg),
				RunID:       runID,
				JobID:       jobID,
				Origin:      origin,
				Status:      "SUCCESS",
				Object:      op.Path,
				Action:      op.Action,
			})
		}

		if monitorRes.FilesSynced > len(fileOps) && len(fileOps) > 0 {
			_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
				Time:        time.Now().Format(time.RFC3339),
				Level:       "info",
				Type:        "sync_overflow",
				ProfileID:   profID,
				ProfileName: profName,
				Msg:         r.formatLogMsg(fmt.Sprintf("... and %d more transferred files omitted from dock (capped at %d)", monitorRes.FilesSynced-len(fileOps), len(fileOps))),
				RunID:       runID,
				JobID:       jobID,
				Origin:      origin,
				Status:      "SUCCESS",
			})
		} else if len(fileOps) > maxLogged {
			_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
				Time:        time.Now().Format(time.RFC3339),
				Level:       "info",
				Type:        "sync_overflow",
				ProfileID:   profID,
				ProfileName: profName,
				Msg:         r.formatLogMsg(fmt.Sprintf("... and %d more transferred files omitted from dock (capped at %d)", len(fileOps)-maxLogged, maxLogged)),
				RunID:       runID,
				JobID:       jobID,
				Origin:      origin,
				Status:      "SUCCESS",
			})
		}
	}
	if dryRun && resync {
		r.handleResyncPreviewOutcome(runID, profID, fileOps)
	} else {
		state.ClearPendingDeletions(r.Config.PendingDeletionsFile)
	}
	state.ClearRateLimitBackoff(r.Config.RateLimitBackoffFile)

	notificationState.LastSuccessTimestamp = float64(time.Now().Unix())
	notificationState.LastErrorType = ""
	notificationState.LastErrorTimestamp = 0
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

	if !noNotify {
		_ = r.Notifier.SendDesktop(r.notificationTitle("Rclone Bisync Successful"), fmt.Sprintf("Synced %d files in %.1fs", monitorRes.FilesSynced, duration), "normal")
	}

	if r.FSM != nil {
		_, _ = r.FSM.Transition(engine.StateCompleted, runID, fmt.Sprintf("%s succeeded in %.1fs", action, duration), "")
	}

	return true
}

func (r *SyncRunner) handleSyncFailure(
	runID string,
	jobID int,
	origin string,
	startTime time.Time,
	duration float64,
	monitorRes client.MonitorJobResult,
	resync, force, dryRun, noNotify bool,
	notificationState state.NotificationState,
) bool {
	errType := monitorRes.ErrorType
	if errType == "" && monitorRes.ErrorMessage != "" {
		errType = classifier.ClassifyError(monitorRes.ErrorMessage)
	}

	profID := ""
	profName := ""
	if r.Config != nil {
		profID = r.Config.ProfileID
		profName = r.Config.ProfileName
	}

	if r.Logger != nil {
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "error",
			Type:        "sync",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("Sync failed [%s]: %s", errType, monitorRes.ErrorMessage)),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "FAULT",
			Action:      "SYNC_FAILED",
			ErrorType:   errType,
			DurationSec: duration,
			FilesSynced: monitorRes.FilesSynced,
			StartTime:   startTime.Format(time.RFC3339),
			EndTime:     time.Now().Format(time.RFC3339),
		})
	}

	if r.Config.EnableMetrics {
		_ = state.AppendMetricsEntry(r.Config.MetricsFile, state.MetricsEntry{
			Timestamp:       float64(time.Now().Unix()),
			Datetime:        time.Now().Format(time.RFC3339),
			RunID:           runID,
			JobID:           jobID,
			Origin:          origin,
			Success:         false,
			DurationSeconds: duration,
			ErrorType:       errType,
			FilesSynced:     monitorRes.FilesSynced,
		})
	}

	if errType == "RATE_LIMIT" {
		_ = state.SetRateLimitBackoff(r.Config.RateLimitBackoffFile, 3600)
	}

	if errType == "TOO_MANY_DELETES" || errType == "CONFLICT" {
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateReviewRequired, runID, fmt.Sprintf("review required [%s]: %s", errType, monitorRes.ErrorMessage), errType)
		}
		var logLines []string
		if r.Config.BaseDir != "" {
			daemonLog := filepath.Join(r.Config.BaseDir, "rclone-daemon.log")
			// #nosec G304 - reading configured daemon log file
			if data, err := os.ReadFile(filepath.Clean(daemonLog)); err == nil {
				logLines = append(logLines, strings.Split(string(data), "\n")...)
			}
		}
		if r.Config.LogFile != "" {
			// #nosec G304 - reading configured log file
			if data, err := os.ReadFile(filepath.Clean(r.Config.LogFile)); err == nil {
				logLines = append(logLines, strings.Split(string(data), "\n")...)
			}
		}
		if len(logLines) == 0 && monitorRes.ErrorMessage != "" {
			logLines = []string{monitorRes.ErrorMessage}
		}

		deletions, conflicts, _ := review.DiscoverCandidates(
			logLines,
			r.Config.PendingDeletionsFile,
			r.Config.LocalPath,
		)

		var fileList []string
		for _, d := range deletions {
			fileList = append(fileList, d.Path)
		}

		_ = state.WriteJSONAtomic(r.Config.PendingDeletionsFile, map[string]interface{}{
			"aborted_at":    float64(time.Now().Unix()),
			"has_deletions": errType == "TOO_MANY_DELETES" && len(fileList) > 0,
			"error":         monitorRes.ErrorMessage,
			"message":       monitorRes.ErrorMessage,
			"error_type":    errType,
			"files":         fileList,
			"total_count":   len(fileList),
			"profile_id":    r.Config.ProfileID,
		})

		if r.Config.ActiveReviewFile != "" && (len(deletions) > 0 || len(conflicts) > 0) {
			sess := review.NewSession(errType, monitorRes.ErrorMessage, deletions, conflicts)
			sess.ProfileID = r.Config.ProfileID
			for i := range sess.Deletions {
				sess.Deletions[i].ProfileID = r.Config.ProfileID
			}
			for i := range sess.Conflicts {
				sess.Conflicts[i].ProfileID = r.Config.ProfileID
			}
			_ = review.Transition(sess, models.ReviewStatusReviewing)
			if existing, err := review.LoadActiveSession(r.Config.ActiveReviewFile); err == nil && existing != nil &&
				(existing.Status == models.ReviewStatusReviewing || existing.Status == models.ReviewStatusFailed || existing.Status == models.ReviewStatusApplying) {
				sess.ID = existing.ID
				sess.CreatedAt = existing.CreatedAt
				sess.Actions = existing.Actions
				existingDel := make(map[string]models.DeletionCandidate, len(existing.Deletions))
				for _, d := range existing.Deletions {
					existingDel[d.Path] = d
				}
				for i := range sess.Deletions {
					if prev, ok := existingDel[sess.Deletions[i].Path]; ok && prev.Resolved {
						sess.Deletions[i].Decision = prev.Decision
						sess.Deletions[i].Resolved = prev.Resolved
					}
				}
				existingConf := make(map[string]models.ConflictCandidate, len(existing.Conflicts))
				for _, c := range existing.Conflicts {
					existingConf[c.Path] = c
				}
				for i := range sess.Conflicts {
					if prev, ok := existingConf[sess.Conflicts[i].Path]; ok && prev.Resolved {
						sess.Conflicts[i].Decision = prev.Decision
						sess.Conflicts[i].Resolved = prev.Resolved
					}
				}
			}
			_ = review.SaveActiveSession(r.Config.ActiveReviewFile, sess)
		}
	}

	if !noNotify && r.Notifier.ShouldNotifyError(errType, notificationState.LastErrorType, notificationState.LastErrorTimestamp) {
		urgency := "normal"
		if errType == "CHECK_ACCESS_FAILED" || errType == "TOO_MANY_DELETES" || errType == "PERMISSION" {
			urgency = "critical"
		}
		_ = r.Notifier.SendDesktop(r.notificationTitle(fmt.Sprintf("Sync Failure - %s", errType)), monitorRes.ErrorMessage, urgency)
		notificationState.LastErrorType = errType
		notificationState.LastErrorTimestamp = float64(time.Now().Unix())
		_ = state.WriteNotificationState(r.Config.NotificationStateFile, notificationState)
	}

	if r.FSM != nil && r.FSM.Current() == engine.StateRunning {
		_, _ = r.FSM.Transition(engine.StateAborted, runID, fmt.Sprintf("sync failed [%s]: %s", errType, monitorRes.ErrorMessage), errType)
	}

	return false
}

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

