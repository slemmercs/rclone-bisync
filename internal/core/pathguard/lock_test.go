package pathguard

import (
	"context"
	"os"
	"testing"
)

func TestPathLockManager_AcquireAndTryAcquire_FailClosedOnNormalizeError(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("os.Chdir(tmpDir): %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})
	if err := os.RemoveAll(tmpDir); err != nil {
		t.Fatalf("os.RemoveAll(tmpDir): %v", err)
	}

	mgr := NewPathLockManager()

	if release, err := mgr.Acquire(context.Background(), "relative/local/dir"); err == nil || release != nil {
		t.Fatalf("Acquire expected (nil, err) when cwd is invalid, got (%v, %v)", release != nil, err)
	}

	if release, ok := mgr.TryAcquire("relative/local/dir"); ok || release != nil {
		t.Fatalf("TryAcquire expected (nil, false) when cwd is invalid, got (%v, %v)", release != nil, ok)
	}
}
