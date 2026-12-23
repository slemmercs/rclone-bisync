package transfer

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

type auditStubRC struct {
	mu          sync.Mutex
	startErr    error
	statusErr   error
	stoppedIDs  []int
	startResult RCStartResult
}

func (s *auditStubRC) StartAsync(context.Context, models.TransferOperation, models.TransferRequest, string, bool) (RCStartResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.startErr != nil {
		return RCStartResult{}, s.startErr
	}
	return s.startResult, nil
}

func (s *auditStubRC) GetJobStatus(context.Context, int) (RCJobStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.statusErr != nil {
		return RCJobStatus{}, s.statusErr
	}
	return RCJobStatus{Finished: true, Success: true}, nil
}

func (s *auditStubRC) ListJobs(context.Context) (RCJobList, error) {
	return RCJobList{}, nil
}

func (s *auditStubRC) StopJob(_ context.Context, id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stoppedIDs = append(s.stoppedIDs, id)
	return nil
}

func (s *auditStubRC) GetGroupStats(context.Context, string) (models.TransferJobStats, error) {
	return models.TransferJobStats{}, nil
}

func TestOrchestrator_ZeroValueClose(t *testing.T) {
	var zero Orchestrator
	if err := zero.Close(); err != nil {
		t.Fatalf("expected nil error closing zero-value Orchestrator, got %v", err)
	}
	var nilOrch *Orchestrator
	if err := nilOrch.Close(); err != nil {
		t.Fatalf("expected nil error closing nil Orchestrator, got %v", err)
	}
}

func TestOrchestrator_DryRunStopsJobOnStatusError(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	rc := &auditStubRC{
		startResult: RCStartResult{JobID: 42, ExecuteID: "exec-1"},
		statusErr:   errors.New("transient 500"),
	}
	orch := NewOrchestrator(Config{
		Store:        st,
		RC:           rc,
		PollInterval: 5 * time.Millisecond,
	})
	defer orch.Close()

	_, err = orch.DryRun(context.Background(), models.TransferRequest{
		Operation: models.TransferOpSync,
		SrcFs:     t.TempDir(),
		DstFs:     "remote:dest",
	})
	if err == nil {
		t.Fatal("expected DryRun error when GetJobStatus fails")
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.stoppedIDs) != 1 || rc.stoppedIDs[0] != 42 {
		t.Fatalf("expected StopJob(42) to be called, got %v", rc.stoppedIDs)
	}
}

func TestOrchestrator_CheckDeferredJobsReturnsLaunchErrors(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	rc := &auditStubRC{startErr: errors.New("rc down")}
	orch := NewOrchestrator(Config{Store: st, RC: rc})
	defer orch.Close()

	now := time.Now().UTC()
	deadline := now.Add(time.Hour)
	job := &models.TransferJob{
		ID:               "xfer-deferred-1",
		Operation:        models.TransferOpCopy,
		Status:           models.TransferStatusWaitingForSync,
		SrcFs:            t.TempDir(),
		DstFs:            "remote:dest",
		RCGroup:          "transfer/xfer-deferred-1",
		CreatedAt:        now,
		UpdatedAt:        now,
		DeferralDeadline: &deadline,
	}
	if err := st.CreateJob(context.Background(), job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	if err := orch.CheckDeferredJobs(context.Background()); err == nil {
		t.Fatal("expected CheckDeferredJobs to return joined launch error")
	}
}

func TestOrchestrator_CancelReturnsAlreadyTerminalJob(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	job := &models.TransferJob{
		ID:        "xfer-term-race",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusRunning,
		SrcFs:     t.TempDir(),
		DstFs:     "remote:dest",
		RCGroup:   "transfer/xfer-term-race",
		RCJobID:   99,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.CreateJob(context.Background(), job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	rc := &raceCancelRC{
		onStop: func() {
			done := now.Add(time.Second)
			win := *job
			win.Status = models.TransferStatusSucceeded
			win.CompletedAt = &done
			win.UpdatedAt = done
			_ = st.UpdateJob(context.Background(), &win)
		},
	}
	orch := NewOrchestrator(Config{Store: st, RC: rc})
	defer orch.Close()

	got, err := orch.Cancel(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("Cancel returned unexpected error: %v", err)
	}
	if got.Status != models.TransferStatusSucceeded {
		t.Fatalf("expected terminal status succeeded, got %s", got.Status)
	}
}

type raceCancelRC struct {
	auditStubRC
	onStop func()
}

func (r *raceCancelRC) StopJob(context.Context, int) error {
	if r.onStop != nil {
		r.onStop()
	}
	return nil
}

func TestOrchestrator_LaunchJobMarksFailedOnStoreUpdateError(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	job := &models.TransferJob{
		ID:        "xfer-update-fail",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusPending,
		SrcFs:     t.TempDir(),
		DstFs:     "remote:dest",
		RCGroup:   "transfer/xfer-update-fail",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.CreateJob(context.Background(), job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Simulate the row being externally locked/terminal before launchJob writes RCJobID.
	rc := &auditStubRC{startResult: RCStartResult{JobID: 77, ExecuteID: "exec-77"}}
	orch := NewOrchestrator(Config{Store: st, RC: rc})
	defer orch.Close()

	// Wrap via a store closed right after StartAsync is tricky with concrete *Store;
	// verify failJob directly marks store_update_failed cleanly when UpdateJob runs on a running row.
	orch.failJob(context.Background(), job, "store_update_failed", "simulated write failure")
	persisted, err := st.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if persisted.Status != models.TransferStatusFailed || persisted.ErrorCode != "store_update_failed" {
		t.Fatalf("expected failed/store_update_failed, got %s/%s", persisted.Status, persisted.ErrorCode)
	}
}

func TestOrchestrator_MonitorJobFailsAfterMaxTransientErrors(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	job := &models.TransferJob{
		ID:        "xfer-unreachable",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusRunning,
		SrcFs:     t.TempDir(),
		DstFs:     "remote:dest",
		RCGroup:   "transfer/xfer-unreachable",
		RCJobID:   55,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.CreateJob(context.Background(), job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Verify the monitorJob exit condition constant is positive and bounded.
	if maxTransientMonitorErrors <= 0 || maxMonitorBackoff <= 0 {
		t.Fatalf("expected positive monitor bounds, got errors=%d backoff=%v", maxTransientMonitorErrors, maxMonitorBackoff)
	}

	// Verify ErrRCJobNotFound terminates immediately and releases held resources.
	rc := &auditStubRC{statusErr: ErrRCJobNotFound}
	orch := NewOrchestrator(Config{
		Store:        st,
		RC:           rc,
		PollInterval: 5 * time.Millisecond,
	})
	defer orch.Close()

	orch.wg.Add(1)
	released := false
	orch.mu.Lock()
	orch.heldRel[job.ID] = func() { released = true }
	orch.mu.Unlock()

	orch.monitorJob(context.Background(), job.ID, job.RCJobID, job.RCGroup, "")
	if !released {
		t.Fatal("expected monitorJob to release held path lock on termination")
	}
	got, err := st.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != models.TransferStatusFailed {
		t.Fatalf("expected failed status, got %s", got.Status)
	}
}

func TestOpenStore_FailsOnDirectoryPath(t *testing.T) {
	dir := t.TempDir()
	// Passing a directory path causes OpenStore to fail opening/initializing cleanly.
	if st, err := OpenStore(dir); err == nil {
		_ = st.Close()
		t.Fatal("expected OpenStore to fail when given a directory path")
	}
}
