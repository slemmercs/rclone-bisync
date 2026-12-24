package profiles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type mockRemoteChecker struct {
	remotes []string
	configs map[string]map[string]interface{}
	err     error
}

func (m *mockRemoteChecker) ListRemotes(ctx context.Context) ([]string, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.remotes, nil
}

func (m *mockRemoteChecker) GetRemoteConfig(ctx context.Context, name string) map[string]interface{} {
	if m.configs != nil {
		return m.configs[name]
	}
	return nil
}

func TestProfileService_CRUDAndHistory(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	remotes := &mockRemoteChecker{remotes: []string{"gdrive:", "onedrive:"}}
	sched := NewScheduler(store, nil)
	_ = sched.Start(context.Background())
	defer sched.Stop()

	svc := NewService(store, remotes, sched)

	// Test List before create
	emptyList := svc.List(false)
	if len(emptyList) != 0 {
		t.Fatalf("expected empty list, got %d", len(emptyList))
	}

	ctx := context.Background()

	// 1. Remote list
	rList, err := svc.ListRemotes(ctx)
	if err != nil || len(rList) != 2 {
		t.Fatalf("expected 2 remotes, got %v (err: %v)", rList, err)
	}

	// 2. Create with invalid remote
	badRemoteProfile := &Profile{
		ID:        "p-invalid",
		Name:      "Invalid Remote",
		Remote:    "dropbox:",
		LocalPath: "/tmp",
	}
	if _, err := svc.Create(ctx, badRemoteProfile); err == nil {
		t.Fatal("expected error creating profile with unconfigured remote")
	}

	// 3. Create valid profile
	validProfile := &Profile{
		ID:        "work-sync",
		Name:      "Work Google Drive",
		Remote:    "gdrive",
		LocalPath: "/tmp/work",
		Enabled:   true,
	}
	created, err := svc.Create(ctx, validProfile)
	if err != nil {
		t.Fatalf("failed to create profile: %v", err)
	}
	if created.ID != "work-sync" || created.Version != 1 {
		t.Fatalf("unexpected created profile: %+v", created)
	}

	// 4. Duplicate create error
	if _, err := svc.Create(ctx, validProfile); err != ErrProfileAlreadyExists {
		t.Fatalf("expected ErrProfileAlreadyExists, got %v", err)
	}

	// 5. Update
	created.Schedule = "30m"
	updated, err := svc.Update(ctx, created, "Interval change")
	if err != nil {
		t.Fatalf("failed to update profile: %v", err)
	}
	if updated.Version != 2 || updated.Schedule != "30m" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	// 6. Clone
	cloned, err := svc.Clone(ctx, "work-sync", "work-clone", "Cloned Work Sync")
	if err != nil {
		t.Fatalf("failed to clone profile: %v", err)
	}
	if cloned.ID != "work-clone" || cloned.Version != 1 || cloned.Name != "Cloned Work Sync" {
		t.Fatalf("unexpected cloned profile: %+v", cloned)
	}

	// Clone already exists error
	if _, err := svc.Clone(ctx, "work-sync", "work-clone", "Another Clone"); err != ErrProfileAlreadyExists {
		t.Fatalf("expected ErrProfileAlreadyExists, got: %v", err)
	}

	// 7. Rollback
	rolledBack, err := svc.Rollback(ctx, "work-sync", 1)
	if err != nil {
		t.Fatalf("failed to rollback profile: %v", err)
	}
	if rolledBack.Version != 3 || rolledBack.Schedule != "manual" {
		t.Fatalf("expected rolled back profile version 3 with manual schedule, got: %+v", rolledBack)
	}

	// 8. TriggerSync
	if err := svc.TriggerSync(ctx, "work-sync", false); err != nil {
		t.Fatalf("expected trigger sync success, got: %v", err)
	}

	// 9. Delete
	if err := svc.Delete(ctx, "work-clone"); err != nil {
		t.Fatalf("failed to delete cloned profile: %v", err)
	}
	if _, err := svc.Get("work-clone"); err != ErrProfileNotFound {
		t.Fatalf("expected ErrProfileNotFound for deleted profile, got %v", err)
	}

	// 10. Auto-generated ID and directory provisioning on Create
	nestedDir := filepath.Join(tmpDir, "auto_provision_dir", "sub")
	autoProfile := &Profile{
		Name:      "Auto Generated ID Profile",
		Remote:    "gdrive",
		LocalPath: nestedDir,
		Enabled:   true,
	}
	autoCreated, err := svc.Create(ctx, autoProfile)
	if err != nil {
		t.Fatalf("failed to create profile with auto-id: %v", err)
	}
	if !strings.HasPrefix(autoCreated.ID, "prof_") {
		t.Fatalf("expected auto-generated ID to start with prof_, got: %s", autoCreated.ID)
	}
	if fi, err := os.Stat(nestedDir); err != nil || !fi.IsDir() {
		t.Fatalf("expected directory %s to be auto-provisioned, err: %v", nestedDir, err)
	}

	// 11. Auto-generated ID on Clone
	clonedAuto, err := svc.Clone(ctx, autoCreated.ID, "", "Cloned Auto")
	if err != nil {
		t.Fatalf("failed to clone with empty target id: %v", err)
	}
	if !strings.HasPrefix(clonedAuto.ID, "prof_") || clonedAuto.ID == autoCreated.ID {
		t.Fatalf("expected unique auto-generated clone ID, got: %s", clonedAuto.ID)
	}

	// 12. Check version history actions
	hist, err := svc.GetHistory("work-sync")
	if err != nil || len(hist) < 2 {
		t.Fatalf("expected at least 2 history records for work-sync, got %d (err: %v)", len(hist), err)
	}
	if hist[0].Action != "CREATED" {
		t.Fatalf("expected first history action to be CREATED, got: %s", hist[0].Action)
	}

	// 13. Path outside home/tmp that does not exist returns clear error
	outsideProfile := &Profile{
		ID:        "prof_outside",
		Name:      "Outside Path",
		Remote:    "gdrive",
		LocalPath: "/root/forbidden-test-dir-12345",
		Enabled:   true,
	}
	_, err = svc.Create(ctx, outsideProfile)
	if err == nil || !strings.Contains(err.Error(), "must reside within your home directory") {
		t.Fatalf("expected error for outside paths, got: %v", err)
	}
}

