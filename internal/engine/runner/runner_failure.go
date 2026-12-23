package runner

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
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
	errType, errMsg := r.resolveFailureDiagnostics(monitorRes)

	profID, profName := r.profileIdentity()

	if r.Logger != nil {
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "error",
			Type:        "sync",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("Sync failed [%s]: %s", errType, errMsg)),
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
			_, _ = r.FSM.Transition(engine.StateReviewRequired, runID, fmt.Sprintf("review required [%s]: %s", errType, errMsg), errType)
		}
		var logLines []string
		if r.Config.BaseDir != "" {
			daemonLog := filepath.Join(r.Config.BaseDir, "rclone-daemon.log")
			if str := readBoundedTailString(daemonLog, 65536); str != "" {
				logLines = append(logLines, strings.Split(str, "\n")...)
			}
		}
		if r.Config.LogFile != "" {
			if str := readBoundedTailString(r.Config.LogFile, 65536); str != "" {
				logLines = append(logLines, strings.Split(str, "\n")...)
			}
		}
		if len(logLines) == 0 && errMsg != "" {
			logLines = []string{errMsg}
		}

		deletions, conflicts, _ := review.DiscoverCandidates(
			logLines,
			r.Config.PendingDeletionsFile,
			r.Config.LocalPath,
		)

		r.buildAndSaveReviewSession(errType, errMsg, deletions, conflicts)
	}

	if !noNotify && r.Notifier != nil && r.Notifier.ShouldNotifyError(errType, notificationState.LastErrorType, notificationState.LastErrorTimestamp) {
		urgency := "normal"
		if errType == "CHECK_ACCESS_FAILED" || errType == "TOO_MANY_DELETES" || errType == "PERMISSION" {
			urgency = "critical"
		}
		_ = r.Notifier.SendDesktop(r.notificationTitle(fmt.Sprintf("Sync Failure - %s", errType)), errMsg, urgency)
		if r.Notifier.HasWebhook() {
			notifierRef := r.Notifier
			loggerRef := r.Logger
			profID, profName := r.profileIdentity()
			eventName := "sync_failed"
			severity := "failure"
			if errType == "TOO_MANY_DELETES" {
				eventName = "too_many_deletes"
				severity = "warning"
			} else if errType == "CONFLICT" {
				eventName = "review_required"
				severity = "warning"
			}
			evt := notifier.WebhookEvent{
				Event:       eventName,
				Severity:    severity,
				Title:       r.notificationTitle(fmt.Sprintf("Sync Failure - %s", errType)),
				Message:     errMsg,
				ProfileID:   profID,
				ProfileName: profName,
				RunID:       runID,
			}
			go func() {
				if err := notifierRef.SendWebhookEvent(context.Background(), evt); err != nil && loggerRef != nil {
					loggerRef.Warn(fmt.Sprintf("[%s] %v", profID, err))
				}
			}()
		}
		notificationState.LastErrorType = errType
		notificationState.LastErrorTimestamp = float64(time.Now().Unix())
		if r.Config != nil {
			_ = state.WriteNotificationState(r.Config.NotificationStateFile, notificationState)
		}
	}

	if r.FSM != nil && r.FSM.Current() == engine.StateRunning {
		_, _ = r.FSM.Transition(engine.StateAborted, runID, fmt.Sprintf("sync failed [%s]: %s", errType, errMsg), errType)
	}

	return false
}

// resolveFailureDiagnostics classifies a failed job and, when the Rclone RC
// response is terse (such as "bisync aborted"), empty, or classifies as UNKNOWN
// or RESYNC_REQUIRED, inspects the tail of rclone-daemon.log (and bisync.log as
// fallback) to recover the specific error category and detail line.
func (r *SyncRunner) resolveFailureDiagnostics(monitorRes client.MonitorJobResult) (string, string) {
	errType := monitorRes.ErrorType
	errMsg := strings.TrimSpace(monitorRes.ErrorMessage)
	if errType == "" && errMsg != "" {
		errType = classifier.ClassifyError(errMsg)
	}
	if errType == "" {
		errType = string(classifier.CategoryUnknown)
	}

	isTerse := errMsg == "" ||
		strings.EqualFold(errMsg, "bisync aborted") ||
		errType == string(classifier.CategoryUnknown) ||
		errType == string(classifier.CategoryResyncRequired)

	if isTerse && r.Config != nil {
		var candidates []string
		if r.Config.BaseDir != "" {
			candidates = append(candidates, filepath.Join(r.Config.BaseDir, "rclone-daemon.log"))
		}
		if r.Config.LogFile != "" {
			candidates = append(candidates, r.Config.LogFile)
		}
		for _, path := range candidates {
			tail := readBoundedTailString(path, 65536)
			if tail == "" {
				continue
			}
			cat, _ := classifier.ClassifyErrorWithReason(tail)
			if cat != classifier.CategoryUnknown && cat != classifier.CategoryResyncRequired {
				errType = string(cat)
				if detail := extractLastErrorLine(tail); detail != "" {
					errMsg = detail
				}
				break
			}
			if errType == string(classifier.CategoryUnknown) && cat == classifier.CategoryResyncRequired {
				errType = string(cat)
				if detail := extractLastErrorLine(tail); detail != "" {
					errMsg = detail
				}
			}
		}
	}

	return errType, errMsg
}

func extractLastErrorLine(logTail string) string {
	lines := strings.Split(logTail, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.Contains(upper, "ERROR") || strings.Contains(upper, "CRITICAL") || strings.Contains(upper, "ABORTED") {
			return line
		}
	}
	return ""
}
