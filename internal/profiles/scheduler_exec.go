package profiles

import (
	"context"
	"time"
)

func (s *Scheduler) runJob(item *QueueItem) {
	defer s.wg.Done()
	if item.cancel != nil {
		defer item.cancel()
	}

	jobCtx := item.ctx
	if jobCtx == nil {
		jobCtx = context.Background()
	}

	err := s.executeJob(jobCtx, item)

	s.mu.Lock()
	delete(s.activeJobs, item.ProfileID)
	if w, ok := s.workers[item.ProfileID]; ok {
		w.isSyncing.Store(false)
	}
	s.signalDispatcherLocked()
	s.mu.Unlock()

	if item.ErrCh != nil {
		item.ErrCh <- err
	}
}

func (s *Scheduler) executeJob(ctx context.Context, item *QueueItem) error {
	prof, err := s.store.Get(item.ProfileID)
	if err != nil || !prof.Enabled || prof.Archived {
		return ErrProfileNotActive
	}

	state := prof.State
	state.Status = StatusRunning
	_ = s.store.UpdateState(item.ProfileID, state)

	startTime := time.Now().UTC()
	var execErr error
	if s.executor != nil {
		execErr = s.executor(ctx, prof, item.Opts)
	}
	duration := time.Since(startTime).Seconds()
	now := time.Now().UTC()

	// Re-fetch profile to avoid overwriting state or settings mutated during the sync run
	if freshProf, getErr := s.store.Get(item.ProfileID); getErr == nil && freshProf != nil {
		prof = freshProf
	}
	state = prof.State

	state.LastSync = &now
	state.LastDurationSec = duration

	interval := ParseSchedule(prof.Schedule)
	if interval > 0 {
		next := now.Add(interval)
		state.NextSync = &next
	}

	if execErr != nil {
		state.ConsecutiveFailures++
		state.LastError = execErr.Error()
		if prof.Safety.FailureThreshold > 0 && state.ConsecutiveFailures >= prof.Safety.FailureThreshold {
			state.Status = StatusPaused
		} else {
			state.Status = StatusSyncFailed
		}
	} else {
		state.ConsecutiveFailures = 0
		state.LastError = ""
		state.Status = StatusHealthy
	}

	_ = s.store.UpdateState(item.ProfileID, state)
	return execErr
}
