package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/lock"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/notifier"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

// AuditRecorder provides audit event recording capability for sync runs.
type AuditRecorder interface {
	RecordEvent(profileID string, action audit.Action, actor string, details map[string]any) (*audit.AuditRecord, error)
}

// IntegrityVerifier abstracts deep parity verification for post-sync runs.
type IntegrityVerifier interface {
	StartIntegrityCheck(ctx context.Context, req models.IntegrityCheckRequest, actor string) (*models.IntegrityCheckResult, error)
}

// SyncRunner coordinates bidirectional synchronization runs.
type SyncRunner struct {
	mu         sync.Mutex
	Config     *config.Config
	LockMgr    *lock.LockManager
	Client     *client.RcloneClient
	Notifier   *notifier.Dispatcher
	Logger     *logger.Logger
	Audit      AuditRecorder
	FSM        *engine.SyncFSM
	Tickets    *security.TicketManager
	Integrity  IntegrityVerifier
	ownsLogger bool
	ownsAudit  bool
}

// Close releases any resources instantiated exclusively by this SyncRunner.
func (r *SyncRunner) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var errs []error
	if r.ownsAudit && r.Audit != nil {
		if closer, ok := r.Audit.(io.Closer); ok {
			if err := closer.Close(); err != nil {
				errs = append(errs, fmt.Errorf("audit close: %w", err))
			}
		}
		r.Audit = nil
	}
	if r.ownsLogger && r.Logger != nil {
		if err := r.Logger.Close(); err != nil {
			errs = append(errs, fmt.Errorf("logger close: %w", err))
		}
		r.Logger = nil
	}
	return errors.Join(errs...)
}

// SetTicketManager attaches a shared confirmation ticket manager to the runner.
func (r *SyncRunner) SetTicketManager(tm *security.TicketManager) {
	r.Tickets = tm
}

// SetIntegrityVerifier attaches a deep parity verifier to the runner.
func (r *SyncRunner) SetIntegrityVerifier(iv IntegrityVerifier) {
	r.Integrity = iv
}

// NewSyncRunner creates a configured SyncRunner instance using standalone defaults.
func NewSyncRunner(cfg *config.Config) *SyncRunner {
	return NewSyncRunnerWithDeps(cfg, nil, nil, nil)
}

// NewSyncRunnerWithDeps creates a configured SyncRunner instance, accepting pre-existing
// dependencies (client, logger, auditor) to prevent descriptor and connection leaks.
func NewSyncRunnerWithDeps(
	cfg *config.Config,
	rcClient *client.RcloneClient,
	runLogger *logger.Logger,
	auditRec AuditRecorder,
) *SyncRunner {
	if cfg == nil {
		cfg = &config.Config{}
	}
	if rcClient == nil {
		user, pass := "", ""
		if cfg.RCAuthEnabled {
			user, pass = cfg.RCUser, cfg.RCPass
		}
		rcClient = client.NewRcloneClient(cfg.RCAPIURL, user, pass)
	}
	lockMgr := lock.NewLockManager(cfg.LockFile, cfg.LockStaleTimeoutSeconds, cfg.CheckStaleLocks)
	dispatcher := notifier.NewDispatcher(
		cfg.NotificationAppName,
		cfg.WebhookURL,
		cfg.WebhookTimeoutSec,
		cfg.Features["smart_notifications"],
		cfg.ErrorNotificationRepeatHours,
		"",
	)
	dispatcher.SetWebhookConfig(notifier.WebhookConfig{
		Mode:          cfg.WebhookMode,
		URL:           cfg.WebhookURL,
		TimeoutSec:    cfg.WebhookTimeoutSec,
		AppriseURLs:   cfg.WebhookURLs,
		AppriseTag:    cfg.WebhookTag,
		AppriseFormat: cfg.WebhookFormat,
		Headers:       cfg.WebhookHeaders,
		Template:      cfg.WebhookTemplate,
	})
	dispatcher.EnabledWebhookAlerts = cfg.Features["webhook_alerts"]
	dispatcher.SetWatchdog(cfg.WatchdogPingURL, cfg.WatchdogTimeoutSec)
	ownsLogger := false
	if runLogger == nil {
		runLogger, _ = logger.New(cfg.LogFile, true)
		if runLogger != nil {
			ownsLogger = true
			if cfg.DebugMode {
				runLogger.SetDebug(true)
			}
		}
	}

	ownsAudit := false
	if auditRec == nil && cfg.AuditDBPath != "" {
		if db, err := audit.OpenDB(cfg.AuditDBPath); err == nil && db != nil {
			auditRec = services.NewAuditService(db, runLogger)
			ownsAudit = true
		}
	}

	profID := "default"
	if cfg.ProfileID != "" {
		profID = cfg.ProfileID
	}
	fsm := engine.NewSyncFSM(profID, engine.StateIdle)

	return &SyncRunner{
		Config:     cfg,
		LockMgr:    lockMgr,
		Client:     rcClient,
		Notifier:   dispatcher,
		Logger:     runLogger,
		Audit:      auditRec,
		FSM:        fsm,
		ownsLogger: ownsLogger,
		ownsAudit:  ownsAudit,
	}
}

