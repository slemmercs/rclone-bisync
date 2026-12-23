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
	s.emitStateChange(item.ProfileID, string(state.Status))

	var releasePathLock func()
	if s.pathLocks != nil && prof.LocalPath != "" {
		rel, lockErr := s.pathLocks.Acquire(ctx, prof.LocalPath)
		if lockErr != nil {
			now := time.Now().UTC()
			state.ConsecutiveFailures++
			state.LastError = lockErr.Error()
			state.LastSync = &now
			if prof.Safety.FailureThreshold > 0 && state.ConsecutiveFailures >= prof.Safety.FailureThreshold {
				state.Status = StatusPaused
			} else {
				state.Status = StatusSyncFailed
			}
			_ = s.store.UpdateState(item.ProfileID, state)
			s.emitStateChange(item.ProfileID, string(state.Status))
			return lockErr
		}
		releasePathLock = rel
		defer releasePathLock()
	}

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
	s.emitStateChange(item.ProfileID, string(state.Status))
	return execErr
}

func (s *Scheduler) emitStateChange(profileID, status string) {
	s.mu.RLock()
	fn := s.onStateChange
	s.mu.RUnlock()
	if fn != nil {
		fn(profileID, status)
	}
}
