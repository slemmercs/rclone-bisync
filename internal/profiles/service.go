package profiles

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

// RemoteChecker abstracts remote validation against Rclone RC.
type RemoteChecker interface {
	ListRemotes(ctx context.Context) ([]string, error)
}

// Service manages operational lifecycle, remote validation, and scheduling for profiles.
type Service struct {
	store     *Store
	remotes   RemoteChecker
	scheduler *Scheduler
	tickets   *security.TicketManager
}

// NewService creates a profile management service.
func NewService(store *Store, remotes RemoteChecker, scheduler *Scheduler) *Service {
	return &Service{
		store:     store,
		remotes:   remotes,
		scheduler: scheduler,
	}
}

// SetTicketManager attaches a shared confirmation ticket manager to the profile service.
func (s *Service) SetTicketManager(tm *security.TicketManager) {
	s.tickets = tm
}

// List returns all managed profiles.
func (s *Service) List(includeArchived bool) []*Profile {
	return s.store.List(includeArchived)
}

// Get returns a single profile by ID.
func (s *Service) Get(id string) (*Profile, error) {
	return s.store.Get(id)
}

// GetHistory returns version snapshot history for a profile.
func (s *Service) GetHistory(id string) ([]ProfileVersion, error) {
	return s.store.GetHistory(id)
}

// Create validates operational parameters and persists a new profile.
func (s *Service) Create(ctx context.Context, p *Profile) (*Profile, error) {
	if p == nil {
		return nil, fmt.Errorf("profile cannot be nil")
	}
	p = p.Clone()

	if err := s.validateRemote(ctx, p.Remote); err != nil {
		return nil, err
	}

	if strings.TrimSpace(p.LocalPath) != "" {
		resolved, err := resolveAndEnsureLocalPath(p.LocalPath)
		if err != nil {
			return nil, err
		}
		p.LocalPath = resolved
	}

	if strings.EqualFold(p.Remote, "local") && strings.TrimSpace(p.RemotePath) != "" {
		resolvedRemote, err := resolveAndEnsureLocalPath(p.RemotePath)
		if err != nil {
			return nil, err
		}
		p.RemotePath = resolvedRemote
	}

	if strings.TrimSpace(p.ID) == "" {
		created := false
		for attempt := 0; attempt < 100; attempt++ {
			cand := GenerateProfileID()
			p.ID = cand
			if err := s.store.Create(p, "Profile created"); err == nil {
				created = true
				break
			} else if !errors.Is(err, ErrProfileAlreadyExists) {
				return nil, err
			}
		}
		if !created {
			return nil, errors.New("failed to generate unique profile ID after 100 attempts")
		}
	} else {
		if err := s.store.Create(p, "Profile created"); err != nil {
			return nil, err
		}
	}

	if s.scheduler != nil && p.Enabled && !p.Archived {
		s.scheduler.RestartProfile(p)
	}

	return s.store.Get(p.ID)
}

// Update modifies configuration for an existing profile.
func (s *Service) Update(ctx context.Context, p *Profile, reason string) (*Profile, error) {
	if p == nil {
		return nil, fmt.Errorf("profile cannot be nil")
	}
	p = p.Clone()
	if err := s.validateRemote(ctx, p.Remote); err != nil {
		return nil, err
	}

	if strings.TrimSpace(p.LocalPath) != "" {
		resolved, err := resolveAndEnsureLocalPath(p.LocalPath)
		if err != nil {
			return nil, err
		}
		p.LocalPath = resolved
	}

	if strings.EqualFold(p.Remote, "local") && strings.TrimSpace(p.RemotePath) != "" {
		resolvedRemote, err := resolveAndEnsureLocalPath(p.RemotePath)
		if err != nil {
			return nil, err
		}
		p.RemotePath = resolvedRemote
	}

	if reason == "" {
		reason = "Profile updated"
	}

	if err := s.store.Update(p, reason); err != nil {
		return nil, err
	}

	if s.scheduler != nil {
		s.scheduler.RestartProfile(p)
	}

	return s.store.Get(p.ID)
}

