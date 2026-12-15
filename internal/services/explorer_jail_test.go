package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsLocalPathJailed(t *testing.T) {
	jailDir := t.TempDir()
	outsideDir := t.TempDir()

	// 1. Normal file inside jail (existing)
	normalFile := filepath.Join(jailDir, "file.txt")
	if err := os.WriteFile(normalFile, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	base, target, ok := IsLocalPathJailed(jailDir, "file.txt")
	if !ok || base == "" || target != normalFile {
		t.Fatalf("expected valid file inside jail, got ok=%v, base=%s, target=%s", ok, base, target)
	}

	// 2. Normal non-existent file inside jail (to be created)
	_, nonExistentTarget, ok := IsLocalPathJailed(jailDir, "nested/newfile.txt")
	if !ok || nonExistentTarget != filepath.Join(jailDir, "nested/newfile.txt") {
		t.Fatalf("expected non-existent file inside jail to be allowed, got ok=%v, target=%s", ok, nonExistentTarget)
	}

	// 3. Traversal via ".."
	_, _, okEscape := IsLocalPathJailed(jailDir, "../outside.txt")
	if okEscape {
		t.Fatal("expected traversal attempt with .. to be rejected")
	}

	// 4. Direct symlink to external existing directory
	extLink := filepath.Join(jailDir, "ext_link")
	if err := os.Symlink(outsideDir, extLink); err != nil {
		t.Fatal(err)
	}
	_, _, okExtLink := IsLocalPathJailed(jailDir, "ext_link")
	if okExtLink {
		t.Fatal("expected symlink pointing outside jail to be rejected")
	}

	// 5. Direct dangling symlink to non-existent external target
	danglingExtLink := filepath.Join(jailDir, "dangling_ext")
	if err := os.Symlink(filepath.Join(outsideDir, "nonexistent"), danglingExtLink); err != nil {
		t.Fatal(err)
	}
	_, _, okDanglingExt := IsLocalPathJailed(jailDir, "dangling_ext")
	if okDanglingExt {
		t.Fatal("expected dangling symlink pointing outside jail to be rejected")
	}

	// 6. Intermediate symlink pointing outside jail with nested non-existent file
	// e.g. jailDir/ext_link/sub/escape.txt
	_, _, okNestedExt := IsLocalPathJailed(jailDir, "ext_link/sub/escape.txt")
	if okNestedExt {
		t.Fatal("expected path through intermediate external symlink to be rejected")
	}

	// 7. Intermediate dangling symlink pointing outside jail with nested non-existent file
	// e.g. jailDir/dangling_ext/sub/escape.txt
	_, _, okNestedDanglingExt := IsLocalPathJailed(jailDir, "dangling_ext/sub/escape.txt")
	if okNestedDanglingExt {
		t.Fatal("expected path through intermediate dangling external symlink to be rejected")
	}

	// 8. Intermediate symlink pointing INSIDE jail (existing)
	innerDir := filepath.Join(jailDir, "inner")
	if err := os.Mkdir(innerDir, 0755); err != nil {
		t.Fatal(err)
	}
	innerLink := filepath.Join(jailDir, "inner_link")
	if err := os.Symlink(innerDir, innerLink); err != nil {
		t.Fatal(err)
	}
	_, _, okInnerLink := IsLocalPathJailed(jailDir, "inner_link/newfile.txt")
	if !okInnerLink {
		t.Fatal("expected intermediate symlink pointing inside jail to be allowed")
	}

	// 9. Intermediate dangling symlink pointing INSIDE jail
	danglingInnerLink := filepath.Join(jailDir, "dangling_inner")
	if err := os.Symlink(filepath.Join(jailDir, "future_dir"), danglingInnerLink); err != nil {
		t.Fatal(err)
	}
	_, _, okDanglingInner := IsLocalPathJailed(jailDir, "dangling_inner/file.txt")
	if !okDanglingInner {
		t.Fatal("expected dangling symlink pointing inside jail to be allowed")
	}
}

func TestIsLocalPathJailed_DotDotInFilenameAndFailClosed(t *testing.T) {
	jailDir := t.TempDir()

	// 1. Filenames containing ".." like "report..pdf" or "data..2026..txt" are valid segments
	base, target, ok := IsLocalPathJailed(jailDir, "report..pdf")
	if !ok || target != filepath.Join(jailDir, "report..pdf") || base == "" {
		t.Fatalf("expected report..pdf to be allowed inside jail, got ok=%v target=%s", ok, target)
	}

	base2, target2, ok2 := IsLocalPathJailed(jailDir, "subfolder/archive..tar.gz")
	if !ok2 || target2 != filepath.Join(jailDir, "subfolder", "archive..tar.gz") || base2 == "" {
		t.Fatalf("expected subfolder/archive..tar.gz to be allowed, got ok=%v target=%s", ok2, target2)
	}

	// 2. Real directory traversal segments must still be blocked
	for _, bad := range []string{"..", "../", "a/../..", "a/../../etc/passwd", "sub/.."} {
		if _, _, okBad := IsLocalPathJailed(jailDir, bad); okBad {
			t.Fatalf("expected path traversal %q to be rejected", bad)
		}
	}

	// 3. Symlink cycle (ELOOP) must fail closed
	loopLink := filepath.Join(jailDir, "loopA")
	loopLinkB := filepath.Join(jailDir, "loopB")
	_ = os.Symlink(loopLinkB, loopLink)
	_ = os.Symlink(loopLink, loopLinkB)
	if _, _, okLoop := IsLocalPathJailed(jailDir, "loopA/file.txt"); okLoop {
		t.Fatal("expected symlink loop (ELOOP) to fail closed (rejected)")
	}
}
