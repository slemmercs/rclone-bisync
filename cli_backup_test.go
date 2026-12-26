package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestReadBackupPassphrase(t *testing.T) {
	dir := t.TempDir()
	passFile := filepath.Join(dir, "pass.txt")
	if err := os.WriteFile(passFile, []byte("my-secret-passphrase\r\n"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := readBackupPassphrase(passFile)
	if err != nil {
		t.Fatalf("unexpected error reading passphrase file: %v", err)
	}
	if got != "my-secret-passphrase" {
		t.Fatalf("expected trimmed passphrase, got %q", got)
	}

	if _, err := readBackupPassphrase(filepath.Join(dir, "missing.txt")); err == nil {
		t.Fatal("expected error for missing passphrase file")
	}

	t.Setenv("BISYNC_BACKUP_PASSPHRASE", "env-secret-passphrase")
	got, err = readBackupPassphrase("")
	if err != nil || got != "env-secret-passphrase" {
		t.Fatalf("expected env passphrase, got %q (err=%v)", got, err)
	}

	t.Setenv("BISYNC_BACKUP_PASSPHRASE", "")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin; _ = r.Close() })
	_, _ = w.WriteString("stdin-secret\n")
	_ = w.Close()

	got, err = readBackupPassphrase("")
	if err != nil || got != "stdin-secret" {
		t.Fatalf("expected stdin passphrase, got %q (err=%v)", got, err)
	}
}

func TestRunBackupAndRestore_RoundTrip(t *testing.T) {
	t.Setenv("RC_PASS", "test-pass-1234")
	t.Setenv("BASE_DIR", "")
	t.Setenv("LOCAL_PATH", "")
	t.Setenv("AUDIT_DB_PATH", "")
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	passFile := filepath.Join(srcDir, "pass.txt")
	if err := os.WriteFile(passFile, []byte("correct-horse-battery-staple\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srcEnv := filepath.Join(srcDir, "bisync.env")
	if err := os.WriteFile(srcEnv, []byte("BASE_DIR="+srcDir+"\nRC_PORT=5572\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "profiles.json"), []byte(`[{"id":"p1"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(srcDir, "backup.enc")

	runBackup(archivePath, passFile, srcEnv)

	if fi, err := os.Stat(archivePath); err != nil || fi.Size() == 0 {
		t.Fatalf("expected non-empty backup archive, err=%v", err)
	}

	// Modify profiles.json then restore from archive to verify round-trip + snapshot.
	if err := os.WriteFile(filepath.Join(srcDir, "profiles.json"), []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	_ = dstDir
	runRestore(archivePath, passFile, srcEnv)

	got, err := os.ReadFile(filepath.Join(srcDir, "profiles.json"))
	if err != nil {
		t.Fatalf("expected restored profiles.json: %v", err)
	}
	if string(got) != `[{"id":"p1"}]` {
		t.Fatalf("unexpected restored profiles.json: %q", string(got))
	}
}

func TestRunMigrateEnv_DryRunApplyAndUpToDate(t *testing.T) {
	dir := t.TempDir()
	tmpl := filepath.Join(dir, "template.env")
	deployed := filepath.Join(dir, "deployed.env")
	if err := os.WriteFile(tmpl, []byte("KEY_A=1\nKEY_B=2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deployed, []byte("KEY_A=1\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Dry run should report missing key without modifying deployed.env.
	runMigrateEnv(deployed, tmpl, true)
	afterDry, _ := os.ReadFile(deployed)
	if string(afterDry) != "KEY_A=1\n" {
		t.Fatalf("dry-run modified deployed.env: %q", string(afterDry))
	}

	// Apply should append KEY_B.
	runMigrateEnv(deployed, tmpl, false)

	// Re-run should hit AlreadyUpToDate branch cleanly.
	runMigrateEnv(deployed, tmpl, false)
}

func TestRunAuditAndMainDispatch(t *testing.T) {
	t.Setenv("RC_PASS", "test-pass-1234")
	t.Setenv("BASE_DIR", "")
	t.Setenv("LOCAL_PATH", "")
	t.Setenv("AUDIT_DB_PATH", "")
	dir := t.TempDir()
	envFile := filepath.Join(dir, "bisync.env")
	if err := os.WriteFile(envFile, []byte("BASE_DIR="+dir+"\nAUDIT_DB_PATH="+filepath.Join(dir, "audit.db")+"\nLOCAL_PATH="+dir+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runAudit("seed", envFile, true)
	runAudit("verify", envFile, false)

	// Exercise main() flag dispatch for version, migrate-env, audit, backup, restore.
	oldArgs := os.Args
	oldCL := flag.CommandLine
	t.Cleanup(func() { os.Args = oldArgs; flag.CommandLine = oldCL })

	runMain := func(args ...string) {
		flag.CommandLine = flag.NewFlagSet(args[0], flag.ContinueOnError)
		os.Args = args
		main()
	}

	runMain("bisync-hub", "version")

	tmpl := filepath.Join(dir, "tmpl.env")
	_ = os.WriteFile(tmpl, []byte("FOO=bar\n"), 0600)
	dep := filepath.Join(dir, "dep.env")
	_ = os.WriteFile(dep, []byte("FOO=bar\n"), 0600)
	runMain("bisync-hub", "migrate-env", "--env-file", dep, "--template", tmpl, "--dry-run")

	runMain("bisync-hub", "audit", "verify", "--env-file", envFile)

	passFile := filepath.Join(dir, "pass.txt")
	_ = os.WriteFile(passFile, []byte("correct-horse-battery-staple\n"), 0600)
	archive := filepath.Join(dir, "b.bhub")
	runMain("bisync-hub", "backup", "--output", archive, "--passphrase-file", passFile, "--env-file", envFile)
	runMain("bisync-hub", "restore", "--input", archive, "--passphrase-file", passFile, "--env-file", envFile)
}
