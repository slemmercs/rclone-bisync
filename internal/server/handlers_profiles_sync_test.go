package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func waitForProfileIdle(t *testing.T, svc *profiles.Service, profileID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := svc.GetQueueSnapshot()
		busy := false
		for _, job := range snap.ActiveJobs {
			if job.ProfileID == profileID {
				busy = true
				break
			}
		}
		if !busy {
			for _, job := range snap.QueuedJobs {
				if job.ProfileID == profileID {
					busy = true
					break
				}
			}
		}
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for profile %s to become idle", profileID)
}

func TestHandler_ProfileSync(t *testing.T) {
	s, svc := setupTestServerWithProfiles(t)

	// Create test profile (starts with State.LastSync == nil)
	testDir := filepath.Join(s.Config.BaseDir, "sync_test_dir")
	p := &profiles.Profile{
		ID:        "prof_sync_test",
		Name:      "Sync Test Profile",
		Remote:    "gdrive",
		LocalPath: testDir,
		Schedule:  "manual",
		Enabled:   true,
	}
	if _, err := svc.Create(context.Background(), p); err != nil {
		t.Fatalf("failed to create test profile: %v", err)
	}

	// 1. Initial sync trigger without resync -> should require resync
	reqBody := map[string]any{
		"force":   false,
		"resync":  false,
		"dry_run": false,
	}
	w := doJSONReq(s, http.MethodPost, "/api/profiles/prof_sync_test/sync", reqBody, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if resp["requires_resync"] != true || resp["status"] != "requires_resync" {
		t.Fatalf("expected requires_resync: true and status: requires_resync, got %+v", resp)
	}

	// Verify that the intercept notice was logged to bisync.log
	logData, err := os.ReadFile(s.Config.LogFile)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}
	if !strings.Contains(string(logData), "REQUIRES_RESYNC") || !strings.Contains(string(logData), "prof_sync_test") {
		t.Fatalf("expected REQUIRES_RESYNC log entry in bisync.log, got: %s", string(logData))
	}

	// 2. Initial sync trigger with resync: true without confirmation -> downgrades to preview
	reqBodyUnconfirmed := map[string]any{
		"force":   false,
		"resync":  true,
		"dry_run": false,
	}
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof_sync_test/sync", reqBodyUnconfirmed, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with unconfirmed resync, got %d: %s", w.Code, w.Body.String())
	}
	var respUnconfirmed map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respUnconfirmed); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respUnconfirmed["status"] != "resync_preview_required" {
		t.Fatalf("expected status: resync_preview_required for unconfirmed resync, got %+v", respUnconfirmed)
	}
	waitForProfileIdle(t, svc, "prof_sync_test")

	// 3. Security check: confirm_resync in payload is rejected via DisallowUnknownFields
	reqBodyConfirmAttempt := map[string]any{
		"force":          false,
		"resync":         true,
		"dry_run":        false,
		"confirm_resync": true,
	}
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof_sync_test/sync", reqBodyConfirmAttempt, true)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when attempting confirm_resync payload injection, got %d", w.Code)
	}

	// 4. Initial sync trigger with resync: true and valid confirmation_token -> should succeed
	ticket, err := svc.IssueResyncToken("prof_sync_test", false)
	if err != nil {
		t.Fatalf("failed to issue resync token: %v", err)
	}
	reqBodyResync := map[string]any{
		"force":              false,
		"resync":             true,
		"dry_run":            false,
		"confirmation_token": ticket.ID,
	}
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof_sync_test/sync", reqBodyResync, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with resync: true and valid token, got %d: %s", w.Code, w.Body.String())
	}
	var respResync map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respResync); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respResync["status"] != "success" {
		t.Fatalf("expected status: success with resync: true and valid token, got %+v", respResync)
	}
	waitForProfileIdle(t, svc, "prof_sync_test")

	// 3. Mark profile as having synced (LastSync set)
	now := time.Now()
	err = svc.UpdateState("prof_sync_test", profiles.OperationalState{
		LastSync: &now,
		Status:   profiles.StatusHealthy,
	})
	if err != nil {
		t.Fatalf("failed to update state: %v", err)
	}

	// Subsequent sync without resync -> should now succeed directly
	w = doJSONReq(s, http.MethodPost, "/api/profiles/prof_sync_test/sync", reqBody, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK after initialized, got %d: %s", w.Code, w.Body.String())
	}
	var respSubsequent map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respSubsequent); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respSubsequent["status"] != "success" {
		t.Fatalf("expected status: success after initialization, got %+v", respSubsequent)
	}

	// 4. Trigger sync on nonexistent profile -> should return 404
	w = doJSONReq(s, http.MethodPost, "/api/profiles/nonexistent_prof/sync", reqBody, true)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found for missing profile, got %d", w.Code)
	}
}

