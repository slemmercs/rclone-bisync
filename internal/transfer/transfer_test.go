package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

type fakeRC struct {
	mu      sync.Mutex
	startID int
	execID  string
	status  map[int]RCJobStatus
	stats   map[string]models.TransferJobStats
	stopped []int
	lastGrp string
	lastDry bool
}

func newFakeRC(execID string) *fakeRC {
	return &fakeRC{
		execID: execID,
		status: make(map[int]RCJobStatus),
		stats:  make(map[string]models.TransferJobStats),
	}
}

func (f *fakeRC) StartAsync(_ context.Context, _ models.TransferOperation, _ models.TransferRequest, group string, dryRun bool) (RCStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startID++
	id := f.startID
	f.lastGrp = group
	f.lastDry = dryRun
	if _, ok := f.status[id]; !ok {
		f.status[id] = RCJobStatus{ID: id, ExecuteID: f.execID, Group: group, Finished: true, Success: true}
	}
	return RCStartResult{JobID: id, ExecuteID: f.execID}, nil
}

func (f *fakeRC) GetJobStatus(_ context.Context, jobID int) (RCJobStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.status[jobID]
	if !ok {
		return RCJobStatus{}, ErrRCJobNotFound
	}
	return st, nil
}

func (f *fakeRC) ListJobs(_ context.Context) (RCJobList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]int, 0, len(f.status))
	for id := range f.status {
		ids = append(ids, id)
	}
	return RCJobList{ExecuteID: f.execID, JobIDs: ids}, nil
}

func (f *fakeRC) StopJob(_ context.Context, jobID int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, jobID)
	return nil
}

func (f *fakeRC) GetGroupStats(_ context.Context, group string) (models.TransferJobStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.stats[group]; ok {
		return st, nil
	}
	return models.TransferJobStats{Bytes: 2048, TotalBytes: 2048, Transfers: 2, TotalTransfers: 2, Deletes: 1}, nil
}

type fakeProfiles struct {
	mu    sync.Mutex
	snaps []ProfileSnapshot
}

func (p *fakeProfiles) ListProfileSnapshots() []ProfileSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]ProfileSnapshot, len(p.snaps))
	copy(out, p.snaps)
	return out
}

func setupOrchestrator(t *testing.T, rc RCClient, profiles ProfileInspector) (*Orchestrator, *Store, func() []audit.Action) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var mu sync.Mutex
	actions := make([]audit.Action, 0)
	orch := NewOrchestrator(Config{
		Store:        store,
		RC:           rc,
		Profiles:     profiles,
		PollInterval: 5 * time.Millisecond,
		Audit: func(a audit.Action, _ string, _ map[string]any) {
			mu.Lock()
			actions = append(actions, a)
			mu.Unlock()
		},
	})
	snapshot := func() []audit.Action {
		mu.Lock()
		defer mu.Unlock()
		out := make([]audit.Action, len(actions))
		copy(out, actions)
		return out
	}
	return orch, store, snapshot
}

func waitTerminal(t *testing.T, orch *Orchestrator, jobID string) *models.TransferJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := orch.GetJob(context.Background(), jobID)
		if err == nil && job.Status.IsTerminal() {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s to reach terminal state", jobID)
	return nil
}

func TestOrchestrator_CopyLifecycle(t *testing.T) {
	rc := newFakeRC("exec-1")
	orch, _, actions := setupOrchestrator(t, rc, nil)

	job, err := orch.Submit(context.Background(), models.TransferRequest{
		Operation: models.TransferOpCopy, SrcFs: "gdrive:src", DstFs: "s3:dst", Actor: "tester",
	})
	if err != nil {
		t.Fatalf("Submit copy: %v", err)
	}
	done := waitTerminal(t, orch, job.ID)
	if done.Status != models.TransferStatusSucceeded || done.RCExecuteID != "exec-1" || done.Stats.Bytes != 2048 {
		t.Fatalf("unexpected finished job: %+v", done)
	}
	deadline := time.Now().Add(time.Second)
	for len(actions()) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := actions(); len(got) < 2 {
		t.Fatalf("expected audit events recorded, got %v", got)
	}
}

