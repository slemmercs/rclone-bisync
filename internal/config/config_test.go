package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "test.env")
	content := "TEST_KEY=test_value\n# Comment\nQUOTED_VAL=\"quoted\"\nEMPTY=\n"
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write test env: %v", err)
	}

	if err := LoadEnvFile(envPath); err != nil {
		t.Fatalf("LoadEnvFile failed: %v", err)
	}

	if got := os.Getenv("TEST_KEY"); got != "test_value" {
		t.Errorf("expected test_value, got %s", got)
	}
	if got := os.Getenv("QUOTED_VAL"); got != "quoted" {
		t.Errorf("expected quoted, got %s", got)
	}
}

func TestParseEnvFile(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "parse_test.env")
	content := `# Sample comment
DOUBLE_QUOTES="secret#token#value"
SINGLE_QUOTES='single#token#value'
UNBALANCED="unbalanced
EMPTY_VAL=
NO_EQUALS_LINE
PLAIN=regular_value
`
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write test env: %v", err)
	}

	envMap, err := ParseEnvFile(envPath)
	if err != nil {
		t.Fatalf("ParseEnvFile failed: %v", err)
	}

	if envMap["DOUBLE_QUOTES"] != "secret#token#value" {
		t.Errorf("expected double quotes stripped, got: %s", envMap["DOUBLE_QUOTES"])
	}
	if envMap["SINGLE_QUOTES"] != "single#token#value" {
		t.Errorf("expected single quotes stripped, got: %s", envMap["SINGLE_QUOTES"])
	}
	if envMap["UNBALANCED"] != `"unbalanced` {
		t.Errorf("expected unbalanced quote preserved, got: %s", envMap["UNBALANCED"])
	}
	if envMap["PLAIN"] != "regular_value" {
		t.Errorf("expected plain value, got: %s", envMap["PLAIN"])
	}

	// Missing file should return empty map and nil error
	missingMap, err := ParseEnvFile(filepath.Join(tmpDir, "missing.env"))
	if err != nil || len(missingMap) != 0 {
		t.Errorf("expected empty map for missing file, got map: %v, err: %v", missingMap, err)
	}
}

func TestLoadConfigMissingRCPass(t *testing.T) {
	tmpDir := t.TempDir()
	// Clear RC_PASS from environment
	orig := os.Getenv("RC_PASS")
	os.Unsetenv("RC_PASS")
	defer func() {
		if orig != "" {
			os.Setenv("RC_PASS", orig)
		}
	}()

	_, err := LoadConfig(tmpDir)
	if err == nil {
		t.Fatal("expected error when RC_PASS is missing, got nil")
	}
}

func TestLoadConfigSuccess(t *testing.T) {
	tmpDir := t.TempDir()
	orig := os.Getenv("RC_PASS")
	os.Setenv("RC_PASS", "supersecret")
	defer func() {
		if orig != "" {
			os.Setenv("RC_PASS", orig)
		} else {
			os.Unsetenv("RC_PASS")
		}
	}()

	cfg, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("expected successful config load, got: %v", err)
	}

	if cfg.RCPass != "supersecret" {
		t.Errorf("expected RCPass supersecret, got %s", cfg.RCPass)
	}
	if cfg.LogFile != filepath.Join(tmpDir, "bisync.log") {
		t.Errorf("expected default LogFile bisync.log, got %s", cfg.LogFile)
	}
	if cfg.RCPort != 5572 {
		t.Errorf("expected default port 5572, got %d", cfg.RCPort)
	}
	if len(cfg.RcloneCommonArgs) == 0 {
		t.Errorf("expected non-empty RcloneCommonArgs")
	}
	if cfg.ReviewDir == "" || cfg.ActiveReviewFile == "" || cfg.ReviewBackupsDir == "" {
		t.Errorf("expected review paths initialized, got dir: %s, file: %s, backups: %s", cfg.ReviewDir, cfg.ActiveReviewFile, cfg.ReviewBackupsDir)
	}
	if cfg.ReviewBackupTTLHours != 48.0 {
		t.Errorf("expected default 48.0 review backup TTL hours, got %f", cfg.ReviewBackupTTLHours)
	}
	if cfg.GlobalDefaults.MaxDelete != 50 || !cfg.GlobalDefaults.CanaryValidation || cfg.GlobalDefaults.ConflictResolve != "newer" || !cfg.GlobalDefaults.LockExplorerRemote {
		t.Errorf("expected canonical global defaults, got: %+v", cfg.GlobalDefaults)
	}
}

