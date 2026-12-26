package runner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/compiler"
	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
	"github.com/slemmercs/rclone-bisync/internal/core/preflight"
	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) prepareRun(runID string) (profID, profName string) {
	profID, profName = r.profileIdentity()
	if r.FSM == nil {
		r.FSM = engine.NewSyncFSM(profID, engine.StateIdle)
	} else if r.FSM.Current() != engine.StateIdle {
		if err := r.FSM.Reset(); err != nil {
			r.FSM = engine.NewSyncFSM(profID, engine.StateIdle)
		}
	}
	_, _ = r.FSM.Transition(engine.StateQueued, runID, "sync dispatched", "")
	return profID, profName
}

func (r *SyncRunner) acquireLockStage(runID, origin string, startTime time.Time) (func(), error) {
	if r.LockMgr == nil {
		return func() {}, nil
	}
	locked, err := r.LockMgr.Acquire()
	if err != nil || !locked {
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateAborted, runID, "lock acquisition failed: another sync process is already running", "LOCK_CONTENTION")
		}
		r.recordAbort(runID, origin, "Sync skipped: another sync process is already running or lock acquisition failed", "LOCK_CONTENTION", "warn", startTime)
		return nil, fmt.Errorf("lock acquisition failed: another sync process is already running")
	}
	return func() { _ = r.LockMgr.Release() }, nil
}

func (r *SyncRunner) emitPreflightWebhook(ctx context.Context, runID, event, title, msg string, noNotify bool) {
	if noNotify || r.Notifier == nil || !r.Notifier.HasWebhook() {
		return
	}
	errType := strings.ToUpper(event)
	if r.Config != nil && r.Config.NotificationStateFile != "" {
		ns := state.LoadNotificationState(r.Config.NotificationStateFile)
		if !r.Notifier.ShouldNotifyError(errType, ns.LastErrorType, ns.LastErrorTimestamp) {
			return
		}
		ns.LastErrorType = errType
		ns.LastErrorTimestamp = float64(time.Now().Unix())
		_ = state.WriteNotificationState(r.Config.NotificationStateFile, ns)
	}
	notifierRef := r.Notifier
	loggerRef := r.Logger
	profID, profName := r.profileIdentity()
	evt := notifier.WebhookEvent{
		Event:       event,
		Severity:    "failure",
		Title:       r.notificationTitle(title),
		Message:     msg,
		ProfileID:   profID,
		ProfileName: profName,
		RunID:       runID,
	}
	timeout := 15 * time.Second
	if notifierRef.WebhookTimeoutSec > 0 {
		timeout = time.Duration(notifierRef.WebhookTimeoutSec)*time.Second + 2*time.Second
	}
	wCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	go func() {
		defer cancel()
		if werr := notifierRef.SendWebhookEvent(wCtx, evt); werr != nil && loggerRef != nil {
			loggerRef.Warn(fmt.Sprintf("[%s] %v", profID, werr))
		}
	}()
}

// checkDiskPreflight verifies local disk space before acquiring the profile lock.
func (r *SyncRunner) checkDiskPreflight(ctx context.Context, runID, origin string, noNotify bool, startTime time.Time) error {
	if r.Config == nil || r.Config.MinFreeSpaceGB <= 0 {
		return nil
	}
	res := preflight.CheckFreeDiskSpace(r.Config.LocalPath, r.Config.MinFreeSpaceGB, nil)
	if res.OK {
		return nil
	}
	if r.FSM != nil {
		_, _ = r.FSM.Transition(engine.StateAborted, runID, res.Message, "LOW_DISK_SPACE")
	}
	r.recordAbort(runID, origin, fmt.Sprintf("Sync aborted: %s", res.Message), "LOW_DISK_SPACE", "error", startTime)
	r.emitPreflightWebhook(ctx, runID, "low_disk_space", "Sync Aborted - Low Disk Space", res.Message, noNotify)
	return res.Err
}

func (r *SyncRunner) preflightStage(ctx context.Context, runID, origin string, force, noNotify bool, startTime time.Time) error {
	if !force && r.Config != nil && state.IsRateLimitActive(r.Config.RateLimitBackoffFile) {
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateAborted, runID, "rate limit backoff is active", "RATE_LIMIT_BACKOFF")
		}
		r.recordAbort(runID, origin, "Sync skipped: rate limit backoff is active (use --force to override)", "RATE_LIMIT_BACKOFF", "warn", startTime)
		return fmt.Errorf("rate limit backoff is active (use --force to override)")
	}
	if r.Config != nil && r.Config.PreflightRemoteProbe && r.Config.RemotePath != "" {
		res := preflight.ProbeRemoteHealth(ctx, r.Config.RemotePath, r.Client, preflight.DefaultRemoteProbeTimeout)
		if !res.OK {
			errCode := "REMOTE_UNREACHABLE"
			if res.Category == classifier.CategoryPermission {
				errCode = "REMOTE_AUTH_FAILED"
			}
			if r.FSM != nil {
				_, _ = r.FSM.Transition(engine.StateAborted, runID, res.Message, errCode)
			}
			r.recordAbort(runID, origin, fmt.Sprintf("Sync aborted: %s", res.Message), errCode, "error", startTime)
			r.emitPreflightWebhook(ctx, runID, strings.ToLower(errCode), "Sync Aborted - Remote Health Check Failed", res.Message, noNotify)
			return res.Err
		}
	}
	return nil
}

