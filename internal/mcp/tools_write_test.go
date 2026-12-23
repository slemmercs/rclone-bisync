package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/engine/review"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func callMCP(req func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error), args map[string]any) (*mcp.CallToolResult, error) {
	return req(context.Background(), mcp.CallToolRequest{
		Params: mcp.CallToolParams{Arguments: args},
	})
}

func TestWriteTools_ReadOnlyGuard(t *testing.T) {
	srv, err := NewServer(nil, ServerConfig{
		Version:  "v1.0.0-test",
		ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 1. bisync_trigger_sync blocked
	res, err := callMCP(srv.handleTriggerSync, map[string]any{"profile_id": "test-prof"})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(mcp.TextContent).Text, "read-only") {
		t.Errorf("expected read-only rejection for trigger_sync, got: %v, err: %v", res, err)
	}

	// 2. bisync_resolve_review blocked
	res, err = callMCP(srv.handleResolveReview, map[string]any{"decision": "KEEP_LOCAL"})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(mcp.TextContent).Text, "read-only") {
		t.Errorf("expected read-only rejection for resolve_review, got: %v, err: %v", res, err)
	}

	// 3. bisync_dedupe_by_hash blocked
	res, err = callMCP(srv.handleDedupeByHash, map[string]any{"remote": "gdrive:"})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(mcp.TextContent).Text, "read-only") {
		t.Errorf("expected read-only rejection for dedupe_by_hash, got: %v, err: %v", res, err)
	}
}

func TestWriteTools_TriggerSyncConfirmation(t *testing.T) {
	tempDir := t.TempDir()
	profilesFile := filepath.Join(tempDir, "profiles.json")

	store, err := profiles.NewStore(profilesFile, "")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	prof := &profiles.Profile{
		ID:        "prof-sync-1",
		Name:      "Documents",
		LocalPath: tempDir,
		Remote:    "local",
		Enabled:   true,
	}
	if err := store.Save(prof, "test"); err != nil {
		t.Fatalf("failed to save profile: %v", err)
	}

	executedSync := false
	executor := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		executedSync = true
		return nil
	}
	scheduler := profiles.NewScheduler(store, executor)
	profSvc := profiles.NewService(store, nil, scheduler)

	ctr := &app.Container{
		Config:         &config.Config{LocalPath: tempDir},
		ProfileService: profSvc,
	}

	srv, err := NewServer(ctr, ServerConfig{Version: "v1.0.0-test"})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	ctx := context.Background()
	if err := scheduler.Start(ctx); err != nil {
		t.Fatalf("failed to start scheduler: %v", err)
	}
	defer scheduler.Stop()

	// 1. Dry run should NOT require confirmation
	res, err := srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id": "prof-sync-1",
				"dry_run":    true,
				"resync":     true,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error on dry_run: %v", res)
	}

	// 2. Real resync (dry_run=false, resync=true) WITHOUT confirmation token
	res, err = srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id": "prof-sync-1",
				"dry_run":    false,
				"resync":     true,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error response: %v", res)
	}

	text := res.Content[0].(mcp.TextContent).Text
	var ticketResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(text), &ticketResp); err != nil {
		t.Fatalf("failed to parse ticket response: %v", err)
	}
	if ticketResp.Status != "confirmation_required" || ticketResp.Token == "" {
		t.Fatalf("expected confirmation_required with token, got: %s", text)
	}

	// 3. Real resync with invalid token
	res, err = srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id":         "prof-sync-1",
				"dry_run":            false,
				"resync":             true,
				"confirmation_token": "invalid-token-1234",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error on invalid confirmation token")
	}

	// 4. Real resync with valid confirmation token
	res, err = srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id":         "prof-sync-1",
				"dry_run":            false,
				"resync":             true,
				"confirmation_token": ticketResp.Token,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error with valid token: %v", res)
	}
	if !executedSync {
		t.Error("expected sync executor to be invoked")
	}
}