func TestHandleAction_RequiresResync(t *testing.T) {
	s, svc := setupTestServerWithProfiles(t)

	// Create test profile (starts with State.LastSync == nil)
	testDir := filepath.Join(s.Config.BaseDir, "sync_test_dir_action")
	p := &profiles.Profile{
		ID:        "prof_action_test",
		Name:      "Action Sync Test Profile",
		Remote:    "gdrive",
		LocalPath: testDir,
		Schedule:  "manual",
		Enabled:   true,
	}
	if _, err := svc.Create(context.Background(), p); err != nil {
		t.Fatalf("failed to create test profile: %v", err)
	}

	// 1. Post start_sync via /api/action without resync -> should return status: requires_resync
	reqBody := map[string]any{
		"action":     "start_sync",
		"profile_id": "prof_action_test",
	}
	w := doJSONReq(s, http.MethodPost, "/api/action", reqBody, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if resp["requires_resync"] != true || resp["status"] != "requires_resync" {
		t.Fatalf("expected requires_resync: true and status: requires_resync, got %+v", resp)
	}

	// Verify that the intercept notice was logged to bisync.log
	logDataAction, err := os.ReadFile(s.Config.LogFile)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}
	if !strings.Contains(string(logDataAction), "REQUIRES_RESYNC") || !strings.Contains(string(logDataAction), "prof_action_test") {
		t.Fatalf("expected REQUIRES_RESYNC log entry in bisync.log, got: %s", string(logDataAction))
	}

	// 2. Post force_resync via /api/action without token -> must be downgraded to preview
	reqBodyAttempt := map[string]any{
		"action":     "force_resync",
		"profile_id": "prof_action_test",
	}
	w = doJSONReq(s, http.MethodPost, "/api/action", reqBodyAttempt, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with force_resync downgrade, got %d: %s", w.Code, w.Body.String())
	}
	var respAttempt map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respAttempt); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respAttempt["status"] != "resync_preview_required" {
		t.Fatalf("expected status: resync_preview_required for action without token, got %+v", respAttempt)
	}
	waitForProfileIdle(t, svc, "prof_action_test")

	// 2b. confirm_resync injection must be rejected with 400 Bad Request
	reqBodyInject := map[string]any{
		"action":         "force_resync",
		"profile_id":     "prof_action_test",
		"confirm_resync": true,
	}
	wInject := doJSONReq(s, http.MethodPost, "/api/action", reqBodyInject, true)
	if wInject.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for confirm_resync injection, got %d: %s", wInject.Code, wInject.Body.String())
	}

	// 2b. Post force_resync via /api/action with valid confirmation_token -> should succeed
	ticketAction, err := svc.IssueResyncToken("prof_action_test", false)
	if err != nil {
		t.Fatalf("failed to issue resync token: %v", err)
	}
	reqBodyResync := map[string]any{
		"action":             "force_resync",
		"profile_id":         "prof_action_test",
		"confirmation_token": ticketAction.ID,
	}
	w = doJSONReq(s, http.MethodPost, "/api/action", reqBodyResync, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with force_resync and valid token, got %d: %s", w.Code, w.Body.String())
	}
	var respResync map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respResync); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respResync["status"] != "success" {
		t.Fatalf("expected status: success with force_resync and valid token, got %+v", respResync)
	}
	waitForProfileIdle(t, svc, "prof_action_test")

	// 3. Mark profile as initialized
	now := time.Now()
	err = svc.UpdateState("prof_action_test", profiles.OperationalState{
		LastSync: &now,
		Status:   profiles.StatusHealthy,
	})
	if err != nil {
		t.Fatalf("failed to update state: %v", err)
	}

	// 4. Subsequent start_sync via /api/action -> should succeed directly
	w = doJSONReq(s, http.MethodPost, "/api/action", reqBody, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK after initialized, got %d: %s", w.Code, w.Body.String())
	}
	var respSubsequent map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &respSubsequent); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}
	if respSubsequent["status"] != "success" {
		t.Fatalf("expected status: success after initialization, got %+v", respSubsequent)
	}
}