func TestOrchestrator_SyncDryRunBarrier(t *testing.T) {
	rc := newFakeRC("exec-1")
	orch, _, _ := setupOrchestrator(t, rc, nil)

	req := models.TransferRequest{Operation: models.TransferOpSync, SrcFs: "gdrive:a", DstFs: "gdrive:b"}
	if _, err := orch.Submit(context.Background(), req); !errors.Is(err, ErrDryRunRequired) {
		t.Fatalf("expected ErrDryRunRequired, got %v", err)
	}
	preview, err := orch.DryRun(context.Background(), req)
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if preview.Token == "" || preview.Counts.Deletes != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	badReq := req
	badReq.DstFs = "gdrive:different"
	badReq.ConfirmToken = preview.Token
	if _, err := orch.Submit(context.Background(), badReq); !errors.Is(err, ErrTokenInvalidOrExpired) {
		t.Fatalf("expected ErrTokenInvalidOrExpired on mismatch, got %v", err)
	}
	req.ConfirmToken = preview.Token
	job, err := orch.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("Submit sync with valid token: %v", err)
	}
	if done := waitTerminal(t, orch, job.ID); done.Status != models.TransferStatusSucceeded {
		t.Fatalf("expected succeeded, got %+v", done)
	}
	if _, err := orch.Submit(context.Background(), req); !errors.Is(err, ErrTokenInvalidOrExpired) {
		t.Fatalf("expected ErrTokenInvalidOrExpired on replay, got %v", err)
	}
}

func TestOrchestrator_DeferralAndFaultFailFast(t *testing.T) {
	localRoot := filepath.Join(t.TempDir(), "sync")
	profiles := &fakeProfiles{snaps: []ProfileSnapshot{
		{ID: "p1", Name: "Docs", LocalPath: localRoot, State: "RUNNING"},
	}}
	rc := newFakeRC("exec-1")
	orch, _, _ := setupOrchestrator(t, rc, profiles)

	job, err := orch.Submit(context.Background(), models.TransferRequest{
		Operation: models.TransferOpCopy, SrcFs: filepath.Join(localRoot, "sub"), DstFs: "gdrive:backup",
	})
	if err != nil {
		t.Fatalf("Submit deferred: %v", err)
	}
	if job.Status != models.TransferStatusWaitingForSync || job.BlockingProfileID != "p1" {
		t.Fatalf("expected waiting_for_sync blocked by p1, got %+v", job)
	}
	profiles.mu.Lock()
	profiles.snaps[0].State = "FAULT"
	profiles.mu.Unlock()
	if err := orch.CheckDeferredJobs(context.Background()); err != nil {
		t.Fatalf("CheckDeferredJobs: %v", err)
	}
	updated, err := orch.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.TransferStatusFailed || updated.ErrorCode != "blocked_by_sync" {
		t.Fatalf("expected failed blocked_by_sync, got %+v", updated)
	}
}

func TestOrchestrator_ReconcileExecuteIDMismatchAndCancel(t *testing.T) {
	rc := newFakeRC("exec-before")
	rc.status[1] = RCJobStatus{ID: 1, ExecuteID: "exec-before", Finished: false}
	orch, _, _ := setupOrchestrator(t, rc, nil)

	job, err := orch.Submit(context.Background(), models.TransferRequest{
		Operation: models.TransferOpCopy, SrcFs: "gdrive:a", DstFs: "gdrive:b",
	})
	if err != nil {
		t.Fatal(err)
	}
	rc.mu.Lock()
	rc.execID = "exec-after"
	rc.mu.Unlock()
	if err := orch.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	after, err := orch.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != models.TransferStatusFailed || after.ErrorCode != "daemon_restarted" {
		t.Fatalf("expected daemon_restarted failure, got %+v", after)
	}
	cancelled, err := orch.Cancel(context.Background(), job.ID)
	if err != nil || cancelled.Status != models.TransferStatusFailed {
		t.Fatalf("expected idempotent cancel on terminal job, got %+v, err=%v", cancelled, err)
	}
}

func TestStore_PruneTerminal(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Now().UTC()
	old := now.Add(-40 * 24 * time.Hour)
	_ = store.CreateJob(context.Background(), &models.TransferJob{
		ID: "old-done", Operation: models.TransferOpCopy, Status: models.TransferStatusSucceeded,
		SrcFs: "a:", DstFs: "b:", RCGroup: "transfer/old-done", CreatedAt: old, UpdatedAt: old,
	})
	_ = store.CreateJob(context.Background(), &models.TransferJob{
		ID: "new-done", Operation: models.TransferOpCopy, Status: models.TransferStatusSucceeded,
		SrcFs: "a:", DstFs: "b:", RCGroup: "transfer/new-done", CreatedAt: now, UpdatedAt: now,
	})
	deleted, err := store.PruneTerminal(context.Background(), DefaultJobRetention, now)
	if err != nil || deleted != 1 {
		t.Fatalf("PruneTerminal = (%d, %v), want (1, nil)", deleted, err)
	}
}