func TestWriteTools_TriggerSyncDiagnostics(t *testing.T) {
	tempDir := t.TempDir()
	store, err := profiles.NewStore(filepath.Join(tempDir, "profiles.json"), "")
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	activeReviewFile := filepath.Join(tempDir, "active_review.json")
	cfg := &config.Config{
		ActiveReviewFile: activeReviewFile,
	}

	execSyncError := fmt.Errorf("profile prof-fail: sync execution failed [TOO_MANY_DELETES]: Safety abort: too many deletes (>0%%)")
	executor := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		// Simulate review session creation on failure
		sess := review.NewSession("TOO_MANY_DELETES", "Safety abort: too many deletes", []models.DeletionCandidate{
			{ID: "del-1", Path: "file.txt", Source: models.SideLocal},
		}, nil)
		_ = review.SaveActiveSession(activeReviewFile, sess)
		return execSyncError
	}

	scheduler := profiles.NewScheduler(store, executor)
	profSvc := profiles.NewService(store, nil, scheduler)
	reviewSvc := services.NewReviewService(cfg, nil)

	p := &profiles.Profile{
		ID:        "prof-fail",
		Name:      "Fail Profile",
		LocalPath: tempDir,
		Remote:    "local",
		Enabled:   true,
	}
	_ = store.Save(p, "test")
	ctx := context.Background()
	_ = scheduler.Start(ctx)
	defer scheduler.Stop()

	ctr := &app.Container{
		ProfileService: profSvc,
		ReviewService:  reviewSvc,
	}

	srv, err := NewServer(ctr, ServerConfig{Version: "v1.0.0-test"})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	res, err := srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id": "prof-fail",
				"dry_run":    true,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected error result from failed sync, got: %v", res)
	}
	errText := res.Content[0].(mcp.TextContent).Text
	if !strings.Contains(errText, "TOO_MANY_DELETES") {
		t.Errorf("expected error to contain TOO_MANY_DELETES, got: %s", errText)
	}
	if !strings.Contains(errText, "Safety abort: too many deletes") {
		t.Errorf("expected error to contain abort reason, got: %s", errText)
	}
	if !strings.Contains(errText, "Review Barrier Active") {
		t.Errorf("expected error to note active review barrier, got: %s", errText)
	}
}