// Clone duplicates an existing profile into a new independent profile workload.
func (s *Service) Clone(ctx context.Context, sourceID, newID, newName string) (*Profile, error) {
	source, err := s.store.Get(sourceID)
	if err != nil {
		return nil, fmt.Errorf("source profile not found: %w", err)
	}

	cloned := source.Clone()
	cloned.ID = strings.TrimSpace(newID)
	cloned.Name = strings.TrimSpace(newName)
	cloned.State = OperationalState{Status: StatusHealthy}

	if strings.TrimSpace(cloned.LocalPath) != "" {
		resolved, err := resolveAndEnsureLocalPath(cloned.LocalPath)
		if err != nil {
			return nil, err
		}
		cloned.LocalPath = resolved
	}

	if strings.EqualFold(cloned.Remote, "local") && strings.TrimSpace(cloned.RemotePath) != "" {
		resolvedRemote, err := resolveAndEnsureLocalPath(cloned.RemotePath)
		if err != nil {
			return nil, err
		}
		cloned.RemotePath = resolvedRemote
	}

	reason := fmt.Sprintf("Cloned from %s", sourceID)
	if cloned.ID == "" {
		created := false
		for attempt := 0; attempt < 100; attempt++ {
			cand := GenerateProfileID()
			cloned.ID = cand
			if err := s.store.Create(cloned, reason); err == nil {
				created = true
				break
			} else if !errors.Is(err, ErrProfileAlreadyExists) {
				return nil, err
			}
		}
		if !created {
			return nil, errors.New("failed to generate unique profile ID after 100 attempts")
		}
	} else {
		if err := s.store.Create(cloned, reason); err != nil {
			return nil, err
		}
	}

	if s.scheduler != nil && cloned.Enabled && !cloned.Archived {
		s.scheduler.RestartProfile(cloned)
	}

	return s.store.Get(cloned.ID)
}

// Delete stops execution and permanently removes a profile.
func (s *Service) Delete(ctx context.Context, id string) error {
	if _, err := s.store.Get(id); err != nil {
		return err
	}

	if s.scheduler != nil {
		s.scheduler.StopProfile(id)
	}

	return s.store.Delete(id)
}

// Rollback restores a profile to an earlier version snapshot.
func (s *Service) Rollback(ctx context.Context, id string, targetVersion int) (*Profile, error) {
	restored, err := s.store.Rollback(id, targetVersion)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(restored.LocalPath) != "" {
		if _, err := resolveAndEnsureLocalPath(restored.LocalPath); err != nil {
			return nil, err
		}
	}
	if strings.EqualFold(restored.Remote, "local") && strings.TrimSpace(restored.RemotePath) != "" {
		if _, err := resolveAndEnsureLocalPath(restored.RemotePath); err != nil {
			return nil, err
		}
	}

	if s.scheduler != nil {
		s.scheduler.RestartProfile(restored)
	}

	return restored, nil
}

// Store returns the underlying profile Store.
func (s *Service) Store() *Store {
	return s.store
}

// UpdateState updates dynamic operational state for a profile.
func (s *Service) UpdateState(id string, state OperationalState) error {
	return s.store.UpdateState(id, state)
}

// TriggerSync prompts immediate execution of a profile sync.
func (s *Service) TriggerSync(ctx context.Context, id string, force bool) error {
	return s.TriggerSyncWithOptions(ctx, id, SyncOptions{Force: force})
}

// TriggerSyncWithOptions prompts immediate execution of a profile sync with custom options.
func (s *Service) TriggerSyncWithOptions(ctx context.Context, id string, opts SyncOptions) error {
	if s.scheduler == nil {
		return fmt.Errorf("scheduler is not active")
	}

	if opts.Resync && !opts.DryRun {
		_, gateErr := s.CheckResyncGate(ctx, id, &opts)
		if gateErr != nil {
			if errors.Is(gateErr, ErrInvalidConfirmationToken) {
				return gateErr
			}
			// Enqueue the downgraded preview dry-run
			if err := s.scheduler.TriggerSyncWithOptions(ctx, id, opts); err != nil {
				return err
			}
			return gateErr
		}
	}

	return s.scheduler.TriggerSyncWithOptions(ctx, id, opts)
}

