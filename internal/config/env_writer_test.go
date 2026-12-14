package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatEnvValue(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"true", "true"},
		{"false", "false"},
		{"1200", "1200"},
		{"1.5", "1.5"},
		{"size,modtime", `"size,modtime"`},
		{`hello "world"`, `"hello \"world\""`},
		{`"already quoted"`, `"already quoted"`},
		{"--tpslimit 10", `"--tpslimit 10"`},
	}

	for _, c := range cases {
		got := FormatEnvValue(c.input)
		if got != c.expected {
			t.Errorf("FormatEnvValue(%q) = %q; want %q", c.input, got, c.expected)
		}
	}
}

func TestUpdateEnvKeys_ModifyAndAppend(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "bisync.env")

	initialContent := `# Sample header
LOCAL_PATH=~/old_path
JOB_TIMEOUT_SECONDS=1800
# Comment here
DEBUG_MODE=false
`
	if err := os.WriteFile(envPath, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write initial file: %v", err)
	}

	updates := map[string]string{
		"LOCAL_PATH":          "~/new_path",
		"JOB_TIMEOUT_SECONDS": "3600",
		"GLOBAL_MAX_DELETE":   "30",
	}

	if err := UpdateEnvKeys(envPath, updates); err != nil {
		t.Fatalf("UpdateEnvKeys failed: %v", err)
	}

	parsed, err := ParseEnvFile(envPath)
	if err != nil {
		t.Fatalf("ParseEnvFile failed: %v", err)
	}

	if parsed["LOCAL_PATH"] != "~/new_path" {
		t.Errorf("LOCAL_PATH = %q; want ~/new_path", parsed["LOCAL_PATH"])
	}
	if parsed["JOB_TIMEOUT_SECONDS"] != "3600" {
		t.Errorf("JOB_TIMEOUT_SECONDS = %q; want 3600", parsed["JOB_TIMEOUT_SECONDS"])
	}
	if parsed["DEBUG_MODE"] != "false" {
		t.Errorf("DEBUG_MODE = %q; want false", parsed["DEBUG_MODE"])
	}
	if parsed["GLOBAL_MAX_DELETE"] != "30" {
		t.Errorf("GLOBAL_MAX_DELETE = %q; want 30", parsed["GLOBAL_MAX_DELETE"])
	}

	// Verify comments are preserved
	content, _ := os.ReadFile(envPath)
	if !strings.Contains(string(content), "# Comment here") {
		t.Errorf("expected comment '# Comment here' to be preserved in file content: %s", string(content))
	}
}

func TestUpdateEnvKeys_CreateNew(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "new.env")

	updates := map[string]string{
		"JOB_TIMEOUT_SECONDS": "2400",
		"DEBUG_MODE":          "true",
	}

	if err := UpdateEnvKeys(envPath, updates); err != nil {
		t.Fatalf("UpdateEnvKeys on new file failed: %v", err)
	}

	parsed, err := ParseEnvFile(envPath)
	if err != nil {
		t.Fatalf("ParseEnvFile failed: %v", err)
	}

	if parsed["JOB_TIMEOUT_SECONDS"] != "2400" {
		t.Errorf("JOB_TIMEOUT_SECONDS = %q; want 2400", parsed["JOB_TIMEOUT_SECONDS"])
	}
	if parsed["DEBUG_MODE"] != "true" {
		t.Errorf("DEBUG_MODE = %q; want true", parsed["DEBUG_MODE"])
	}
}

func TestEnvRoundTripProperty(t *testing.T) {
	testValues := []string{
		"simple",
		"true",
		"false",
		"123",
		"45.67",
		`hello "world"`,
		`backslash \ and "quotes"`,
		"value with spaces and = sign",
		"value with # comment sign",
		"multiple \\ backslashes \\\\\\",
	}

	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "roundtrip.env")

	updates := make(map[string]string)
	for i, val := range testValues {
		key := fmt.Sprintf("KEY_%d", i)
		updates[key] = val
	}

	if err := UpdateEnvKeys(envPath, updates); err != nil {
		t.Fatalf("UpdateEnvKeys failed: %v", err)
	}

	parsed, err := ParseEnvFile(envPath)
	if err != nil {
		t.Fatalf("ParseEnvFile failed: %v", err)
	}

	for i, val := range testValues {
		key := fmt.Sprintf("KEY_%d", i)
		got := parsed[key]
		if got != val {
			t.Errorf("roundtrip mismatch for %s: got %q, want %q", key, got, val)
		}
	}
}

func TestEnvValidation_Rejection(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "invalid.env")

	// Invalid key
	err := UpdateEnvKeys(envPath, map[string]string{"INVALID-KEY": "val"})
	if err == nil {
		t.Error("expected error for hyphen in key")
	}

	// Newline injection attempt
	err = UpdateEnvKeys(envPath, map[string]string{"VALID_KEY": "val\nINJECTED_KEY=bad"})
	if err == nil {
		t.Error("expected error for newline in value")
	}

	// Null byte injection attempt
	err = UpdateEnvKeys(envPath, map[string]string{"VALID_KEY": "val\x00bad"})
	if err == nil {
		t.Error("expected error for null byte in value")
	}
}

func TestEnvSymlinkPreservation(t *testing.T) {
	tmpDir := t.TempDir()
	realFile := filepath.Join(tmpDir, "real.env")
	symlinkFile := filepath.Join(tmpDir, "symlink.env")

	if err := os.WriteFile(realFile, []byte("INIT=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realFile, symlinkFile); err != nil {
		t.Fatal(err)
	}

	if err := UpdateEnvKeys(symlinkFile, map[string]string{"UPDATED": "yes"}); err != nil {
		t.Fatalf("UpdateEnvKeys through symlink failed: %v", err)
	}

	// Verify symlink still exists
	fi, err := os.Lstat(symlinkFile)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Error("expected symlink to be preserved")
	}

	// Verify real file was updated
	parsed, err := ParseEnvFile(realFile)
	if err != nil {
		t.Fatal(err)
	}
	if parsed["UPDATED"] != "yes" {
		t.Errorf("expected UPDATED=yes in real file, got %q", parsed["UPDATED"])
	}
}