func TestLoadConfig_GlobalDefaultsExtended(t *testing.T) {
	tmpDir := t.TempDir()
	origPass := os.Getenv("RC_PASS")
	os.Setenv("RC_PASS", "supersecret")
	defer func() {
		if origPass != "" {
			os.Setenv("RC_PASS", origPass)
		} else {
			os.Unsetenv("RC_PASS")
		}
	}()

	t.Setenv("GLOBAL_CUSTOM_FLAGS", "--tpslimit 10 --fast-list")
	t.Setenv("GLOBAL_DEFAULT_LOCAL_PATH", "/home/user/sync")
	t.Setenv("GLOBAL_DEFAULT_REMOTE_PATH", "gdrive:backup")

	cfg, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("expected successful config load, got: %v", err)
	}

	if cfg.GlobalDefaults.CustomFlags != "--tpslimit 10 --fast-list" {
		t.Errorf("expected CustomFlags '--tpslimit 10 --fast-list', got %q", cfg.GlobalDefaults.CustomFlags)
	}
	if cfg.GlobalDefaults.DefaultLocalPath != "/home/user/sync" {
		t.Errorf("expected DefaultLocalPath '/home/user/sync', got %q", cfg.GlobalDefaults.DefaultLocalPath)
	}
	if cfg.GlobalDefaults.DefaultRemotePath != "gdrive:backup" {
		t.Errorf("expected DefaultRemotePath 'gdrive:backup', got %q", cfg.GlobalDefaults.DefaultRemotePath)
	}
}

func TestConfigHelpersAndEnvExpansion(t *testing.T) {
	// Test str2bool
	if !str2bool("yes", false) || !str2bool("1", false) || !str2bool("true", false) {
		t.Fatal("expected true values")
	}
	if str2bool("false", true) || str2bool("0", true) || str2bool("no", true) || str2bool("off", true) {
		t.Fatal("expected false values")
	}
	if str2bool("invalid", true) != true {
		t.Fatal("expected fallback value for invalid string")
	}

	// Test getEnv helpers
	os.Setenv("TEST_INT_KEY", "42")
	os.Setenv("TEST_FLOAT_KEY", "3.14")
	os.Setenv("TEST_BOOL_KEY", "true")
	defer func() {
		os.Unsetenv("TEST_INT_KEY")
		os.Unsetenv("TEST_FLOAT_KEY")
		os.Unsetenv("TEST_BOOL_KEY")
	}()

	if getEnvInt("TEST_INT_KEY", 0) != 42 || getEnvInt("MISSING_INT", 99) != 99 {
		t.Fatal("getEnvInt mismatch")
	}
	if getEnvFloat("TEST_FLOAT_KEY", 0) != 3.14 || getEnvFloat("MISSING_FLOAT", 1.5) != 1.5 {
		t.Fatal("getEnvFloat mismatch")
	}
	if !getEnvBool("TEST_BOOL_KEY", false) || getEnvBool("MISSING_BOOL", true) != true {
		t.Fatal("getEnvBool mismatch")
	}

	// Test splitArgs
	args := splitArgs("  --arg1   --arg2=val   ")
	if len(args) != 2 || args[0] != "--arg1" || args[1] != "--arg2=val" {
		t.Fatalf("unexpected splitArgs result: %v", args)
	}

	// Test FilesToCleanup
	tmpDir := t.TempDir()
	os.Setenv("RC_PASS", "testsecret")
	os.Setenv("LOCAL_PATH", "~/my_gdrive")
	os.Setenv("FILES_TO_CLEANUP", "*.tmp, conflict*")
	defer func() {
		os.Unsetenv("RC_PASS")
		os.Unsetenv("LOCAL_PATH")
		os.Unsetenv("FILES_TO_CLEANUP")
	}()

	cfg, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if len(cfg.FilesToCleanup) != 2 || cfg.FilesToCleanup[0] != "*.tmp" || cfg.FilesToCleanup[1] != "conflict*" {
		t.Fatalf("unexpected FilesToCleanup: %v", cfg.FilesToCleanup)
	}
}
func TestLoadConfig_MCPReadOnly(t *testing.T) {
	tmpDir := t.TempDir()
	os.Setenv("RC_PASS", "testpass")
	defer os.Unsetenv("RC_PASS")

	// 1. Default should be false
	cfg1, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg1.MCPReadOnly {
		t.Errorf("expected MCPReadOnly default false, got true")
	}

	// 2. Set MCP_READ_ONLY=true
	os.Setenv("MCP_READ_ONLY", "true")
	defer os.Unsetenv("MCP_READ_ONLY")

	cfg2, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if !cfg2.MCPReadOnly {
		t.Errorf("expected MCPReadOnly true, got false")
	}
}