func TestHTTPTransferRC_ProtocolShapes(t *testing.T) {
	var seenGroup string
	var seenDry bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/sync/copy":
			seenGroup, _ = body["_group"].(string)
			if cfg, ok := body["_config"].(map[string]any); ok {
				seenDry, _ = cfg["DryRun"].(bool)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jobid": 7, "executeId": "uuid-7"})
		case "/job/status":
			if id, _ := body["jobid"].(float64); id == 999 {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "job not found"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "executeId": "uuid-7", "finished": true, "success": true})
		case "/job/stop":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		case "/core/stats":
			_ = json.NewEncoder(w).Encode(map[string]any{"bytes": 512, "totalBytes": 512, "transfers": 1, "totalTransfers": 1})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	h := NewHTTPTransferRC(client.NewRcloneClient(ts.URL, "", ""))
	res, err := h.StartAsync(context.Background(), models.TransferOpCopy, models.TransferRequest{SrcFs: "a:", DstFs: "b:"}, "transfer/t1", true)
	if err != nil || res.JobID != 7 || res.ExecuteID != "uuid-7" {
		t.Fatalf("StartAsync unexpected: %+v, err=%v", res, err)
	}
	if seenGroup != "transfer/t1" || !seenDry {
		t.Fatalf("expected _group=transfer/t1 and DryRun=true, got group=%q dry=%v", seenGroup, seenDry)
	}
	if _, err := h.GetJobStatus(context.Background(), 999); !errors.Is(err, ErrRCJobNotFound) {
		t.Fatalf("expected ErrRCJobNotFound, got %v", err)
	}
	if err := h.StopJob(context.Background(), 7); err != nil {
		t.Fatalf("StopJob should be idempotent: %v", err)
	}
	st, err := h.GetGroupStats(context.Background(), "transfer/t1")
	if err != nil || st.Bytes != 512 || st.Transfers != 1 {
		t.Fatalf("GetGroupStats unexpected: %+v, err=%v", st, err)
	}
}

func TestOrchestrator_SignalDeferredCheck_CoalescedAndCloseSafe(t *testing.T) {
	localRoot := filepath.Join(t.TempDir(), "sync")
	profiles := &fakeProfiles{snaps: []ProfileSnapshot{
		{ID: "p1", Name: "Docs", LocalPath: localRoot, State: "RUNNING"},
	}}
	rc := newFakeRC("exec-1")
	orch, _, _ := setupOrchestrator(t, rc, profiles)

	job, err := orch.Submit(context.Background(), models.TransferRequest{
		Operation: models.TransferOpCopy, SrcFs: filepath.Join(localRoot, "sub"), DstFs: "gdrive:backup",
	})
	if err != nil {
		t.Fatalf("Submit deferred: %v", err)
	}
	if job.Status != models.TransferStatusWaitingForSync {
		t.Fatalf("expected waiting_for_sync, got %+v", job)
	}

	profiles.mu.Lock()
	profiles.snaps[0].State = "FAULT"
	profiles.mu.Unlock()

	for i := 0; i < 10; i++ {
		orch.SignalDeferredCheck()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		updated, err := orch.GetJob(context.Background(), job.ID)
		if err == nil && updated.Status == models.TransferStatusFailed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	updated, err := orch.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.TransferStatusFailed || updated.ErrorCode != "blocked_by_sync" {
		t.Fatalf("expected failed blocked_by_sync after SignalDeferredCheck, got %+v", updated)
	}

	if err := orch.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Signaling after Close must be a safe no-op.
	orch.SignalDeferredCheck()
}

func TestOrchestrator_SignalDeferredCheck_ZeroValue(t *testing.T) {
	// Zero-value Orchestrator (nil lifeCtx/store) must not panic on SignalDeferredCheck or Close.
	var orch Orchestrator
	orch.SignalDeferredCheck()
	if err := orch.Close(); err != nil {
		t.Fatalf("Close zero-value orchestrator: %v", err)
	}
}
