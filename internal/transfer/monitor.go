package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// Close cancels all active monitor goroutines, waits for them to exit, and releases held path locks.
func (o *Orchestrator) Close() error {
	if o == nil {
		return nil
	}
	if o.lifeCancel != nil {
		o.lifeCancel()
	}
	o.wg.Wait()
	return o.store.Close()
}

func (o *Orchestrator) stopRCJob(parent context.Context, rcJobID int) error {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	err := o.rc.StopJob(stopCtx, rcJobID)
	if errors.Is(err, ErrRCJobNotFound) {
		return nil
	}
	return err
}

func (o *Orchestrator) monitorJob(ctx context.Context, jobID string, rcJobID int, rcGroup, rcExecuteID string) {
	defer o.wg.Done()
	defer o.releaseResources(jobID)
	ticker := time.NewTicker(o.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			st, err := o.rc.GetJobStatus(ctx, rcJobID)
			if err != nil {
				if errors.Is(err, ErrRCJobNotFound) {
					if job, getErr := o.store.GetJob(context.Background(), jobID); getErr == nil && !job.Status.IsTerminal() {
						o.failJob(context.Background(), job, "daemon_restarted", "rclone job disappeared before completion")
					}
					return
				}
				continue
			}
			if rcExecuteID != "" && st.ExecuteID != "" && rcExecuteID != st.ExecuteID {
				if job, getErr := o.store.GetJob(context.Background(), jobID); getErr == nil && !job.Status.IsTerminal() {
					o.failJob(context.Background(), job, "daemon_restarted", "rclone daemon executeId changed")
				}
				return
			}
			stats, statsErr := o.rc.GetGroupStats(ctx, rcGroup)
			job, getErr := o.store.GetJob(context.Background(), jobID)
			if getErr != nil || job.Status.IsTerminal() {
				return
			}
			now := o.nowFn().UTC()
			if statsErr == nil {
				job.Stats = stats
			}
			job.UpdatedAt = now
			if st.Finished {
				job.CompletedAt = &now
				if st.Success {
					job.Status = models.TransferStatusSucceeded
					_ = o.store.UpdateJob(context.Background(), job)
					o.recordAudit(audit.ActionTransferCompleted, job.Actor, map[string]any{
						"job_id": job.ID, "operation": job.Operation,
						"bytes": job.Stats.Bytes, "transfers": job.Stats.Transfers,
					})
				} else {
					job.Status = models.TransferStatusFailed
					job.ErrorCode = "rc_job_failed"
					job.ErrorMessage = st.Error
					_ = o.store.UpdateJob(context.Background(), job)
					o.recordAudit(audit.ActionTransferFailed, job.Actor, map[string]any{
						"job_id": job.ID, "operation": job.Operation,
						"error_code": job.ErrorCode, "error": job.ErrorMessage,
					})
				}
				return
			}
			_ = o.store.UpdateJob(context.Background(), job)
		}
	}
}

func (o *Orchestrator) releaseResources(jobID string) {
	o.mu.Lock()
	cancel := o.cancels[jobID]
	delete(o.cancels, jobID)
	rel := o.heldRel[jobID]
	delete(o.heldRel, jobID)
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if rel != nil {
		rel()
	}
}

func (o *Orchestrator) failJob(ctx context.Context, job *models.TransferJob, code, msg string) {
	now := o.nowFn().UTC()
	job.Status = models.TransferStatusFailed
	job.ErrorCode = code
	job.ErrorMessage = msg
	job.CompletedAt = &now
	job.UpdatedAt = now
	_ = o.store.UpdateJob(ctx, job)
	o.recordAudit(audit.ActionTransferFailed, job.Actor, map[string]any{
		"job_id": job.ID, "operation": job.Operation, "error_code": code, "error": msg,
	})
}

func (o *Orchestrator) findRunningOverlap(srcFs, dstFs string) (ProfileSnapshot, bool) {
	if o.profiles == nil {
		return ProfileSnapshot{}, false
	}
	snaps := o.profiles.ListProfileSnapshots()
	roots := make([]pathguard.ProfileRoot, 0, len(snaps))
	byID := make(map[string]ProfileSnapshot, len(snaps))
	for _, s := range snaps {
		if s.State != "RUNNING" {
			continue
		}
		roots = append(roots, pathguard.ProfileRoot{ID: s.ID, Name: s.Name, LocalPath: s.LocalPath})
		byID[s.ID] = s
	}
	for _, target := range []string{srcFs, dstFs} {
		if ov, ok := pathguard.FindFirstOverlap(target, roots); ok {
			return byID[ov.ProfileID], true
		}
	}
	return ProfileSnapshot{}, false
}

func (o *Orchestrator) profileByID(id string) (ProfileSnapshot, bool) {
	if o.profiles == nil || id == "" {
		return ProfileSnapshot{}, false
	}
	for _, s := range o.profiles.ListProfileSnapshots() {
		if s.ID == id {
			return s, true
		}
	}
	return ProfileSnapshot{}, false
}

func isFaultState(state string) bool {
	switch state {
	case "REVIEW_REQUIRED", "REQUIRES_RESYNC", "FAULT", "SYNC_FAILED", "PAUSED":
		return true
	default:
		return false
	}
}

func (o *Orchestrator) recordAudit(action audit.Action, actor string, details map[string]any) {
	if o.auditFn != nil {
		o.auditFn(action, actor, details)
	}
}

func newJobID(prefix string) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(b), nil
}