func (r *SyncRunner) buildCommonArgs(runID, origin string) []string {
	if r.Config == nil {
		return nil
	}
	commonArgs := r.Config.RcloneCommonArgs
	if r.Config.DebugMode {
		if r.Logger != nil {
			r.Logger.SetDebug(true)
			r.Logger.Debug("Debug logging enabled for sync run", "run_id", runID, "origin", origin)
		}
		hasVerbose := false
		for _, a := range commonArgs {
			if a == "--verbose" || a == "-v" || a == "-vv" {
				hasVerbose = true
				break
			}
		}
		if !hasVerbose {
			commonArgs = append(append([]string{}, commonArgs...), "--verbose")
		}
	}
	return commonArgs
}

func (r *SyncRunner) dispatchStage(
	ctx context.Context,
	runID, origin string,
	resync, force, dryRun, noNotify bool,
	startTime time.Time,
	notificationState state.NotificationState,
) (int, error) {
	commonArgs := r.buildCommonArgs(runID, origin)
	localPath, remotePath := "", ""
	if r.Config != nil {
		localPath = r.Config.LocalPath
		remotePath = r.Config.RemotePath
	}

	params, err := compiler.CompileBisyncPayload(commonArgs, localPath, remotePath, resync, force, dryRun)
	if err != nil {
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateAborted, runID, fmt.Sprintf("configuration/canary check failed: %v", err), "CANARY_GUARD")
		}
		r.recordAbort(runID, origin, fmt.Sprintf("Sync aborted: %v", err), "CANARY_GUARD", "error", startTime)
		if !noNotify && r.Notifier != nil {
			_ = r.Notifier.SendDesktop(r.notificationTitle("Sync Aborted - Canary Safety Guard"), err.Error(), "critical")
			if r.Notifier.HasWebhook() {
				notifierRef := r.Notifier
				loggerRef := r.Logger
				profID, profName := r.profileIdentity()
				evt := notifier.WebhookEvent{
					Event:       "canary_missing",
					Severity:    "failure",
					Title:       r.notificationTitle("Sync Aborted - Canary Safety Guard"),
					Message:     err.Error(),
					ProfileID:   profID,
					ProfileName: profName,
					RunID:       runID,
				}
				wCtx := context.WithoutCancel(ctx)
				go func() {
					if werr := notifierRef.SendWebhookEvent(wCtx, evt); werr != nil && loggerRef != nil {
						loggerRef.Warn(fmt.Sprintf("[%s] %v", profID, werr))
					}
				}()
			}
		}
		return 0, fmt.Errorf("configuration/canary check failed: %w", err)
	}

	jobID, err := r.Client.TriggerBisync(ctx, params, fmt.Sprintf("bisync-%s", runID))
	if err != nil {
		errStr := err.Error()
		errType := classifier.ClassifyError(errStr)
		if r.FSM != nil {
			_, _ = r.FSM.Transition(engine.StateAborted, runID, fmt.Sprintf("sync dispatch failed [%s]: %s", errType, errStr), errType)
		}
		r.recordAbort(runID, origin, fmt.Sprintf("Sync dispatch failed [%s]: %s", errType, errStr), errType, "error", startTime)
		notificationState.LastErrorType = errType
		notificationState.LastErrorTimestamp = float64(time.Now().Unix())
		if r.Config != nil {
			_ = state.WriteNotificationState(r.Config.NotificationStateFile, notificationState)
		}
		if !noNotify && r.Notifier != nil && r.Notifier.ShouldNotifyError(errType, notificationState.LastErrorType, notificationState.LastErrorTimestamp) {
			_ = r.Notifier.SendDesktop(r.notificationTitle(fmt.Sprintf("Sync Dispatch Error - %s", errType)), errStr, "critical")
		}
		return 0, fmt.Errorf("sync dispatch failed [%s]: %s", errType, errStr)
	}

	if r.FSM != nil {
		_, _ = r.FSM.Transition(engine.StateRunning, runID, fmt.Sprintf("sync started (job ID %d)", jobID), "")
	}

	if r.Logger != nil {
		profID, profName := r.profileIdentity()
		act := actionLabel(dryRun, resync)
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "info",
			Type:        "sync",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("%s started (job ID %d)", act, jobID)),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "RUNNING",
			Action:      "SYNC_STARTED",
			StartTime:   startTime.Format(time.RFC3339),
		})
	}

	return jobID, nil
}