func TestResolveAndEnsureLocalPath_PathConfinement(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Skip("skipping test: no user home directory available")
	}

	// Act & Assert 1: Valid subpath in tmpDir is auto-provisioned
	subTmp := filepath.Join(tmpDir, "auto_test_sub")
	resolvedTmp, err := resolveAndEnsureLocalPath(subTmp)
	if err != nil {
		t.Fatalf("expected valid tmp path to succeed, got: %v", err)
	}
	if resolvedTmp != subTmp {
		t.Errorf("expected %q, got %q", subTmp, resolvedTmp)
	}

	// Act & Assert 2: Path traversal attempting to escape tmpDir is rejected or not auto-provisioned
	traversalPath := filepath.Join(tmpDir, "../../../root/nonexistent_escape_target")
	_, err = resolveAndEnsureLocalPath(traversalPath)
	if err == nil {
		t.Fatalf("expected path traversal escaping safe root to fail")
	}

	// Act & Assert 3: Tilde expansion within home directory
	tildePath := "~/test_rclone_tilde_sub"
	expectedHomeSub := filepath.Join(homeDir, "test_rclone_tilde_sub")
	resolvedTilde, err := resolveAndEnsureLocalPath(tildePath)
	if err != nil {
		t.Fatalf("expected tilde path to resolve cleanly, got: %v", err)
	}
	defer os.Remove(resolvedTilde)
	if resolvedTilde != expectedHomeSub {
		t.Errorf("expected %q, got %q", expectedHomeSub, resolvedTilde)
	}
}

