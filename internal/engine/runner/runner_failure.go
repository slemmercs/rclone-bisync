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

	profID, profName := r.profileIdentity()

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

	if r.Config != nil && r.Config.EnableMetrics {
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

	if errType == "RATE_LIMIT" && r.Config != nil {
		backoffSec := 3600
		if r.Config.RateLimitBackoffHours > 0 {
			backoffSec = int(r.Config.RateLimitBackoffHours * 3600)
		}
		_ = state.SetRateLimitBackoff(r.Config.RateLimitBackoffFile, backoffSec)
	}

	if (errType == "TOO_MANY_DELETES" || errType == "CONFLICT") && r.Config != nil {
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateReviewRequired, runID, fmt.Sprintf("review required [%s]: %s", errType, monitorRes.ErrorMessage), errType)
		}
		var logLines []string
		if r.Config.BaseDir != "" {
			daemonLog := filepath.Join(r.Config.BaseDir, "rclone-daemon.log")
			// #nosec G304 - reading configured daemon log file
			if data, err := os.ReadFile(filepath.Clean(daemonLog)); err == nil && len(data) > 0 {
				str := string(data)
				if len(str) > 65536 {
					str = str[len(str)-65536:]
				}
				logLines = append(logLines, strings.Split(str, "\n")...)
			}
		}
		if r.Config.LogFile != "" {
			// #nosec G304 - reading configured log file
			if data, err := os.ReadFile(filepath.Clean(r.Config.LogFile)); err == nil && len(data) > 0 {
				str := string(data)
				if len(str) > 65536 {
					str = str[len(str)-65536:]
				}
				logLines = append(logLines, strings.Split(str, "\n")...)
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

		r.buildAndSaveReviewSession(errType, monitorRes.ErrorMessage, deletions, conflicts)
	}

	if !noNotify && r.Notifier != nil && r.Notifier.ShouldNotifyError(errType, notificationState.LastErrorType, notificationState.LastErrorTimestamp) {
		urgency := "normal"
		if errType == "CHECK_ACCESS_FAILED" || errType == "TOO_MANY_DELETES" || errType == "PERMISSION" {
			urgency = "critical"
		}
		_ = r.Notifier.SendDesktop(r.notificationTitle(fmt.Sprintf("Sync Failure - %s", errType)), monitorRes.ErrorMessage, urgency)
		notificationState.LastErrorType = errType
		notificationState.LastErrorTimestamp = float64(time.Now().Unix())
		if r.Config != nil {
			_ = state.WriteNotificationState(r.Config.NotificationStateFile, notificationState)
		}
	}

	if r.FSM != nil && r.FSM.Current() == engine.StateRunning {
		_, _ = r.FSM.Transition(engine.StateAborted, runID, fmt.Sprintf("sync failed [%s]: %s", errType, monitorRes.ErrorMessage), errType)
	}

	return false
}
