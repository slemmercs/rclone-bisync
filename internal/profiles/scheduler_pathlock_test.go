package profiles

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
)

func TestScheduler_PathLockAndStateChangeHook(t *testing.T) {
	tmpDir := t.TempDir()
	localRoot := filepath.Join(tmpDir, "sync")
	store, err := NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	if err != nil {
		t.Fatal(err)
	}
	p := &Profile{
		ID:        "p-lock",
		Name:      "Locked",
		LocalPath: localRoot,
		Remote:    "gdrive",
		Schedule:  "manual",
		Enabled:   true,
	}
	if err := store.Save(p, "init"); err != nil {
		t.Fatal(err)
	}

	locks := pathguard.NewPathLockManager()
	var (
		mu       sync.Mutex
		statuses []string
		started  = make(chan struct{})
		release  = make(chan struct{})
	)
	exec := func(_ context.Context, _ *Profile, _ SyncOptions) error {
		close(started)
		<-release
		return nil
	}

	sched := NewScheduler(store, exec,
		WithPathLockManager(locks),
		WithStateChangeHook(func(_, status string) {
			mu.Lock()
			statuses = append(statuses, status)
			mu.Unlock()
		}),
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sched.Stop()

	done := make(chan error, 1)
	go func() {
		done <- sched.TriggerSync(ctx, "p-lock", false)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for profile sync to start")
	}

	// While profile sync runs, TryAcquire on a descendant local path must fail.
	if rel, ok := locks.TryAcquire(filepath.Join(localRoot, "nested")); ok {
		rel()
		t.Fatal("expected overlapping descendant path lock to be held by running profile sync")
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("TriggerSync failed: %v", err)
	}

	// After sync completes, lock must be released.
	if rel, ok := locks.TryAcquire(filepath.Join(localRoot, "nested")); !ok {
		t.Fatal("expected overlapping path lock to be released after profile sync")
	} else {
		rel()
	}

	mu.Lock()
	defer mu.Unlock()
	if len(statuses) < 2 || statuses[0] != string(StatusRunning) || statuses[len(statuses)-1] != string(StatusHealthy) {
		t.Fatalf("expected [RUNNING, ..., HEALTHY] state hook transitions, got %v", statuses)
	}
}
