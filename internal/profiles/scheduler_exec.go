package profiles

import (
	"context"
	"time"
)

func (s *Scheduler) runJob(ctx context.Context, item *QueueItem) {
	defer s.wg.Done()

	err := s.executeJob(ctx, item)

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
