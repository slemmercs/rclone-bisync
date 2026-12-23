package profiles

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
)

var (
	ErrSchedulerStopped  = errors.New("scheduler is stopped")
	ErrProfileNotActive  = errors.New("profile is not active or enabled")
	ErrSyncInProgress    = errors.New("synchronization is already in progress for this profile")
	ErrSyncCancelled     = errors.New("sync cancelled by operator")
	ErrJobAlreadyRunning = errors.New("job is already running; cannot cancel queued entry")
	ErrJobNotQueued      = errors.New("job is not in queue")
)

// SyncOptions specifies parameters for a synchronization run.
type SyncOptions struct {
	Force             bool   `json:"force"`
	Resync            bool   `json:"resync"`
	DryRun            bool   `json:"dry_run"`
	Origin            string `json:"origin,omitempty"`
	ConfirmationToken string `json:"confirmation_token,omitempty"`
	ConfirmResync     bool   `json:"confirm_resync,omitempty"`
}

// SyncExecutor executes a single sync run for a profile.
type SyncExecutor func(ctx context.Context, p *Profile, opts SyncOptions) error

// Scheduler coordinates concurrent, flock-isolated goroutines for synchronization profiles
// via a centralized FIFO fair execution queue and dynamic engine option switching.
type Scheduler struct {
	store           *Store
	executor        SyncExecutor
	mu              sync.RWMutex
	workers         map[string]*profileWorker
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	stopped         bool
	paused          bool
	engineClient    EngineOptionsClient
	fleetFlagsFn    func() string
	maxConcurrency  int
	maxQueueWait    time.Duration
	activeSignature EngineSignature
	baselineOptions *client.MainOptions
	currentOptions  *client.MainOptions
	activeJobs      map[string]*QueueItem
	queue           []*QueueItem
	notifyCh        chan struct{}
	pathLocks       *pathguard.PathLockManager
	onStateChange   func(profileID, status string)
}

// NewScheduler creates a Scheduler instance with optional engine configuration parameters.
func NewScheduler(store *Store, executor SyncExecutor, opts ...SchedulerOption) *Scheduler {
	s := &Scheduler{
		store:           store,
		executor:        executor,
		workers:         make(map[string]*profileWorker),
		activeJobs:      make(map[string]*QueueItem),
		activeSignature: DefaultEngineSignature,
		maxConcurrency:  4,
		maxQueueWait:    60 * time.Second,
		notifyCh:        make(chan struct{}, 1),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Start begins scheduling loops and launches the unified queue dispatcher.
// Start is idempotent: calling Start when already running is a no-op.
func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return ErrSchedulerStopped
	}
	if s.ctx != nil {
		s.mu.Unlock()
		return nil
	}
	engClient := s.engineClient
	s.mu.Unlock()

	var fetchedOpts *client.MainOptions
	// Fetch main options outside lock to prevent blocking scheduler queries/triggers on slow RC calls
	if engClient != nil {
		if opts, err := engClient.GetMainOptions(ctx); err == nil && opts != nil {
			fetchedOpts = opts
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return ErrSchedulerStopped
	}
	if s.ctx != nil {
		return nil
	}

	s.ctx, s.cancel = context.WithCancel(ctx)

	if fetchedOpts != nil {
		s.baselineOptions = fetchedOpts
		s.currentOptions = fetchedOpts
	}

	// Launch unified queue dispatcher
	s.wg.Add(1)
	dispCtx := s.ctx
	// #nosec G118 - dispatcher lifecycle is tied to scheduler cancel context
	go s.runDispatcher(dispCtx)

	if s.store == nil {
		return nil
	}

	for _, p := range s.store.List(false) {
		if p.Enabled && !p.Archived {
			s.startWorkerLocked(p)
		}
	}
	return nil
}

// Stop shuts down the scheduler, aborts pending jobs, and restores baseline engine options.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	if s.cancel != nil {
		s.cancel()
	}

	// Cancel active running jobs
	for _, item := range s.activeJobs {
		if item.cancel != nil {
			item.cancel()
		}
	}

	// Abort pending queued jobs
	for _, item := range s.queue {
		if item.ErrCh != nil {
			item.ErrCh <- ErrSchedulerStopped
		}
	}
	s.queue = nil

	for id, w := range s.workers {
		w.cancel()
		delete(s.workers, id)
	}
	s.mu.Unlock()

	s.wg.Wait()

	s.mu.Lock()
	s.restoreBaselineLocked(context.Background())
	s.mu.Unlock()
}
