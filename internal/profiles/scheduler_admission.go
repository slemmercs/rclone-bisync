package profiles

import (
	"context"
	"fmt"
	"time"
)

// TriggerSync requests an immediate sync run for a profile with force flag.
func (s *Scheduler) TriggerSync(ctx context.Context, profileID string, force bool) error {
	return s.TriggerSyncWithOptions(ctx, profileID, SyncOptions{Force: force})
}

// TriggerSyncWithOptions requests an immediate sync run for a profile with custom options.
func (s *Scheduler) TriggerSyncWithOptions(ctx context.Context, profileID string, opts SyncOptions) error {
	errCh := make(chan error, 1)
	item, err := s.enqueueJob(profileID, opts, errCh)
	if err != nil {
		return err
	}

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		s.mu.Lock()
		s.removeFromQueueLocked(item)
		if item.cancel != nil {
			item.cancel()
		}
		s.mu.Unlock()
		return ctx.Err()
	}
}

// EnqueueSyncWithOptions admits a sync run for a profile into the queue without blocking for completion.
// The admitted job lifecycle is bound to the scheduler daemon context rather than the caller's request context.
func (s *Scheduler) EnqueueSyncWithOptions(profileID string, opts SyncOptions) error {
	_, err := s.enqueueJob(profileID, opts, nil)
	return err
}

func (s *Scheduler) enqueueJob(profileID string, opts SyncOptions, errCh chan error) (*QueueItem, error) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrSchedulerStopped
	}

	_, exists := s.workers[profileID]
	if !exists {
		s.mu.Unlock()
		return nil, ErrProfileNotActive
	}

	if _, active := s.activeJobs[profileID]; active {
		s.mu.Unlock()
		return nil, ErrSyncInProgress
	}
	for _, item := range s.queue {
		if item.ProfileID == profileID {
			s.mu.Unlock()
			return nil, ErrSyncInProgress
		}
	}

	prof, err := s.store.Get(profileID)
	if err != nil || !prof.Enabled || prof.Archived {
		s.mu.Unlock()
		return nil, ErrProfileNotActive
	}

	fleetFlags := s.getFleetFlagsLocked()
	targetFlags, sig, err := ResolveEngineSignature(prof.Flags.CustomFlags, fleetFlags)
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("failed to resolve engine signature: %w", err)
	}

	item := &QueueItem{
		ProfileID:   profileID,
		Opts:        opts,
		Signature:   sig,
		TargetFlags: targetFlags,
		EnqueuedAt:  time.Now(),
		ErrCh:       errCh,
	}

	s.queue = append(s.queue, item)
	s.signalDispatcherLocked()
	s.mu.Unlock()
	return item, nil
}

// CancelQueued removes a waiting job from the queue and cancels its execution.
func (s *Scheduler) CancelQueued(profileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, running := s.activeJobs[profileID]; running {
		return ErrJobAlreadyRunning
	}

	for i, item := range s.queue {
		if item.ProfileID == profileID {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			if item.ErrCh != nil {
				item.ErrCh <- ErrSyncCancelled
			}
			return nil
		}
	}

	return ErrJobNotQueued
}

// CancelJob cancels an active running job cooperatively via its context, or removes a queued job.
func (s *Scheduler) CancelJob(profileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item, running := s.activeJobs[profileID]; running {
		if item.cancel != nil {
			item.cancel()
		}
		return nil
	}

	for i, item := range s.queue {
		if item.ProfileID == profileID {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			if item.ErrCh != nil {
				item.ErrCh <- ErrSyncCancelled
			}
			return nil
		}
	}

	return ErrJobNotQueued
}

// ClearQueue drains and cancels all pending queued jobs, restoring baseline engine options if idle.
func (s *Scheduler) ClearQueue() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	count := len(s.queue)
	if count == 0 {
		return 0
	}

	for _, item := range s.queue {
		if item.ErrCh != nil {
			item.ErrCh <- ErrSyncCancelled
		}
	}
	s.queue = nil

	if len(s.activeJobs) == 0 && s.activeSignature != DefaultEngineSignature {
		s.restoreBaselineLocked(context.Background())
	}

	return count
}
