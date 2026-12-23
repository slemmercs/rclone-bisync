package transfer

import (
	"context"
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

type Config struct {
	Store             *Store
	RC                RCClient
	PathLocks         *pathguard.PathLockManager
	Profiles          ProfileInspector
	Audit             AuditRecorder
	ProtectedDirs     []string
	AllowedLocalRoots []string
	DeferralTimeout   time.Duration
	TokenTTL          time.Duration
	JobRetention      time.Duration
	PollInterval      time.Duration
	DryRunTimeout     time.Duration
	Now               func() time.Time
}

type Orchestrator struct {
	store             *Store
	rc                RCClient
	locks             *pathguard.PathLockManager
	profiles          ProfileInspector
	auditFn           AuditRecorder
	protectedDirs     []string
	allowedLocalRoots []string
	deferralTimeout   time.Duration
	tokenTTL          time.Duration
	jobRetention      time.Duration
	pollInterval      time.Duration
	dryRunTimeout     time.Duration
	nowFn             func() time.Time

	mu                  sync.Mutex
	closed              bool
	deferredCh          chan struct{}
	deferredLoopRunning bool
	cancels             map[string]context.CancelFunc
	heldRel             map[string]func()
	lifeCtx             context.Context
	lifeCancel          context.CancelFunc
	wg                  sync.WaitGroup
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
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	return &Orchestrator{
		store:             cfg.Store,
		rc:                cfg.RC,
		locks:             locks,
		profiles:          cfg.Profiles,
		auditFn:           cfg.Audit,
		protectedDirs:     append([]string(nil), cfg.ProtectedDirs...),
		allowedLocalRoots: append([]string(nil), cfg.AllowedLocalRoots...),
		deferralTimeout:   cfg.DeferralTimeout,
		tokenTTL:          cfg.TokenTTL,
		jobRetention:      cfg.JobRetention,
		pollInterval:      cfg.PollInterval,
		dryRunTimeout:     cfg.DryRunTimeout,
		nowFn:             cfg.Now,
		deferredCh:        make(chan struct{}, 1),
		cancels:           make(map[string]context.CancelFunc),
		heldRel:           make(map[string]func()),
		lifeCtx:           lifeCtx,
		lifeCancel:        lifeCancel,
	}
}

// validateAndCheckPolicy runs request validation and path policy checks.
func (o *Orchestrator) validateAndCheckPolicy(req models.TransferRequest) error {
	if err := ValidateRequest(req); err != nil {
		return err
	}
	return ValidatePathPolicy(req, o.protectedDirs, o.allowedLocalRoots)
}

func (o *Orchestrator) DryRun(ctx context.Context, req models.TransferRequest) (*models.TransferDryRunPreview, error) {
	if err := o.validateAndCheckPolicy(req); err != nil {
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
	finished := false
	defer func() {
		if !finished {
			_ = o.stopRCJob(ctx, start.JobID)
		}
	}()
	pollCtx, cancel := context.WithTimeout(ctx, o.dryRunTimeout)
	defer cancel()
	ticker := time.NewTicker(o.pollInterval)
	defer ticker.Stop()
	for {
		st, err := o.rc.GetJobStatus(pollCtx, start.JobID)
		if err != nil {
			if pollCtx.Err() != nil {
				return nil, pollCtx.Err()
			}
			return nil, err
		}
		if st.Finished {
			finished = true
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
			return nil, pollCtx.Err()
		case <-ticker.C:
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
	if err := o.validateAndCheckPolicy(req); err != nil {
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
	var errs []error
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
		if err := o.launchJob(ctx, &job, req); err != nil {
			errs = append(errs, fmt.Errorf("launch deferred job %s: %w", job.ID, err))
		}
	}
	return errors.Join(errs...)
}

// SignalDeferredCheck triggers a coalesced, non-blocking check of deferred transfer jobs
// on a lifecycle-managed goroutine that is cancelled and drained by Close.
func (o *Orchestrator) SignalDeferredCheck() {
	if o == nil {
		return
	}
	o.mu.Lock()
	if o.closed || o.lifeCtx == nil || o.store == nil {
		o.mu.Unlock()
		return
	}
	if o.deferredCh == nil {
		o.deferredCh = make(chan struct{}, 1)
	}
	if !o.deferredLoopRunning {
		o.deferredLoopRunning = true
		o.wg.Add(1)
		go o.runDeferredLoop()
	}
	select {
	case o.deferredCh <- struct{}{}:
	default:
	}
	o.mu.Unlock()
}

func (o *Orchestrator) runDeferredLoop() {
	defer o.wg.Done()
	for {
		select {
		case <-o.lifeCtx.Done():
			return
		case <-o.deferredCh:
			if o.lifeCtx.Err() != nil {
				return
			}
			_ = o.CheckDeferredJobs(o.lifeCtx)
		}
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

func (o *Orchestrator) launchJob(ctx context.Context, job *models.TransferJob, req models.TransferRequest) error {
	claimed, err := o.store.ClaimJobForLaunch(ctx, job.ID, job.Status, o.nowFn().UTC())
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	rel, err := o.locks.Acquire(ctx, job.SrcFs, job.DstFs)
	if err != nil {
		o.failJob(context.WithoutCancel(ctx), job, "lock_failed", err.Error())
		return err
	}
	start, err := o.rc.StartAsync(ctx, job.Operation, req, job.RCGroup, false)
	if err != nil {
		rel()
		o.failJob(context.WithoutCancel(ctx), job, "rc_start_failed", err.Error())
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
	if err := o.store.UpdateJob(context.WithoutCancel(ctx), job); err != nil {
		_ = o.stopRCJob(ctx, start.JobID)
		rel()
		o.failJob(context.WithoutCancel(ctx), job, "store_update_failed", err.Error())
		return err
	}
	o.recordAudit(audit.ActionTransferStarted, job.Actor, map[string]any{
		"job_id": job.ID, "operation": job.Operation,
		"rc_job_id": job.RCJobID, "rc_execute_id": job.RCExecuteID, "rc_group": job.RCGroup,
	})
	pollCtx, cancel := context.WithCancel(o.lifeCtx)
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		cancel()
		_ = o.stopRCJob(ctx, start.JobID)
		rel()
		o.failJob(context.WithoutCancel(ctx), job, "orchestrator_closed", "transfer orchestrator is shutting down")
		return errors.New("transfer orchestrator closed")
	}
	o.cancels[job.ID] = cancel
	o.heldRel[job.ID] = rel
	o.wg.Add(1)
	o.mu.Unlock()
	go o.monitorJob(pollCtx, job.ID, job.RCJobID, job.RCGroup, job.RCExecuteID) // #nosec G118 -- monitorJob intentionally outlives the request context and is cancelled via o.cancels[job.ID] or Close()
	return nil
}