func TestValidateRemote_IncompatibilityGuards(t *testing.T) {
	checker := &mockRemoteChecker{
		remotes: []string{"valid_drive:", "my_union:", "my_combine:"},
		configs: map[string]map[string]interface{}{
			"valid_drive": {"type": "drive"},
			"my_union":    {"type": "union"},
			"my_combine":  {"type": "combine"},
		},
	}

	ctx := context.Background()

	// Valid remote should pass
	if err := ValidateRemote(ctx, checker, "valid_drive"); err != nil {
		t.Fatalf("expected valid_drive to pass, got: %v", err)
	}

	// Incompatible union should be rejected (ADR-017)
	err := ValidateRemote(ctx, checker, "my_union")
	if err == nil {
		t.Fatal("expected union remote to be rejected")
	}
	if !strings.Contains(err.Error(), "unsupported backend \"union\"") {
		t.Errorf("unexpected error message: %v", err)
	}

	// Incompatible combine should be rejected (ADR-017)
	err = ValidateRemote(ctx, checker, "my_combine:")
	if err == nil {
		t.Fatal("expected combine remote to be rejected")
	}
	if !strings.Contains(err.Error(), "unsupported backend \"combine\"") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestService_QueueMethods(t *testing.T) {
	// Nil service / scheduler safe handling
	var nilSvc *Service
	if nilSvc.IsQueuePaused() {
		t.Fatal("expected false for nil service IsQueuePaused")
	}
	if err := nilSvc.CancelQueuedJob("prof-1"); err == nil {
		t.Fatal("expected error for nil service CancelQueuedJob")
	}
	if n := nilSvc.ClearQueue(); n != 0 {
		t.Fatalf("expected 0 for nil service ClearQueue, got %d", n)
	}

	tmpDir := t.TempDir()
	store, _ := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	sched := NewScheduler(store, nil)
	svc := NewService(store, nil, sched)

	if svc.IsQueuePaused() {
		t.Fatal("expected false for running scheduler")
	}
	sched.PauseDispatcher()
	if !svc.IsQueuePaused() {
		t.Fatal("expected true after pausing dispatcher")
	}
}

func TestResolveAndEnsureLocalPath_SymlinkEscapeAndDotDotNames(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Directory containing ".." as part of name (e.g. sub..folder) must be allowed
	dotDotSub := filepath.Join(tmpDir, "my..folder", "child")
	resolved, err := resolveAndEnsureLocalPath(dotDotSub)
	if err != nil {
		t.Fatalf("expected folder containing '..' in name to be permitted, got: %v", err)
	}
	if resolved != dotDotSub {
		t.Errorf("expected %q, got %q", dotDotSub, resolved)
	}

	// 2. Relative traversal attempt must be rejected
	traversal := tmpDir + "/sub/../../../../../etc/forbidden"
	if _, err := resolveAndEnsureLocalPath(traversal); err == nil {
		t.Fatal("expected traversal '..' to be rejected")
	}

	// 3. Symlink inside safe root pointing outside safe root must be rejected
	symlinkTarget := t.TempDir()
	// Create symlink pointing outside tmpDir to another directory, or directly to /etc
	symlinkPath := filepath.Join(tmpDir, "escape_symlink")
	if err := os.Symlink("/etc", symlinkPath); err == nil {
		escapedTarget := filepath.Join(symlinkPath, "passwd")
		_, err = resolveAndEnsureLocalPath(escapedTarget)
		if err == nil {
			t.Fatal("expected symlink pointing outside safe roots to be rejected")
		}
	}
	_ = symlinkTarget
}

func TestProfileService_LocalRemotePathValidation(t *testing.T) {
	tmpDir := t.TempDir()
	store, _ := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	checker := &mockRemoteChecker{remotes: []string{"gdrive:", "onedrive:"}}
	svc := NewService(store, checker, nil)
	ctx := context.Background()

	// 1. "local" remote with valid RemotePath succeeds even though cloud remotes are configured
	localTarget := filepath.Join(tmpDir, "local_remote_target")
	pValid := &Profile{
		ID:         "prof_local_valid",
		Name:       "Local Valid",
		Remote:     "local",
		RemotePath: localTarget,
		LocalPath:  filepath.Join(tmpDir, "local_src"),
		Enabled:    true,
	}
	created, err := svc.Create(ctx, pValid)
	if err != nil {
		t.Fatalf("expected 'local' remote to be valid, got: %v", err)
	}
	if created.RemotePath != localTarget {
		t.Errorf("expected RemotePath %q, got %q", localTarget, created.RemotePath)
	}

	// 2. "local" remote with empty RemotePath is permitted without error
	pEmpty := &Profile{
		ID:         "prof_local_empty",
		Name:       "Local Empty",
		Remote:     "local",
		RemotePath: "   ",
		LocalPath:  filepath.Join(tmpDir, "local_src2"),
		Enabled:    true,
	}
	if _, err := svc.Create(ctx, pEmpty); err != nil {
		t.Fatalf("expected empty RemotePath to be permitted, got: %v", err)
	}

	// 3. "local" remote with unsafe RemotePath fails provisioning
	pUnsafe := &Profile{
		ID:         "prof_local_unsafe",
		Name:       "Local Unsafe",
		Remote:     "local",
		RemotePath: "/root/forbidden-test-target",
		LocalPath:  filepath.Join(tmpDir, "local_src3"),
		Enabled:    true,
	}
	if _, err := svc.Create(ctx, pUnsafe); err == nil {
		t.Fatal("expected unsafe RemotePath to be rejected")
	}
}

func TestProfileService_ConcurrentCreateSameID(t *testing.T) {
	tmpDir := t.TempDir()
	store, _ := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	svc := NewService(store, nil, nil)
	ctx := context.Background()

	const concurrency = 10
	var wg sync.WaitGroup
	wg.Add(concurrency)

	successCount := 0
	conflictCount := 0
	var mu sync.Mutex

	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			p := &Profile{
				ID:         "shared-id-race",
				Name:       "Race Workload",
				Remote:     "local",
				RemotePath: filepath.Join(tmpDir, "target"),
				LocalPath:  filepath.Join(tmpDir, "src"),
				Enabled:    true,
			}
			_, err := svc.Create(ctx, p)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successCount++
			} else if errors.Is(err, ErrProfileAlreadyExists) {
				conflictCount++
			}
		}()
	}

	wg.Wait()

	if successCount != 1 {
		t.Fatalf("expected exactly 1 successful create, got %d", successCount)
	}
	if conflictCount != concurrency-1 {
		t.Fatalf("expected %d conflict errors, got %d", concurrency-1, conflictCount)
	}
}

