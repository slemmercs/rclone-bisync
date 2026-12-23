package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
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
		if tailStr := readBoundedTailString(daemonLog, 65536); tailStr != "" {
			fileOps = client.ExtractTransferredFiles(tailStr, 50)
		}
	}

	r.logSuccessEntries(runID, jobID, origin, profID, profName, action, duration, startTime, seqID, actor, monitorRes, fileOps)

	if dryRun && resync {
		r.handleResyncPreviewOutcome(runID, profID, fileOps)
	} else if r.Config != nil && r.Config.PendingDeletionsFile != "" {
		// Only clear pending deletions if they belong to this profile or have no profile restriction
		if pending, err := state.ReadPendingDeletions(r.Config.PendingDeletionsFile); err == nil && pending != nil {
			if pending.ProfileID == "" || pending.ProfileID == profID {
				state.ClearPendingDeletions(r.Config.PendingDeletionsFile)
			}
		} else {
			state.ClearPendingDeletions(r.Config.PendingDeletionsFile)
		}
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

	if !dryRun && !noNotify && r.Notifier != nil && r.Notifier.HasWebhook() {
		notifierRef := r.Notifier
		loggerRef := r.Logger
		title := r.notificationTitle("Rclone Bisync Successful")
		msg := fmt.Sprintf("Synced %d files in %.1fs", monitorRes.FilesSynced, duration)
		stats := fmt.Sprintf("files=%d duration=%.1fs", monitorRes.FilesSynced, duration)
		evt := notifier.WebhookEvent{
			Event:       "sync_completed",
			Severity:    "success",
			Title:       title,
			Message:     msg,
			ProfileID:   profID,
			ProfileName: profName,
			RunID:       runID,
			Stats:       stats,
		}
		go func() {
			if err := notifierRef.SendWebhookEvent(context.Background(), evt); err != nil && loggerRef != nil {
				loggerRef.Warn(fmt.Sprintf("[%s] %v", profID, err))
			}
		}()
	}

	if !dryRun && !noNotify && r.Notifier != nil && r.Notifier.WatchdogPingURL != "" {
		notifierRef := r.Notifier
		loggerRef := r.Logger
		go func() {
			if err := notifierRef.SendWatchdogPing(context.Background()); err != nil && loggerRef != nil {
				loggerRef.Warn(fmt.Sprintf("[%s] %v", profID, err))
			}
		}()
	}

	if r.FSM != nil && r.FSM.Current() != engine.StateReviewRequired {
		_, _ = r.FSM.Transition(engine.StateCompleted, runID, fmt.Sprintf("%s succeeded in %.1fs", action, duration), "")
	}

	if !dryRun && r.Integrity != nil && !isNilInterface(r.Integrity) && profID != "" {
		go func() {
			checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			_, _ = r.Integrity.StartIntegrityCheck(checkCtx, models.IntegrityCheckRequest{
				ProfileID: profID,
			}, "SYSTEM")
		}()
	}

	return true
}

// readBoundedTailString reads up to maxBytes from the tail of filePath, ensuring valid UTF-8 boundaries.
func readBoundedTailString(filePath string, maxBytes int64) string {
	f, err := os.Open(filepath.Clean(filePath))
	if err != nil {
		return ""
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return ""
	}

	size := fi.Size()
	readBytes := size
	if readBytes > maxBytes {
		readBytes = maxBytes
		if _, err := f.Seek(size-readBytes, io.SeekStart); err != nil {
			return ""
		}
	}

	buf := make([]byte, readBytes)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return ""
	}
	buf = buf[:n]

	// Slice until the first valid UTF-8 rune start
	for len(buf) > 0 && !utf8.RuneStart(buf[0]) {
		buf = buf[1:]
	}
	return string(buf)
}

// isNilInterface checks if an interface value is either nil or holds a typed nil pointer.
func isNilInterface(i interface{}) bool {
	if i == nil {
		return true
	}
	val := reflect.ValueOf(i)
	switch val.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
		return val.IsNil()
	default:
		return false
	}
}
