package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

const DefaultDeferralTimeout = 24 * time.Hour

var ErrDryRunRequired = errors.New("dry-run confirmation token is required for this operation")

type ProfileSnapshot struct {
	ID        string
	Name      string
	LocalPath string
	State     string
}

type ProfileInspector interface {
	ListProfileSnapshots() []ProfileSnapshot
}

type AuditRecorder func(action audit.Action, actor string, details map[string]any)

type Config struct {
	Store           *Store
	RC              RCClient
	PathLocks       *pathguard.PathLockManager
	Profiles        ProfileInspector
	Audit           AuditRecorder
	DeferralTimeout time.Duration
	TokenTTL        time.Duration
	JobRetention    time.Duration
	PollInterval    time.Duration
	DryRunTimeout   time.Duration
	Now             func() time.Time
}

type Orchestrator struct {
	store           *Store
	rc              RCClient
	locks           *pathguard.PathLockManager
	profiles        ProfileInspector
	auditFn         AuditRecorder
	deferralTimeout time.Duration
	tokenTTL        time.Duration
	jobRetention    time.Duration
	pollInterval    time.Duration
	dryRunTimeout   time.Duration
	nowFn           func() time.Time

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	heldRel map[string]func()
}

func NewOrchestrator(cfg Config) *Orchestrator {
	locks := cfg.PathLocks
	if locks == nil {
		locks = pathguard.NewPathLockManager()
	}
	if cfg.DeferralTimeout <= 0 {
		cfg.DeferralTimeout = DefaultDeferralTimeout
	}
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = DefaultDryRunTokenTTL
	}
	if cfg.JobRetention <= 0 {
		cfg.JobRetention = DefaultJobRetention
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.DryRunTimeout <= 0 {
		cfg.DryRunTimeout = 2 * time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Orchestrator{
		store:           cfg.Store,
		rc:              cfg.RC,
		locks:           locks,
		profiles:        cfg.Profiles,
		auditFn:         cfg.Audit,
		deferralTimeout: cfg.DeferralTimeout,
		tokenTTL:        cfg.TokenTTL,
		jobRetention:    cfg.JobRetention,
		pollInterval:    cfg.PollInterval,
		dryRunTimeout:   cfg.DryRunTimeout,
		nowFn:           cfg.Now,
		cancels:         make(map[string]context.CancelFunc),
		heldRel:         make(map[string]func()),
	}
}

func ValidateRequest(req models.TransferRequest) error {
	if _, err := rcEndpointForOp(req.Operation); err != nil {
		return err
	}
	src := strings.TrimSpace(req.SrcFs)
	dst := strings.TrimSpace(req.DstFs)
	if src == "" || dst == "" {
		return fmt.Errorf("src_fs and dst_fs are required")
	}
	if strings.HasPrefix(src, "-") || strings.HasPrefix(dst, "-") {
		return fmt.Errorf("leading hyphens are forbidden in fs identifiers")
	}
	if req.Operation == models.TransferOpCopyFile || req.Operation == models.TransferOpMoveFile {
		if err := client.ValidateDestructivePath(src, req.SrcRemote); err != nil {
			return fmt.Errorf("invalid src_remote: %w", err)
		}
		if err := client.ValidateDestructivePath(dst, req.DstRemote); err != nil {
			return fmt.Errorf("invalid dst_remote: %w", err)
		}
	}
	return nil
}

func (o *Orchestrator) DryRun(ctx context.Context, req models.TransferRequest) (*models.TransferDryRunPreview, error) {
	if err := ValidateRequest(req); err != nil {
		return nil, err
	}
	id, err := newJobID("dry")
	if err != nil {
		return nil, err
	}
	group := "transfer/" + id
	start, err := o.rc.StartAsync(ctx, req.Operation, req, group, true)
	if err != nil {
		return nil, err
	}
	pollCtx, cancel := context.WithTimeout(ctx, o.dryRunTimeout)
	defer cancel()
	for {
		st, err := o.rc.GetJobStatus(pollCtx, start.JobID)
		if err != nil {
			return nil, err
		}
		if st.Finished {
			if !st.Success {
				if st.Error == "" {
					st.Error = "dry-run failed"
				}
				return nil, fmt.Errorf("dry-run failed: %s", st.Error)
			}
			break
		}
		select {
		case <-pollCtx.Done():
			_ = o.rc.StopJob(context.Background(), start.JobID)
			return nil, pollCtx.Err()
		case <-time.After(o.pollInterval):
		}
	}
	stats, err := o.rc.GetGroupStats(ctx, group)
	if err != nil {
		return nil, err
	}
	counts := countsFromStats(stats)
	rawToken, err := generateOpaqueToken()
	if err != nil {
		return nil, err
	}
	now := o.nowFn().UTC()
	expiresAt := now.Add(o.tokenTTL)
	if err := o.store.SaveDryRunToken(ctx, DryRunTokenRecord{
		TokenHash: hashToken(rawToken), Fingerprint: RequestFingerprint(req),
		Operation: req.Operation, SrcFs: client.NormalizeFs(req.SrcFs),
		DstFs: client.NormalizeFs(req.DstFs), ExcludeRules: req.ExcludeRules,
		Counts: counts, ExpiresAt: expiresAt, CreatedAt: now,
	}); err != nil {
		return nil, err
	}
	o.recordAudit(audit.ActionTransferDryRun, req.Actor, map[string]any{
		"operation": req.Operation, "src_fs": client.NormalizeFs(req.SrcFs),
		"dst_fs": client.NormalizeFs(req.DstFs), "total_bytes": counts.TotalBytes,
		"total_transfers": counts.TotalTransfers, "deletes": counts.Deletes,
	})
	return &models.TransferDryRunPreview{
		Token: rawToken, ExpiresAt: expiresAt, Operation: req.Operation,
		SrcFs: client.NormalizeFs(req.SrcFs), DstFs: client.NormalizeFs(req.DstFs),
		ExcludeRules: req.ExcludeRules, Counts: counts, Stats: stats,
	}, nil
}

func (o *Orchestrator) Submit(ctx context.Context, req models.TransferRequest) (*models.TransferJob, error) {
	if err := ValidateRequest(req); err != nil {
		return nil, err
	}
	now := o.nowFn().UTC()
	var preview *models.TransferPreviewCounts
	if req.Operation.RequiresDryRun() {
		if strings.TrimSpace(req.ConfirmToken) == "" {
			return nil, ErrDryRunRequired
		}
		consumed, err := o.store.ConsumeDryRunToken(ctx, hashToken(req.ConfirmToken), RequestFingerprint(req), now)
		if err != nil {
			return nil, err
		}
		preview = consumed
	}
	id, err := newJobID("xfer")
	if err != nil {
		return nil, err
	}
	job := &models.TransferJob{
		ID: id, Operation: req.Operation, Status: models.TransferStatusPending,
		SrcFs: client.NormalizeFs(req.SrcFs), DstFs: client.NormalizeFs(req.DstFs),
		SrcRemote: req.SrcRemote, DstRemote: req.DstRemote,
		ExcludeRules: req.ExcludeRules, RCGroup: "transfer/" + id,
		Preview: preview, Actor: req.Actor, CreatedAt: now, UpdatedAt: now,
	}
	if blocker, blocked := o.findRunningOverlap(job.SrcFs, job.DstFs); blocked {
		deadline := now.Add(o.deferralTimeout)
		job.Status = models.TransferStatusWaitingForSync
		job.BlockingProfileID = blocker.ID
		job.DeferralDeadline = &deadline
		if err := o.store.CreateJob(ctx, job); err != nil {
			return nil, err
		}
		o.recordAudit(audit.ActionTransferDeferred, job.Actor, map[string]any{
			"job_id": job.ID, "operation": job.Operation,
			"blocking_profile_id": blocker.ID, "deferral_deadline": deadline.Format(time.RFC3339),
		})
		return job, nil
	}
	if err := o.store.CreateJob(ctx, job); err != nil {
		return nil, err
	}
	if err := o.launchJob(ctx, job, req); err != nil {
		return job, err
	}
	return job, nil
}

func (o *Orchestrator) CheckDeferredJobs(ctx context.Context) error {
	jobs, err := o.store.ListJobs(ctx, []models.TransferStatus{models.TransferStatusWaitingForSync}, 200)
	if err != nil {
		return err
	}
	now := o.nowFn().UTC()
	for i := range jobs {
		job := jobs[i]
		if job.DeferralDeadline != nil && now.After(*job.DeferralDeadline) {
			o.failJob(ctx, &job, "blocked_by_sync", "deferral timeout expired while waiting for overlapping profile sync")
			continue
		}
		if snap, found := o.profileByID(job.BlockingProfileID); found {
			if isFaultState(snap.State) {
				o.failJob(ctx, &job, "blocked_by_sync", fmt.Sprintf("blocking profile %s entered %s", snap.ID, snap.State))
				continue
			}
			if snap.State == "RUNNING" {
				continue
			}
		}
		if blocker, stillBlocked := o.findRunningOverlap(job.SrcFs, job.DstFs); stillBlocked {
			job.BlockingProfileID = blocker.ID
			job.UpdatedAt = now
			_ = o.store.UpdateJob(ctx, &job)
			continue
		}
		req := models.TransferRequest{
			Operation: job.Operation, SrcFs: job.SrcFs, DstFs: job.DstFs,
			SrcRemote: job.SrcRemote, DstRemote: job.DstRemote,
			ExcludeRules: job.ExcludeRules, Actor: job.Actor,
		}
		_ = o.launchJob(ctx, &job, req)
	}
	return nil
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
		_ = o.rc.StopJob(ctx, job.RCJobID)
	}
	if rel != nil {
		rel()
	}
	now := o.nowFn().UTC()
	job.Status = models.TransferStatusCancelled
	job.CompletedAt = &now
	job.UpdatedAt = now
	if err := o.store.UpdateJob(ctx, job); err != nil {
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

func (o *Orchestrator) launchJob(ctx context.Context, job *models.TransferJob, req models.TransferRequest) error {
	rel, err := o.locks.Acquire(ctx, job.SrcFs, job.DstFs)
	if err != nil {
		o.failJob(ctx, job, "lock_failed", err.Error())
		return err
	}
	start, err := o.rc.StartAsync(ctx, job.Operation, req, job.RCGroup, false)
	if err != nil {
		rel()
		o.failJob(ctx, job, "rc_start_failed", err.Error())
		return err
	}
	now := o.nowFn().UTC()
	job.Status = models.TransferStatusRunning
	job.RCJobID = start.JobID
	job.RCExecuteID = start.ExecuteID
	job.BlockingProfileID = ""
	job.DeferralDeadline = nil
	job.StartedAt = &now
	job.UpdatedAt = now
	if err := o.store.UpdateJob(ctx, job); err != nil {
		rel()
		return err
	}
	o.recordAudit(audit.ActionTransferStarted, job.Actor, map[string]any{
		"job_id": job.ID, "operation": job.Operation,
		"rc_job_id": job.RCJobID, "rc_execute_id": job.RCExecuteID, "rc_group": job.RCGroup,
	})
	pollCtx, cancel := context.WithCancel(context.Background())
	o.mu.Lock()
	o.cancels[job.ID] = cancel
	o.heldRel[job.ID] = rel
	o.mu.Unlock()
	go o.monitorJob(pollCtx, job.ID, job.RCJobID, job.RCGroup, job.RCExecuteID)
	return nil
}

func (o *Orchestrator) monitorJob(ctx context.Context, jobID string, rcJobID int, rcGroup, rcExecuteID string) {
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