func TestLoadConfig_MCPDefaultsAndOverrides(t *testing.T) {
	tmpDir := t.TempDir()
	os.Setenv("RC_PASS", "testpass")
	defer os.Unsetenv("RC_PASS")

	// 1. Defaults
	cfg1, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if !cfg1.MCPEnabled {
		t.Errorf("expected MCPEnabled default true, got false")
	}
	if cfg1.MCPHost != "127.0.0.1" {
		t.Errorf("expected MCPHost default 127.0.0.1, got %s", cfg1.MCPHost)
	}
	if cfg1.MCPPort != 8081 {
		t.Errorf("expected MCPPort default 8081, got %d", cfg1.MCPPort)
	}

	// 2. Overrides via environment
	os.Setenv("MCP_ENABLED", "false")
	os.Setenv("MCP_HOST", "0.0.0.0")
	os.Setenv("MCP_PORT", "9090")
	defer func() {
		os.Unsetenv("MCP_ENABLED")
		os.Unsetenv("MCP_HOST")
		os.Unsetenv("MCP_PORT")
	}()

	cfg2, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg2.MCPEnabled {
		t.Errorf("expected MCPEnabled false, got true")
	}
	if cfg2.MCPHost != "0.0.0.0" {
		t.Errorf("expected MCPHost 0.0.0.0, got %s", cfg2.MCPHost)
	}
	if cfg2.MCPPort != 9090 {
		t.Errorf("expected MCPPort 9090, got %d", cfg2.MCPPort)
	}
}

func TestLoadConfig_LockExplorerRemote(t *testing.T) {
	tmpDir := t.TempDir()
	os.Setenv("RC_PASS", "testpass")
	defer os.Unsetenv("RC_PASS")

	// 1. Defaults to true when unset
	cfg1, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if !cfg1.GlobalDefaults.LockExplorerRemote {
		t.Errorf("expected LockExplorerRemote true by default, got false")
	}

	// 2. Explicitly override to false via env
	os.Setenv("GLOBAL_LOCK_EXPLORER_REMOTE", "false")
	defer os.Unsetenv("GLOBAL_LOCK_EXPLORER_REMOTE")

	cfg2, err := LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg2.GlobalDefaults.LockExplorerRemote {
		t.Errorf("expected LockExplorerRemote false when overridden, got true")
	}
}

func TestFormatEnvValue_QuoteEscaping(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"true", "true"},
		{"false", "false"},
		{"12345", "12345"},
		{`"already_escaped"`, `"already_escaped"`},
		{`"internal "quotes" unescaped"`, `"internal \"quotes\" unescaped"`},
		{`hello\world`, `"hello\\world"`},
	}

	for _, c := range cases {
		got := FormatEnvValue(c.input)
		if got != c.expected {
			t.Errorf("FormatEnvValue(%q) = %q, want %q", c.input, got, c.expected)
		}
	}
}

func TestMigrateEnvFile_SymlinkPreservation(t *testing.T) {
	tmpDir := t.TempDir()
	realDeployed := filepath.Join(tmpDir, "real_deployed.env")
	symlinkDeployed := filepath.Join(tmpDir, "symlink_deployed.env")
	templatePath := filepath.Join(tmpDir, "template.env")

	_ = os.WriteFile(realDeployed, []byte("EXISTING_KEY=1\n"), 0600)
	_ = os.WriteFile(templatePath, []byte("EXISTING_KEY=1\nNEW_KEY=2\n"), 0600)

	if err := os.Symlink(realDeployed, symlinkDeployed); err != nil {
		t.Fatalf("failed to create symlink: %v", err)
	}

	res, err := MigrateEnvFile(symlinkDeployed, templatePath, false)
	if err != nil {
		t.Fatalf("MigrateEnvFile failed on symlink: %v", err)
	}
	if res.AddedCount != 1 {
		t.Errorf("expected 1 added key, got %d", res.AddedCount)
	}

	// Verify symlink is still a symlink pointing to realDeployed
	fi, err := os.Lstat(symlinkDeployed)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to remain a symlink", symlinkDeployed)
	}

	// Verify realDeployed was updated with the new key
	content, err := os.ReadFile(realDeployed)
	if err != nil || !strings.Contains(string(content), "NEW_KEY=2") {
		t.Fatalf("expected realDeployed to contain NEW_KEY=2, got: %s", string(content))
	}
}

func TestMigrateEnvFile_ConcurrentLocking(t *testing.T) {
	tmpDir := t.TempDir()
	deployedPath := filepath.Join(tmpDir, "concurrent_deployed.env")
	templatePath := filepath.Join(tmpDir, "concurrent_template.env")

	_ = os.WriteFile(deployedPath, []byte("BASE_KEY=initial\n"), 0600)
	_ = os.WriteFile(templatePath, []byte("BASE_KEY=initial\nCONCURRENT_NEW=added\n"), 0600)

	var wg sync.WaitGroup
	errCount := 0
	var mu sync.Mutex

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := MigrateEnvFile(deployedPath, templatePath, false)
			if err != nil {
				mu.Lock()
				errCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if errCount > 0 {
		t.Fatalf("expected 0 errors during concurrent migrations, got %d", errCount)
	}

	content, err := os.ReadFile(deployedPath)
	if err != nil {
		t.Fatalf("failed to read migrated file: %v", err)
	}
	if !strings.Contains(string(content), "CONCURRENT_NEW=added") {
		t.Errorf("expected CONCURRENT_NEW=added in migrated file, got: %s", string(content))
	}
}
