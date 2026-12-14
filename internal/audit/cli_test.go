package audit

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestRunCLI_SeedAndVerify(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_audit.db")
	localPath := filepath.Join(tmpDir, "sandbox")

	// Seed records
	err := RunCLI("seed", dbPath, localPath)
	if err != nil {
		t.Fatalf("RunCLI(seed) unexpected error: %v", err)
	}

	// Verify ledger records
	err = RunCLI("verify", dbPath, localPath)
	if err != nil {
		t.Fatalf("RunCLI(verify) unexpected error: %v", err)
	}

	// Invalid action
	err = RunCLI("invalid_action", dbPath, localPath)
	if err == nil {
		t.Fatalf("expected error for invalid action, got nil")
	}
}

func TestRunCLI_VerifyNonexistent(t *testing.T) {
	err := RunCLI("verify", "/nonexistent/path/to/audit.db", "")
	if err == nil {
		t.Fatal("expected error when verifying nonexistent database, got nil")
	}
}

func TestRunCLI_SeedGuards(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_audit.db")

	// First seed should succeed
	err := RunCLI("seed", dbPath, "/tmp/local")
	if err != nil {
		t.Fatalf("first seed failed: %v", err)
	}

	// Second seed without force should be rejected
	err = RunCLI("seed", dbPath, "/tmp/local")
	if err == nil {
		t.Fatal("expected second seed to fail without force, got nil")
	}

	// Seed with force should succeed
	var buf bytes.Buffer
	err = RunCLIWithOutput(&buf, "seed", dbPath, "/tmp/local", true)
	if err != nil {
		t.Fatalf("seed with force failed: %v", err)
	}
}
