package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
	o.mu.Lock()
	o.closed = true
	lifeCancel := o.lifeCancel
	o.mu.Unlock()
	if lifeCancel != nil {
		lifeCancel()
	}
	o.wg.Wait()
	if o.store == nil {
		return nil
	}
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

const (
	maxTransientMonitorErrors = 60
	maxMonitorBackoff         = 5 * time.Second
)

func (o *Orchestrator) monitorJob(ctx context.Context, jobID string, rcJobID int, rcGroup, rcExecuteID string) {
	defer o.wg.Done()
	defer o.releaseResources(jobID)
	wait := o.pollInterval
	if wait <= 0 {
		wait = 500 * time.Millisecond
	}
	consecutiveErrs := 0
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			st, err := o.rc.GetJobStatus(ctx, rcJobID)
			if err != nil {
				if errors.Is(err, ErrRCJobNotFound) {
					if job, getErr := o.store.GetJob(context.Background(), jobID); getErr == nil && !job.Status.IsTerminal() {
						o.failJob(context.Background(), job, "daemon_restarted", "rclone job disappeared before completion")
					}
					return
				}
				consecutiveErrs++
				if consecutiveErrs >= maxTransientMonitorErrors {
					if job, getErr := o.store.GetJob(context.Background(), jobID); getErr == nil && !job.Status.IsTerminal() {
						o.failJob(context.Background(), job, "daemon_unreachable", "rclone daemon unreachable while monitoring transfer job")
					}
					return
				}
				wait *= 2
				if wait > maxMonitorBackoff {
					wait = maxMonitorBackoff
				}
				timer.Reset(wait)
				continue
			}
			consecutiveErrs = 0
			wait = o.pollInterval
			if wait <= 0 {
				wait = 500 * time.Millisecond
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
			timer.Reset(wait)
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

func (o *Orchestrator) Reconcile(ctx context.Context) error {
	running, err := o.store.ListJobs(ctx, []models.TransferStatus{models.TransferStatusRunning}, 200)
	if err != nil || len(running) == 0 {
		return err
	}
	list, err := o.rc.ListJobs(ctx)
	if err != nil {
		return err
	}
	known := make(map[int]struct{}, len(list.JobIDs))
	for _, id := range list.JobIDs {
		known[id] = struct{}{}
	}
	for i := range running {
		job := running[i]
		if list.ExecuteID != "" && job.RCExecuteID != "" && list.ExecuteID != job.RCExecuteID {
			o.failJob(ctx, &job, "daemon_restarted", "rclone daemon executeId changed during transfer")
			continue
		}
		if _, ok := known[job.RCJobID]; !ok {
			o.failJob(ctx, &job, "daemon_restarted", "rclone job no longer present after restart")
		}
	}
	return nil
}

func (o *Orchestrator) Cancel(ctx context.Context, jobID string) (*models.TransferJob, error) {
	job, err := o.store.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if job.Status.IsTerminal() {
		return job, nil
	}
	o.mu.Lock()
	cancelFn := o.cancels[jobID]
	delete(o.cancels, jobID)
	rel := o.heldRel[jobID]
	delete(o.heldRel, jobID)
	o.mu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
	if job.RCJobID > 0 {
		if err := o.stopRCJob(ctx, job.RCJobID); err != nil {
			return job, fmt.Errorf("stop rclone job %d: %w", job.RCJobID, err)
		}
	}
	if rel != nil {
		rel()
	}
	now := o.nowFn().UTC()
	job.Status = models.TransferStatusCancelled
	job.CompletedAt = &now
	job.UpdatedAt = now
	if err := o.store.UpdateJob(ctx, job); err != nil {
		if errors.Is(err, ErrJobNotFound) {
			if latest, getErr := o.store.GetJob(ctx, jobID); getErr == nil && latest.Status.IsTerminal() {
				return latest, nil
			}
		}
		return nil, err
	}
	o.recordAudit(audit.ActionTransferCancelled, job.Actor, map[string]any{"job_id": job.ID, "operation": job.Operation})
	return job, nil
}

func (o *Orchestrator) GetJob(ctx context.Context, jobID string) (*models.TransferJob, error) {
	return o.store.GetJob(ctx, jobID)
}

func (o *Orchestrator) ListJobs(ctx context.Context, statuses []models.TransferStatus, limit int) ([]models.TransferJob, error) {
	return o.store.ListJobs(ctx, statuses, limit)
}

func (o *Orchestrator) PruneTerminal(ctx context.Context) (int64, error) {
	return o.store.PruneTerminal(ctx, o.jobRetention, o.nowFn().UTC())
}

func newJobID(prefix string) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(b), nil
}
