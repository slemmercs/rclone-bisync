package pathguard

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsLocalFs(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", false},
		{"remote root", "gdrive:", false},
		{"remote subdir", "gdrive:photos/2026", false},
		{"s3 bucket", "s3:my-bucket/prefix", false},
		{"abs unix", "/data/sync", true},
		{"rel dot", "./local", true},
		{"rel parent", "../other", true},
		{"tilde", "~/Documents", true},
		{"bare local", "folder/sub", true},
		{"win drive backslash", `C:\Users\me`, true},
		{"win drive slash", "D:/Media", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsLocalFs(tc.in); got != tc.want {
				t.Fatalf("IsLocalFs(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizePath_ResolvesSymlinkAndMissingLeaf(t *testing.T) {
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(tmp, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}

	got, err := NormalizePath(filepath.Join(linkDir, "future", "child"))
	if err != nil {
		t.Fatalf("NormalizePath error: %v", err)
	}
	want, err := NormalizePath(filepath.Join(realDir, "future", "child"))
	if err != nil {
		t.Fatalf("NormalizePath real error: %v", err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCheckRelation_BidirectionalAndSiblingSafe(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "data", "photos")
	child := filepath.Join(root, "2026", "vacation")
	parent := filepath.Join(tmp, "data")
	sibling := filepath.Join(tmp, "data", "photos-archive")

	tests := []struct {
		name    string
		target  string
		root    string
		wantRel OverlapRelation
		wantOK  bool
	}{
		{"equal", root, root, RelationEqual, true},
		{"target inside root", child, root, RelationInside, true},
		{"target contains root", parent, root, RelationContains, true},
		{"sibling prefix trap", sibling, root, "", false},
		{"root sibling reversed", root, sibling, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rel, ok := CheckRelation(tc.target, tc.root)
			if ok != tc.wantOK || rel != tc.wantRel {
				t.Fatalf("CheckRelation(%q, %q) = (%q, %v), want (%q, %v)",
					tc.target, tc.root, rel, ok, tc.wantRel, tc.wantOK)
			}
		})
	}
}

func TestFindOverlaps_SkipsRemotesAndReportsAll(t *testing.T) {
	tmp := t.TempDir()
	roots := []ProfileRoot{
		{ID: "p1", Name: "Photos", LocalPath: filepath.Join(tmp, "media", "photos")},
		{ID: "p2", Name: "Media", LocalPath: filepath.Join(tmp, "media")},
		{ID: "p3", Name: "Docs", LocalPath: filepath.Join(tmp, "docs")},
	}

	if got := FindOverlaps("gdrive:media", roots); len(got) != 0 {
		t.Fatalf("expected no overlaps for remote fs, got %+v", got)
	}

	got := FindOverlaps(filepath.Join(tmp, "media", "photos", "raw"), roots)
	if len(got) != 2 {
		t.Fatalf("expected 2 overlaps, got %+v", got)
	}
	if got[0].ProfileID != "p1" || got[0].Relation != RelationInside {
		t.Fatalf("unexpected first overlap: %+v", got[0])
	}
	if got[1].ProfileID != "p2" || got[1].Relation != RelationInside {
		t.Fatalf("unexpected second overlap: %+v", got[1])
	}

	first, ok := FindFirstOverlap(filepath.Join(tmp, "docs"), roots)
	if !ok || first.ProfileID != "p3" || first.Relation != RelationEqual {
		t.Fatalf("unexpected first overlap for docs: %+v (ok=%v)", first, ok)
	}
}

func TestPathLockManager_ParentChildMutualExclusion(t *testing.T) {
	tmp := t.TempDir()
	parent := filepath.Join(tmp, "data")
	child := filepath.Join(parent, "sub")
	disjoint := filepath.Join(tmp, "other")

	mgr := NewPathLockManager()
	relParent, err := mgr.Acquire(context.Background(), parent)
	if err != nil {
		t.Fatalf("Acquire parent failed: %v", err)
	}

	if _, ok := mgr.TryAcquire(child); ok {
		t.Fatal("expected child TryAcquire to fail while parent is held")
	}

	relOther, ok := mgr.TryAcquire(disjoint)
	if !ok {
		t.Fatal("expected disjoint TryAcquire to succeed while parent is held")
	}
	relOther()

	waitDone := make(chan struct{})
	go func() {
		defer close(waitDone)
		relChild, err := mgr.Acquire(context.Background(), child)
		if err != nil {
			t.Errorf("Acquire child failed: %v", err)
			return
		}
		relChild()
	}()

	select {
	case <-waitDone:
		t.Fatal("child acquired lock while parent still held")
	case <-time.After(25 * time.Millisecond):
	}

	relParent()
	relParent() // idempotent

	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for child to acquire after parent release")
	}
}

func TestPathLockManager_ReverseOrderNoDeadlock(t *testing.T) {
	tmp := t.TempDir()
	a := filepath.Join(tmp, "a")
	b := filepath.Join(tmp, "b")
	mgr := NewPathLockManager()

	var wg sync.WaitGroup
	var completed atomic.Int64
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p1, p2 := a, b
			if idx%2 == 1 {
				p1, p2 = b, a
			}
			for j := 0; j < 20; j++ {
				rel, err := mgr.Acquire(context.Background(), p1, p2)
				if err != nil {
					t.Errorf("Acquire failed: %v", err)
					return
				}
				completed.Add(1)
				rel()
			}
		}(i)
	}
	wg.Wait()
	if got := completed.Load(); got != 320 {
		t.Fatalf("completed = %d, want 320", got)
	}
}

func TestPathLockManager_ContextCancellation(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "shared")
	mgr := NewPathLockManager()

	rel, err := mgr.Acquire(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer rel()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if _, err := mgr.Acquire(ctx, p); err == nil {
		t.Fatal("expected context deadline error while lock is held")
	}
}