func TestService_CreateAndClone_EmptyIDAutoGeneration(t *testing.T) {
	tmpDir := t.TempDir()
	store, _ := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	svc := NewService(store, nil, nil)
	ctx := context.Background()

	p := &Profile{
		Name:       "Auto ID Workload",
		Remote:     "local",
		RemotePath: filepath.Join(tmpDir, "remote"),
		LocalPath:  filepath.Join(tmpDir, "local"),
		Enabled:    true,
	}
	created, err := svc.Create(ctx, p)
	if err != nil {
		t.Fatalf("expected successful creation with auto-generated ID, got: %v", err)
	}
	if !strings.HasPrefix(created.ID, "prof_") {
		t.Errorf("expected ID prefix 'prof_', got: %s", created.ID)
	}

	// Clone with empty new ID
	cloned, err := svc.Clone(ctx, created.ID, "", "Cloned Workload")
	if err != nil {
		t.Fatalf("expected successful clone with auto-generated ID, got: %v", err)
	}
	if !strings.HasPrefix(cloned.ID, "prof_") {
		t.Errorf("expected cloned ID prefix 'prof_', got: %s", cloned.ID)
	}
	if cloned.ID == created.ID {
		t.Errorf("cloned ID %s should be distinct from parent %s", cloned.ID, created.ID)
	}
}

func TestProfileService_EnqueueSync(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Nil scheduler returns an error cleanly.
	noSched := NewService(store, nil, nil)
	if err := noSched.EnqueueSync(context.Background(), "p1", false); err == nil {
		t.Fatal("expected error when scheduler is nil")
	}

	done := make(chan SyncOptions, 1)
	sched := NewScheduler(store, func(_ context.Context, _ *Profile, opts SyncOptions) error {
		done <- opts
		return nil
	})
	if err := sched.Start(context.Background()); err != nil {
		t.Fatalf("sched.Start: %v", err)
	}
	defer sched.Stop()

	svc := NewService(store, nil, sched)
	p, err := svc.Create(context.Background(), &Profile{
		ID:         "enqueue-test",
		Name:       "Enqueue Test",
		Remote:     "local",
		RemotePath: filepath.Join(tmpDir, "dst"),
		LocalPath:  filepath.Join(tmpDir, "src"),
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := svc.EnqueueSync(context.Background(), p.ID, true); err != nil {
		t.Fatalf("EnqueueSync: %v", err)
	}
	got := <-done
	if !got.Force {
		t.Fatalf("expected Force=true forwarded, got %+v", got)
	}
}