// EnqueueSync prompts asynchronous execution of a profile sync without waiting for completion.
func (s *Service) EnqueueSync(ctx context.Context, id string, force bool) error {
	return s.EnqueueSyncWithOptions(ctx, id, SyncOptions{Force: force})
}

// EnqueueSyncWithOptions validates gates and enqueues a profile sync for background execution, returning immediately upon admission.
func (s *Service) EnqueueSyncWithOptions(ctx context.Context, id string, opts SyncOptions) error {
	if s.scheduler == nil {
		return fmt.Errorf("scheduler is not active")
	}

	if opts.Resync && !opts.DryRun {
		_, gateErr := s.CheckResyncGate(ctx, id, &opts)
		if gateErr != nil {
			if errors.Is(gateErr, ErrInvalidConfirmationToken) {
				return gateErr
			}
			// Enqueue the downgraded preview dry-run asynchronously
			if err := s.scheduler.EnqueueSyncWithOptions(id, opts); err != nil {
				return err
			}
			return gateErr
		}
	}

	return s.scheduler.EnqueueSyncWithOptions(id, opts)
}

// IsAnySyncing reports whether any profile worker is actively executing a synchronization cycle.
func (s *Service) IsAnySyncing() bool {
	if s == nil || s.scheduler == nil {
		return false
	}
	return s.scheduler.IsAnyRunning()
}

// IsProfileSyncing reports whether the specified profile is actively executing a synchronization cycle.
func (s *Service) IsProfileSyncing(id string) bool {
	if s == nil || s.scheduler == nil {
		return false
	}
	return s.scheduler.IsProfileRunning(id)
}

// GetQueueSnapshot returns the current state of the execution queue and running cohorts.
func (s *Service) GetQueueSnapshot() QueueSnapshotDTO {
	if s == nil || s.scheduler == nil {
		return QueueSnapshotDTO{}
	}
	return s.scheduler.GetQueueSnapshot()
}

// PauseQueue halts admission of queued profiles.
func (s *Service) PauseQueue() {
	if s != nil && s.scheduler != nil {
		s.scheduler.PauseDispatcher()
	}
}

// ResumeQueue resumes admission of queued profiles.
func (s *Service) ResumeQueue() {
	if s != nil && s.scheduler != nil {
		s.scheduler.ResumeDispatcher()
	}
}

// IsQueuePaused reports whether queue admissions are paused.
func (s *Service) IsQueuePaused() bool {
	if s == nil || s.scheduler == nil {
		return false
	}
	return s.scheduler.IsDispatcherPaused()
}

// CancelQueuedJob removes a pending profile from the execution queue.
func (s *Service) CancelQueuedJob(profileID string) error {
	if s == nil || s.scheduler == nil {
		return fmt.Errorf("scheduler is not active")
	}
	return s.scheduler.CancelQueued(profileID)
}

// CancelJob cancels an active running job or removes a pending profile from the execution queue.
func (s *Service) CancelJob(profileID string) error {
	if s == nil || s.scheduler == nil {
		return fmt.Errorf("scheduler is not active")
	}
	return s.scheduler.CancelJob(profileID)
}

// ClearQueue cancels all pending queued jobs and restores baseline engine options if idle.
func (s *Service) ClearQueue() int {
	if s == nil || s.scheduler == nil {
		return 0
	}
	return s.scheduler.ClearQueue()
}

// ListRemotes queries available remotes from Rclone RC.
func (s *Service) ListRemotes(ctx context.Context) ([]string, error) {
	if s.remotes == nil {
		return []string{}, nil
	}
	return s.remotes.ListRemotes(ctx)
}

func (s *Service) validateRemote(ctx context.Context, remote string) error {
	return ValidateRemote(ctx, s.remotes, remote)
}