func TestReviewSyncBarrier(t *testing.T) {
	s, svc := setupTestServerWithProfiles(t)

	// Create test profile
	p := &profiles.Profile{
		ID:        "prof_review_block",
		Name:      "Review Block Test",
		Remote:    "gdrive",
		LocalPath: filepath.Join(s.Config.BaseDir, "block_dir"),
		Schedule:  "manual",
		Enabled:   true,
	}
	now := time.Now()
	p.State.LastSync = &now
	p.State.Status = profiles.StatusHealthy
	if _, err := svc.Create(context.Background(), p); err != nil {
		t.Fatalf("failed to create test profile: %v", err)
	}

	// Attach ReviewService with an active blocking review session for this profile
	reviewSvc := services.NewReviewService(s.Config, nil)
	s.ReviewService = reviewSvc

	sessionFile := filepath.Join(s.Config.BaseDir, "active_review_session.json")
	dummySession := &models.ReviewSession{
		ID:        "session-123",
		ProfileID: "prof_review_block",
		Status:    models.ReviewStatusCreated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	sessData, _ := json.Marshal(dummySession)
	if err := os.WriteFile(sessionFile, sessData, 0644); err != nil {
		t.Fatalf("failed to write review session file: %v", err)
	}

	// 1. /api/profiles/{id}/sync should be blocked
	reqBody := map[string]any{"force": false}
	w := doJSONReq(s, http.MethodPost, "/api/profiles/prof_review_block/sync", reqBody, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["status"] != "error" || !strings.Contains(resp["msg"].(string), "unresolved interactive review session") {
		t.Fatalf("expected sync blocked error, got %+v", resp)
	}

	// 2. /api/action with dry_run should ALSO be blocked
	wAction := doJSONReq(s, http.MethodPost, "/api/action", map[string]any{
		"action":     "dry_run",
		"profile_id": "prof_review_block",
	}, true)
	var respAction map[string]any
	_ = json.Unmarshal(wAction.Body.Bytes(), &respAction)
	if respAction["status"] != "error" || !strings.Contains(respAction["msg"].(string), "unresolved interactive review session") {
		t.Fatalf("expected dry_run blocked error, got %+v", respAction)
	}
}

func TestHandleAction_EdgeCasesAndSyncServiceFallback(t *testing.T) {
	s, _ := setupTestServerWithProfiles(t)

	// 1. Invalid JSON body
	w := doJSONReq(s, http.MethodPost, "/api/action", "invalid-json-string", true)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid body, got %d", w.Code)
	}

	// 2. SyncService not initialized (nil)
	s.SyncService = nil
	s.ProfileService = nil
	w = doJSONReq(s, http.MethodPost, "/api/action", map[string]any{"action": "status"}, true)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var respNil map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &respNil)
	if respNil["status"] != "error" || respNil["msg"] != "SyncService not initialized" {
		t.Fatalf("expected SyncService not initialized, got: %+v", respNil)
	}

	// 3. Review barrier for non-profile action
	reviewSvc := services.NewReviewService(s.Config, nil)
	s.ReviewService = reviewSvc
	sessionFile := filepath.Join(s.Config.BaseDir, "active_review_session.json")
	dummySession := &models.ReviewSession{
		ID:        "session-global",
		Status:    models.ReviewStatusCreated,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	sessData, _ := json.Marshal(dummySession)
	_ = os.WriteFile(sessionFile, sessData, 0644)

	s.SyncService = services.NewSyncService(s.Config, nil)
	w = doJSONReq(s, http.MethodPost, "/api/action", map[string]any{"action": "status"}, true)
	var respGlobalBlock map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &respGlobalBlock)
	if respGlobalBlock["status"] != "error" || !strings.Contains(respGlobalBlock["msg"].(string), "unresolved interactive review session") {
		t.Fatalf("expected global review barrier error, got: %+v", respGlobalBlock)
	}
}

func TestHandlePendingDeletions_NilService(t *testing.T) {
	s := &Server{
		DeletionService: nil,
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/pending-deletions", nil)
	s.handlePendingDeletions(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("expected empty array, got %s", w.Body.String())
	}
}

func TestHandler_ProfileSync_AsyncDecoupledFromHTTPContext(t *testing.T) {
	// Arrange: setup server with a slow executor that blocks until released
	s, svc := setupTestServerWithProfiles(t)

	tmpDir := s.Config.BaseDir
	store, err := profiles.NewStore(filepath.Join(tmpDir, "async_profiles.json"), filepath.Join(tmpDir, "async_hist.json"))
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)
	slowExec := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		close(started)
		select {
		case <-release:
			finished <- nil
			return nil
		case <-ctx.Done():
			finished <- ctx.Err()
			return ctx.Err()
		}
	}
	sched := profiles.NewScheduler(store, slowExec)
	_ = sched.Start(context.Background())
	t.Cleanup(func() { sched.Stop() })

	slowSvc := profiles.NewService(store, nil, sched)
	s.ProfileService = slowSvc
	_ = svc

	now := time.Now()
	p := &profiles.Profile{
		ID:        "prof_slow_async",
		Name:      "Slow Async Profile",
		Remote:    "gdrive",
		LocalPath: filepath.Join(tmpDir, "slow_dir"),
		Schedule:  "manual",
		Enabled:   true,
		State:     profiles.OperationalState{LastSync: &now, Status: profiles.StatusHealthy},
	}
	if _, err := slowSvc.Create(context.Background(), p); err != nil {
		t.Fatalf("failed to create profile: %v", err)
	}

	// Act: trigger dry_run via /api/action with a cancellable HTTP request context
	reqCtx, reqCancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(`{"action":"dry_run","profile_id":"prof_slow_async"}`)).WithContext(reqCtx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Dashboard-Request", "1")
	w := httptest.NewRecorder()

	start := time.Now()
	s.ServeHTTP(w, req)
	elapsed := time.Since(start)

	// Assert: HTTP 200 returns immediately without waiting for slow executor
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	if elapsed > 100*time.Millisecond {
		t.Errorf("expected immediate HTTP response, took %v", elapsed)
	}

	// Wait for background job to start, then cancel the HTTP request context
	select {
	case <-started:
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for slow executor to start")
	}
	reqCancel()

	// Verify job is NOT cancelled by HTTP context cancellation
	select {
	case err := <-finished:
		t.Fatalf("expected job to stay running after HTTP context cancellation, but it exited with: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	// Release executor and confirm clean completion
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("expected nil error on completion, got: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for slow executor to complete")
	}
}
