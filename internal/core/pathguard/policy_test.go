package pathguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsLocalFs_ExtendedCases(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"   ", false},
		{"/tmp/foo", true},
		{"./rel", true},
		{"~/docs", true},
		{"C:\\data", true},
		{"C:/data", true},
		{"C:", true},
		{"plain", true},
		{"gdrive:docs", false},
		{"s3:bucket/key", false},
	}
	for _, tc := range cases {
		if got := IsLocalFs(tc.in); got != tc.want {
			t.Errorf("IsLocalFs(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestNormalizePath_HomeAndEmpty(t *testing.T) {
	if got, err := NormalizePath("   "); err != nil || got != "" {
		t.Fatalf("expected empty normalized path, got %q err=%v", got, err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	got, err := NormalizePath("~")
	if err != nil || got == "" {
		t.Fatalf("expected resolved home dir, got %q err=%v", got, err)
	}
	gotSub, err := NormalizePath("~/nonexistent-sub-xyz")
	if err != nil || !strings.HasSuffix(gotSub, filepath.Join("", "nonexistent-sub-xyz")) {
		t.Fatalf("expected joined home subdir, got %q err=%v (home=%s)", gotSub, err, home)
	}
}

func TestProtectedDirsFromConfig_DeduplicatesAndDefaults(t *testing.T) {
	dir := t.TempDir()
	dirs := ProtectedDirsFromConfig(
		filepath.Join(dir, "rclone.conf"),
		filepath.Join(dir, "audit.db"),
		filepath.Join(dir, "sub", "profiles.json"),
		"",
	)
	if len(dirs) != 2 {
		t.Fatalf("expected 2 deduplicated protected dirs, got %v", dirs)
	}

	// Empty rcloneConfigFile falls back to ~/.config/rclone when home exists.
	defDirs := ProtectedDirsFromConfig("", "", "", "")
	if len(defDirs) != 1 || !strings.HasSuffix(filepath.ToSlash(defDirs[0]), ".config/rclone") {
		t.Fatalf("expected default ~/.config/rclone protected dir, got %v", defDirs)
	}
}

func TestValidateLocalPathPolicy(t *testing.T) {
	root := t.TempDir()
	protected := filepath.Join(root, "ctrl")
	allowed := filepath.Join(root, "allowed")
	other := filepath.Join(root, "other")

	if err := ValidateLocalPathPolicy("gdrive:docs", []string{protected}, []string{allowed}); err != nil {
		t.Fatalf("expected remote spec allowed, got %v", err)
	}
	if err := ValidateLocalPathPolicy(filepath.Join(protected, "rclone.conf"), []string{protected}, nil); err == nil {
		t.Fatal("expected protected dir to be rejected")
	}
	if err := ValidateLocalPathPolicy(filepath.Join(allowed, "sub"), []string{protected}, []string{allowed}); err != nil {
		t.Fatalf("expected path inside allowed root to pass, got %v", err)
	}
	if err := ValidateLocalPathPolicy(other, []string{protected}, []string{allowed}); err == nil {
		t.Fatal("expected path outside allowed roots to be rejected")
	}
	if err := ValidateLocalPathPolicy(other, []string{protected}, nil); err != nil {
		t.Fatalf("expected path with no allowed roots to pass, got %v", err)
	}
}