func TestWriteTools_TriggerSyncIgnoresOtherProfileReviewSession(t *testing.T) {
	tempDir := t.TempDir()
	store, err := profiles.NewStore(filepath.Join(tempDir, "profiles.json"), filepath.Join(tempDir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	activeReviewFile := filepath.Join(tempDir, "active_review.json")
	cfg := &config.Config{ActiveReviewFile: activeReviewFile}

	sess := review.NewSession("TOO_MANY_DELETES", "other profile review", []models.DeletionCandidate{
		{ID: "del-other", Path: "other.txt", Source: models.SideLocal},
	}, nil)
	sess.ProfileID = "prof-other"
	if err := review.SaveActiveSession(activeReviewFile, sess); err != nil {
		t.Fatal(err)
	}

	executor := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		return fmt.Errorf("profile %s: sync execution failed [NO_LISTINGS]", p.ID)
	}
	scheduler := profiles.NewScheduler(store, executor)
	profSvc := profiles.NewService(store, nil, scheduler)
	reviewSvc := services.NewReviewService(cfg, nil)

	_ = store.Save(&profiles.Profile{
		ID:        "prof-backup",
		Name:      "Backup Profile",
		LocalPath: tempDir,
		Remote:    "local",
		Enabled:   true,
	}, "test")
	ctx := context.Background()
	_ = scheduler.Start(ctx)
	defer scheduler.Stop()

	srv, err := NewServer(&app.Container{ProfileService: profSvc, ReviewService: reviewSvc}, ServerConfig{Version: "v1.0.0-test"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.handleTriggerSync(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{Arguments: map[string]any{"profile_id": "prof-backup", "dry_run": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("expected error result from failed sync")
	}
	errText := res.Content[0].(mcp.TextContent).Text
	if strings.Contains(errText, "Review Barrier Active") {
		t.Fatalf("expected unrelated profile review session to NOT be appended, got: %s", errText)
	}
}

func TestWriteTools_DedupeConfirmation(t *testing.T) {
	srv, err := NewServer(nil, ServerConfig{Version: "v1.0.0-test"})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	ctx := context.Background()

	// 1. mode="list" does NOT require confirmation
	res, err := srv.handleDedupeByHash(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"remote": "gdrive",
				"mode":   "list",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error on list mode: %v", res)
	}

	// 2. mode="oldest" without confirmation token
	res, err = srv.handleDedupeByHash(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"remote": "gdrive",
				"mode":   "oldest",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error response: %v", res)
	}

	text := res.Content[0].(mcp.TextContent).Text
	var ticketResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(text), &ticketResp); err != nil {
		t.Fatalf("failed to parse ticket response: %v", err)
	}
	if ticketResp.Status != "confirmation_required" || ticketResp.Token == "" {
		t.Fatalf("expected confirmation_required with token, got: %s", text)
	}

	// 3. mode="oldest" with valid token
	res, err = srv.handleDedupeByHash(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"remote":             "gdrive",
				"mode":               "oldest",
				"confirmation_token": ticketResp.Token,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error with valid token: %v", res)
	}
}

func TestWriteTools_ResolveReviewConfirmation(t *testing.T) {
	tempDir := t.TempDir()
	cfg := &config.Config{
		BaseDir:          tempDir,
		ActiveReviewFile: filepath.Join(tempDir, "review.json"),
	}

	sess := &models.ReviewSession{
		ID:     "session-test-mcp",
		Status: models.ReviewStatusReviewing,
		Conflicts: []models.ConflictCandidate{
			{ID: "cand-1", Path: "file1.txt", Name: "file1.txt"},
		},
	}
	sessBytes, err := json.Marshal(sess)
	if err != nil {
		t.Fatalf("failed to marshal session: %v", err)
	}
	if err := os.WriteFile(cfg.ActiveReviewFile, sessBytes, 0600); err != nil {
		t.Fatalf("failed to write review file: %v", err)
	}

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer mockServer.Close()
	rcClient := client.NewRcloneClient(mockServer.URL, "", "")

	reviewSvc := services.NewReviewService(cfg, rcClient)
	ctr := &app.Container{
		Config:        cfg,
		Client:        rcClient,
		ReviewService: reviewSvc,
	}

	srv, err := NewServer(ctr, ServerConfig{Version: "v1.0.0-test"})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	ctx := context.Background()

	// 1. Missing decision parameter
	res, err := srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error on missing decision")
	}

	// 1b. Traversal session ID rejection
	res, err = srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"session_id": "../../etc/passwd",
				"decision":   "keep-local",
			},
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on path traversal session_id in resolve_review, got: %v", res)
	}

	// 2. Stage decisions without execute (should NOT require confirmation)
	res, err = srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"session_id": "session-test-mcp",
				"decision":   "KEEP_LOCAL",
				"execute":    false,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error on staging: %v", res)
	}

	// 3. Execute without confirmation token
	res, err = srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"session_id": "session-test-mcp",
				"decision":   "KEEP_LOCAL",
				"execute":    true,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error response: %v", res)
	}

	text := res.Content[0].(mcp.TextContent).Text
	var ticketResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal([]byte(text), &ticketResp); err != nil {
		t.Fatalf("failed to parse ticket response: %v", err)
	}
	if ticketResp.Status != "confirmation_required" || ticketResp.Token == "" {
		t.Fatalf("expected confirmation_required with token, got: %s", text)
	}

	// 4. Execute with invalid confirmation token
	res, err = srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"session_id":         "session-test-mcp",
				"decision":           "KEEP_LOCAL",
				"execute":            true,
				"confirmation_token": "bad-token",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error on invalid token")
	}

	// 5. Execute with valid confirmation token
	res, err = srv.handleResolveReview(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"session_id":         "session-test-mcp",
				"decision":           "KEEP_LOCAL",
				"execute":            true,
				"confirmation_token": ticketResp.Token,
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error with valid token: %v", res)
	}
}

func TestMCP_AdversarialBoundaries(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BaseDir:      tmpDir,
		ProfilesFile: filepath.Join(tmpDir, "profiles.json"),
		LogFile:      filepath.Join(tmpDir, "bisync.log"),
	}
	appContainer, err := app.NewContainer(cfg)
	if err != nil {
		t.Fatalf("failed to create container: %v", err)
	}
	srv, err := NewServer(appContainer, ServerConfig{})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	ctx := context.Background()

	// 1. Dedupe with path traversal & leading dash
	res, err := srv.handleDedupeByHash(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"remote": "local",
				"path":   "-flag-injection",
			},
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on leading dash in dedupe path, got: %v", res)
	}

	res, err = srv.handleDedupeByHash(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"remote": "local",
				"path":   "foo/../../etc",
			},
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on traversal in dedupe path, got: %v", res)
	}

	// 2. Simulate filters with subpath traversal & leading dash
	res, err = srv.handleSimulateFilters(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id": "prof-test",
				"subpath":    "-dash-path",
			},
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on leading dash in simulate filters subpath, got: %v", res)
	}

	res, err = srv.handleSimulateFilters(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Arguments: map[string]any{
				"profile_id": "prof-test",
				"subpath":    "a/../../b",
			},
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on traversal in simulate filters subpath, got: %v", res)
	}
}