// Run executes the full synchronization cycle.
func (r *SyncRunner) Run(
	ctx context.Context,
	resync bool,
	force bool,
	dryRun bool,
	origin string,
	runID string,
	noNotify bool,
) bool {
	ok, _ := r.RunWithError(ctx, resync, force, dryRun, origin, runID, noNotify)
	return ok
}

// RunWithError executes the full synchronization cycle and returns detailed error diagnostics upon failure.
func (r *SyncRunner) RunWithError(
	ctx context.Context,
	resync bool,
	force bool,
	dryRun bool,
	origin string,
	runID string,
	noNotify bool,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.Client == nil {
		return false, fmt.Errorf("runner client is not initialized")
	}

	if runID == "" {
		var randBytes [2]byte
		_, _ = rand.Read(randBytes[:])
		runID = fmt.Sprintf("sync_%s_%x", time.Now().Format("060102_150405"), randBytes)
	}

	startTime := time.Now()
	r.prepareRun(runID)

	if err := r.checkDiskPreflight(ctx, runID, origin, noNotify, startTime); err != nil {
		return false, err
	}

	releaseLock, err := r.acquireLockStage(runID, origin, startTime)
	if err != nil {
		return false, err
	}
	defer releaseLock()

	if err := r.preflightStage(ctx, runID, origin, force, noNotify, startTime); err != nil {
		return false, err
	}

	var notificationState state.NotificationState
	if r.Config != nil {
		notificationState = state.LoadNotificationState(r.Config.NotificationStateFile)
	}

	jobID, err := r.dispatchStage(ctx, runID, origin, resync, force, dryRun, noNotify, startTime, notificationState)
	if err != nil {
		return false, err
	}

	jobPollInit := 1.0
	jobPollMax := 10.0
	jobPollMult := 1.5
	jobTimeout := 3600
	if r.Config != nil {
		if r.Config.JobPollInitialSleepSec > 0 {
			jobPollInit = r.Config.JobPollInitialSleepSec
		}
		if r.Config.JobPollMaxSleepSec > 0 {
			jobPollMax = r.Config.JobPollMaxSleepSec
		}
		if r.Config.JobPollBackoffMultiplier > 0 {
			jobPollMult = r.Config.JobPollBackoffMultiplier
		}
		if r.Config.JobTimeoutSeconds > 0 {
			jobTimeout = r.Config.JobTimeoutSeconds
		}
	}

	monitorRes := r.Client.MonitorJob(
		ctx,
		jobID,
		time.Duration(jobPollInit*float64(time.Second)),
		time.Duration(jobPollMax*float64(time.Second)),
		jobPollMult,
		3,
		time.Duration(jobTimeout)*time.Second,
	)

	// Cancellation / timeout cleanup: ensure running job is stopped before releaseLock defer runs
	if !monitorRes.Success && (ctx.Err() != nil || monitorRes.ErrorType == "JOB_TIMEOUT" || monitorRes.ErrorType == "TIMEOUT" || monitorRes.ErrorType == "MONITOR_ERROR") {
		if r.Client != nil {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = r.Client.StopJob(stopCtx, jobID)

			// Poll GetJobStatus until confirmed finished or context elapsed to ensure subprocess is terminated before lock is freed
		pollLoop:
			for {
				status, err := r.Client.GetJobStatus(stopCtx, jobID)
				if err != nil || (status != nil && status["finished"] == true) {
					break pollLoop
				}
				select {
				case <-stopCtx.Done():
					break pollLoop
				case <-time.After(50 * time.Millisecond):
				}
			}
			cancel()
		}
	}

	duration := time.Since(startTime).Seconds()

	if monitorRes.Success {
		return r.handleSyncSuccess(runID, jobID, origin, startTime, duration, monitorRes, resync, force, dryRun, noNotify, notificationState), nil
	}

	r.handleSyncFailure(runID, jobID, origin, startTime, duration, monitorRes, resync, force, dryRun, noNotify, notificationState)
	errType, errMsg := r.resolveFailureDiagnostics(monitorRes)
	return false, fmt.Errorf("sync execution failed [%s]: %s", errType, errMsg)
}
