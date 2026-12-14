package profiles

// IsProfileRunning reports whether a profile is actively executing a synchronization cycle.
func (s *Scheduler) IsProfileRunning(profileID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stopped {
		return false
	}
	_, active := s.activeJobs[profileID]
	return active
}

// IsProfileQueued reports whether a profile is queued awaiting execution.
func (s *Scheduler) IsProfileQueued(profileID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stopped {
		return false
	}
	for _, item := range s.queue {
		if item.ProfileID == profileID {
			return true
		}
	}
	return false
}

// IsAnyRunning reports whether any profile worker is actively synchronizing.
func (s *Scheduler) IsAnyRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stopped {
		return false
	}
	return len(s.activeJobs) > 0
}

// GetActiveSignature returns the currently active engine configuration signature.
func (s *Scheduler) GetActiveSignature() EngineSignature {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeSignature
}

// GetQueueLength returns the number of jobs waiting in the fair queue.
func (s *Scheduler) GetQueueLength() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.queue)
}

// GetQueuedProfileIDs returns a list of profile IDs currently in the queue.
func (s *Scheduler) GetQueuedProfileIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, len(s.queue))
	for i, item := range s.queue {
		ids[i] = item.ProfileID
	}
	return ids
}

// PauseDispatcher halts admission of new queued jobs while allowing active jobs to finish.
func (s *Scheduler) PauseDispatcher() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = true
}

// ResumeDispatcher enables admission of queued jobs and triggers immediate dispatch.
func (s *Scheduler) ResumeDispatcher() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = false
	s.signalDispatcherLocked()
}

// IsDispatcherPaused reports whether the dispatcher has halted admissions.
func (s *Scheduler) IsDispatcherPaused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.paused
}
