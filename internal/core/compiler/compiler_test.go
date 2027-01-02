package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileBasicParameters(t *testing.T) {
	args := []string{
		"--check-first",
		"--track-renames",
		"--remove-empty-dirs",
		"--resilient",
		"--fast-list",
		"--buffer-size", "64M",
		"--retries", "5",
		"--tpslimit", "10",
	}

	payload, err := CompileBisyncPayload(args, "/tmp/test_local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if payload["path1"] != "gdrive:" {
		t.Fatalf("expected gdrive:, got %v", payload["path1"])
	}
	if payload["checkFirst"] != true {
		t.Fatalf("expected checkFirst true")
	}
	cfg, ok := payload["_config"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing _config in payload")
	}
	if cfg["BufferSize"] != "64M" || cfg["Retries"] != 5 {
		t.Fatalf("invalid config options: %v", cfg)
	}
}

func TestCanaryGuard(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "canary_test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	args := []string{"--check-access"}
	// Should fail when missing
	_, err = CompileBisyncPayload(args, tmpDir, "gdrive:", false, false, false)
	if err == nil {
		t.Fatalf("expected error for missing canary")
	}

	// Create canary
	canaryPath := filepath.Join(tmpDir, "RCLONE_TEST")
	_ = os.WriteFile(canaryPath, []byte("canary"), 0644)

	payload, err := CompileBisyncPayload(args, tmpDir, "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error with canary present: %v", err)
	}
	if payload["checkAccess"] != true {
		t.Fatalf("expected checkAccess true")
	}
}

func TestCompileAdvancedParameters(t *testing.T) {
	args := []string{
		"--use-json-log",
		"--color", "NEVER",
		"--drive-skip-gdocs",
		"--drive-use-trash",
		"--drive-export-formats", "docx,xlsx",
		"--conflict-resolve", "newer",
		"--conflict-loser", "num",
		"--tpslimit", "15.5",
		"--tpslimit-burst", "20",
		"--recover",
	}

	payload, err := CompileBisyncPayload(args, "/tmp/local", "gdrive:", true, true, true)
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}

	if payload["resync"] != true || payload["force"] != true || payload["dryRun"] != true {
		t.Fatalf("expected flags to be true: %v", payload)
	}

	// Path1 should have backend options appended
	path1, ok := payload["path1"].(string)
	if !ok || path1 == "gdrive:" {
		t.Fatalf("expected backend options attached to path1, got: %v", path1)
	}

	cfg, ok := payload["_config"].(map[string]interface{})
	if !ok {
		t.Fatal("missing _config in payload")
	}
	if cfg["TPSLimit"] != 15.5 || cfg["TPSLimitBurst"] != 20 {
		t.Fatalf("expected TPSLimit 15.5 and TPSLimitBurst 20, got: %v", cfg)
	}
}
func TestCompileTier1ProviderOptions(t *testing.T) {
	// Test OneDrive with subpath
	oneDriveArgs := []string{
		"--onedrive-no-versions",
		"--onedrive-chunk-size", "10M",
	}
	payloadOD, err := CompileBisyncPayload(oneDriveArgs, "/tmp/local", "onedrive:Documents/Work", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling OneDrive: %v", err)
	}
	pathOD, _ := payloadOD["path1"].(string)
	if !strings.HasPrefix(pathOD, "onedrive,") || !strings.HasSuffix(pathOD, ":Documents/Work") {
		t.Fatalf("expected backend options on onedrive path, got: %s", pathOD)
	}
	if !strings.Contains(pathOD, "no_versions=true") || !strings.Contains(pathOD, "chunk_size=10M") {
		t.Fatalf("missing onedrive options in path1: %s", pathOD)
	}

	// Test S3
	s3Args := []string{
		"--s3-chunk-size", "16M",
		"--s3-storage-class", "STANDARD_IA",
	}
	payloadS3, err := CompileBisyncPayload(s3Args, "/tmp/local", "mys3:backup", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling S3: %v", err)
	}
	pathS3, _ := payloadS3["path1"].(string)
	if !strings.Contains(pathS3, "storage_class=STANDARD_IA") || !strings.Contains(pathS3, "chunk_size=16M") {
		t.Fatalf("missing s3 options in path1: %s", pathS3)
	}

	// Test Dropbox
	dbArgs := []string{
		"--dropbox-chunk-size", "48M",
	}
	payloadDB, err := CompileBisyncPayload(dbArgs, "/tmp/local", "dropbox:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling Dropbox: %v", err)
	}
	pathDB, _ := payloadDB["path1"].(string)
	if pathDB != "dropbox,chunk_size=48M:" {
		t.Fatalf("expected dropbox,chunk_size=48M:, got: %s", pathDB)
	}

	// Test Google Drive with explicit false and shared-with-me
	driveArgs := []string{
		"--drive-use-trash=false",
		"--drive-shared-with-me",
		"--drive-skip-gdocs",
	}
	payloadDrive, err := CompileBisyncPayload(driveArgs, "/tmp/local", "gdrive:backup", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling Google Drive: %v", err)
	}
	pathDrive, _ := payloadDrive["path1"].(string)
	if !strings.Contains(pathDrive, "use_trash=false") || !strings.Contains(pathDrive, "shared_with_me=true") || !strings.Contains(pathDrive, "skip_gdocs=true") {
		t.Fatalf("missing drive options in path1: %s", pathDrive)
	}
}

func TestCompileExcludeRules(t *testing.T) {
	args := []string{
		"--exclude", ".git/**",
		"--fast-list",
		"--exclude", "*.tmp",
		"--exclude", ".DS_Store",
	}

	payload, err := CompileBisyncPayload(args, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}

	filterMap, ok := payload["_filter"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected _filter map in payload, got: %v", payload["_filter"])
	}

	rules, ok := filterMap["ExcludeRule"].([]string)
	if !ok {
		t.Fatalf("expected []string ExcludeRule, got: %T", filterMap["ExcludeRule"])
	}

	if len(rules) != 3 {
		t.Fatalf("expected 3 exclude rules, got %d: %v", len(rules), rules)
	}
	if rules[0] != ".git/**" || rules[1] != "*.tmp" || rules[2] != ".DS_Store" {
		t.Fatalf("unexpected rules content: %v", rules)
	}
}
func TestCompileExcludeRules_EqualSyntaxAndMissingValue(t *testing.T) {
	// Test --exclude=pattern syntax
	args := []string{
		"--exclude=node_modules/**",
		"--exclude=.git/**",
		"--fast-list",
	}

	payload, err := CompileBisyncPayload(args, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	filterMap := payload["_filter"].(map[string]interface{})
	rules := filterMap["ExcludeRule"].([]string)
	if len(rules) != 2 || rules[0] != "node_modules/**" || rules[1] != ".git/**" {
		t.Fatalf("unexpected rules: %v", rules)
	}

	// Test missing value for value-taking flag should not silently swallow next flag
	argsMissing := []string{
		"--exclude",
		"--dry-run",
	}
	res, _ := CompileFlagsToParams(argsMissing)
	if len(res.Errors) == 0 {
		t.Fatal("expected error for missing --exclude value, got none")
	}

	// Test missing value for other value-taking flags (e.g. --tpslimit)
	argsMissingVal := []string{
		"--tpslimit",
		"--dry-run",
	}
	resVal, _ := CompileFlagsToParams(argsMissingVal)
	if len(resVal.Errors) == 0 {
		t.Fatal("expected error for missing --tpslimit value, got none")
	}
}

func TestCompileVerboseFlags(t *testing.T) {
	// Test --verbose
	args1 := []string{"--verbose"}
	payload1, err := CompileBisyncPayload(args1, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling --verbose: %v", err)
	}
	cfg1, ok := payload1["_config"].(map[string]interface{})
	if !ok || cfg1["Verbose"] != 1 {
		t.Fatalf("expected Verbose: 1 in _config, got: %v", cfg1)
	}

	// Test -v
	args2 := []string{"-v"}
	payload2, err := CompileBisyncPayload(args2, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling -v: %v", err)
	}
	cfg2, ok := payload2["_config"].(map[string]interface{})
	if !ok || cfg2["Verbose"] != 1 {
		t.Fatalf("expected Verbose: 1 in _config, got: %v", cfg2)
	}
}

func TestCompileFlagsToParams_StrictBoolAndEmptyValues(t *testing.T) {
	// 1. Invalid boolean values should fail validation
	invalidBoolArgs := []string{"--dry-run=invalid_bool", "--resync=notabool"}
	res, err := CompileFlagsToParams(invalidBoolArgs)
	if err == nil {
		t.Fatal("expected error for invalid boolean flag values")
	}
	if len(res.Errors) < 2 {
		t.Fatalf("expected at least 2 error messages, got: %v", res.Errors)
	}

	// 2. Empty flag values should fail validation
	emptyValArgs := []string{"--compare=", "--filters-file=", "--exclude", "", "--exclude", "   "}
	resEmpty, errEmpty := CompileFlagsToParams(emptyValArgs)
	if errEmpty == nil {
		t.Fatal("expected error for empty flag values")
	}
	if len(resEmpty.Errors) < 4 {
		t.Fatalf("expected at least 4 errors for empty flag values, got %d: %v", len(resEmpty.Errors), resEmpty.Errors)
	}
}

func TestCanaryGuard_NonRegularFile(t *testing.T) {
	tmpDir := t.TempDir()
	canaryPath := filepath.Join(tmpDir, "RCLONE_TEST")

	// Create RCLONE_TEST as a directory instead of a regular file
	if err := os.Mkdir(canaryPath, 0755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}

	args := []string{"--check-access"}
	_, err := CompileBisyncPayload(args, tmpDir, "gdrive:", false, false, false)
	if err == nil {
		t.Fatal("expected canary guard to reject directory canary")
	}
	if !strings.Contains(err.Error(), "must be a regular file") {
		t.Fatalf("expected 'must be a regular file' error, got: %v", err)
	}
}

func TestCompileBisyncParams_MaxDelete(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected int
	}{
		{"percent space", []string{"--max-delete", "5%"}, 5},
		{"percent equal", []string{"--max-delete=15%"}, 15},
		{"count space", []string{"--max-delete", "50"}, 50},
		{"count equal", []string{"--max-delete=0"}, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := CompileBisyncPayload(tc.args, "/tmp/local", "gdrive:", false, false, false)
			if err != nil {
				t.Fatalf("unexpected compile error: %v", err)
			}
			maxDel, ok := payload["maxDelete"].(int)
			if !ok {
				t.Fatalf("expected int maxDelete in payload, got %T (%v)", payload["maxDelete"], payload["maxDelete"])
			}
			if maxDel != tc.expected {
				t.Fatalf("expected maxDelete %d, got %d", tc.expected, maxDel)
			}
			cfg, ok := payload["_config"].(map[string]any)
			if !ok {
				t.Fatalf("expected _config map in payload, got %T", payload["_config"])
			}
			cfgMaxDel, ok := cfg["MaxDelete"].(int)
			if !ok || cfgMaxDel != tc.expected {
				t.Fatalf("expected _config.MaxDelete %d, got %v", tc.expected, cfg["MaxDelete"])
			}
		})
	}
}

func TestCompileBisyncParams_TrackRenamesAndStrategy(t *testing.T) {
	// Test --track-renames and --track-renames-strategy space-separated
	args1 := []string{
		"--track-renames",
		"--track-renames-strategy", "modtime,leaf",
	}
	payload1, err := CompileBisyncPayload(args1, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cfg1, ok := payload1["_config"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing _config in payload")
	}
	if cfg1["TrackRenames"] != true {
		t.Fatalf("expected TrackRenames: true in _config, got: %v", cfg1["TrackRenames"])
	}
	if cfg1["TrackRenamesStrategy"] != "modtime,leaf" {
		t.Fatalf("expected TrackRenamesStrategy: 'modtime,leaf' in _config, got: %v", cfg1["TrackRenamesStrategy"])
	}

	// Test --track-renames=false and --track-renames-strategy=hash
	args2 := []string{
		"--track-renames=false",
		"--track-renames-strategy=hash",
	}
	payload2, err := CompileBisyncPayload(args2, "/tmp/local", "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cfg2, ok := payload2["_config"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing _config in payload")
	}
	if cfg2["TrackRenames"] != false {
		t.Fatalf("expected TrackRenames: false in _config, got: %v", cfg2["TrackRenames"])
	}
	if cfg2["TrackRenamesStrategy"] != "hash" {
		t.Fatalf("expected TrackRenamesStrategy: 'hash' in _config, got: %v", cfg2["TrackRenamesStrategy"])
	}
}

func TestCompileFlagsToParams(t *testing.T) {
	// 1. Valid flags compilation
	args := []string{
		"--max-delete", "15%",
		"--track-renames",
		"--track-renames-strategy=modtime",
		"--check-access",
		"--dry-run",
		"--exclude", "*.bak",
		"--exclude", "*.tmp",
		"--buffer-size", "32M",
		"--retries", "3",
		"--tpslimit", "12.5",
		"--unknown-custom-flag", "value",
	}

	res, err := CompileFlagsToParams(args)
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected result to be valid, got errors: %v", res.Errors)
	}
	if res.Params["maxDelete"] != 15 {
		t.Errorf("expected maxDelete 15, got %v", res.Params["maxDelete"])
	}
	if res.Params["dryRun"] != true {
		t.Errorf("expected dryRun true, got %v", res.Params["dryRun"])
	}
	if res.Config["MaxDelete"] != 15 {
		t.Errorf("expected config MaxDelete 15, got %v", res.Config["MaxDelete"])
	}
	if res.Config["TrackRenames"] != true {
		t.Errorf("expected config TrackRenames true, got %v", res.Config["TrackRenames"])
	}
	if res.Config["Retries"] != 3 {
		t.Errorf("expected config Retries 3, got %v", res.Config["Retries"])
	}
	if res.Config["TPSLimit"] != 12.5 {
		t.Errorf("expected config TPSLimit 12.5, got %v", res.Config["TPSLimit"])
	}
	if len(res.UnrecognizedFlags) != 1 || res.UnrecognizedFlags[0] != "--unknown-custom-flag" {
		t.Errorf("expected unrecognized flags [--unknown-custom-flag], got %v", res.UnrecognizedFlags)
	}
	rules, ok := res.Filter["ExcludeRule"].([]string)
	if !ok || len(rules) != 2 {
		t.Fatalf("expected 2 exclude rules, got %v", res.Filter)
	}

	// 2. Invalid integer/float reporting
	invalidArgs := []string{
		"--max-delete", "invalid%",
		"--retries", "notanint",
		"--tpslimit", "notafloat",
	}
	resInv, errInv := CompileFlagsToParams(invalidArgs)
	if errInv == nil {
		t.Fatal("expected error for invalid flags")
	}
	if resInv.Valid {
		t.Fatal("expected valid=false for invalid flags")
	}
	if len(resInv.Errors) != 3 {
		t.Fatalf("expected 3 errors, got %d: %v", len(resInv.Errors), resInv.Errors)
	}
}

func TestCompileBisyncPayload_FailClosed(t *testing.T) {
	// Unrecognized flag should fail closed in CompileBisyncPayload
	args := []string{"--track-renames", "--unknown-dangerous-flag"}
	_, err := CompileBisyncPayload(args, "/tmp/local", "gdrive:", false, false, false)
	if err == nil {
		t.Fatal("expected error for unrecognized flag, got nil")
	}
	if !strings.Contains(err.Error(), "unrecognized flag(s) rejected") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Disallowed flag should fail closed
	disallowedArgs := []string{"--track-renames", "--rc-pass", "secret"}
	_, err = CompileBisyncPayload(disallowedArgs, "/tmp/local", "gdrive:", false, false, false)
	if err == nil {
		t.Fatal("expected error for disallowed flag, got nil")
	}
	if !strings.Contains(err.Error(), "disallowed flag --rc-pass") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestCompileBisyncPayload_OneDriveDeltaAndCommonFlags(t *testing.T) {
	args := []string{
		"--onedrive-delta",
		"--checkers", "16",
		"--transfers", "8",
		"--bwlimit", "20M",
		"--checksum",
		"--slow-hash",
	}

	payload, err := CompileBisyncPayload(args, "/tmp/local", "onedrive:Documents", false, false, false)
	if err != nil {
		t.Fatalf("unexpected error compiling flags: %v", err)
	}

	// Verify onedrive-delta attached as backend option to path1
	p1, ok := payload["path1"].(string)
	if !ok || !strings.Contains(p1, "delta=true") {
		t.Errorf("expected delta=true in path1, got: %v", payload["path1"])
	}

	// Verify slow-hash in params
	if sh, ok := payload["slowHash"].(bool); !ok || !sh {
		t.Errorf("expected slowHash=true in payload, got %v", payload["slowHash"])
	}

	// Verify config options
	cfg, ok := payload["_config"].(map[string]any)
	if !ok {
		t.Fatalf("expected _config map in payload, got %T", payload["_config"])
	}
	if cfg["Checkers"] != 16 {
		t.Errorf("expected Checkers 16, got %v", cfg["Checkers"])
	}
	if cfg["Transfers"] != 8 {
		t.Errorf("expected Transfers 8, got %v", cfg["Transfers"])
	}
	if cfg["BwLimit"] != "20M" {
		t.Errorf("expected BwLimit 20M, got %v", cfg["BwLimit"])
	}
	if cfg["CheckSum"] != true {
		t.Errorf("expected CheckSum true, got %v", cfg["CheckSum"])
	}
}

func TestCompileFlagsToParams_BackendStrInjectionRejection(t *testing.T) {
	// Values containing quotes, colons, or control characters must be rejected
	maliciousCases := [][]string{
		{"--onedrive-chunk-size", "10M\"escape"},
		{"--onedrive-chunk-size", "10M:bad"},
		{"--onedrive-chunk-size", "10M\nother_opt=1"},
		{"--onedrive-chunk-size", "10M\rother_opt=1"},
		{"--onedrive-chunk-size", "10M,val\\"},
		{"--onedrive-chunk-size", "10M\tinjection"},
		{"--s3-storage-class", "STANDARD:INJECT"},
		{"--s3-storage-class", "STANDARD\""},
		{"--s3-storage-class", "STANDARD\x1fbad"},
	}

	for _, args := range maliciousCases {
		res, err := CompileFlagsToParams(args)
		if err == nil || res.Valid {
			t.Errorf("expected CompileFlagsToParams to reject malicious backend option %v, got valid: %v", args, res.Valid)
		}
		foundIllegal := false
		for _, e := range res.Errors {
			if strings.Contains(e, "illegal characters") {
				foundIllegal = true
				break
			}
		}
		if !foundIllegal {
			t.Errorf("expected 'illegal characters' in errors for %v, got: %v", args, res.Errors)
		}
	}
}

func TestCompileBisyncPayload_FiltersFileTraversalRejection(t *testing.T) {
	tmpDir := t.TempDir()
	args := []string{"--filters-file", "../../etc/filters.txt"}
	_, err := CompileBisyncPayload(args, tmpDir, "gdrive:", false, false, false)
	if err == nil {
		t.Fatal("expected CompileBisyncPayload to reject filters-file path traversal, got nil")
	}
	if !strings.Contains(err.Error(), "path traversal forbidden") {
		t.Fatalf("expected 'path traversal forbidden' error, got: %v", err)
	}
}

func TestCompileCopyPayload(t *testing.T) {
	t.Run("compiles srcFs dstFs filter config and backend options", func(t *testing.T) {
		args := []string{
			"--exclude", "*.tmp",
			"--create-empty-src-dirs",
			"--onedrive-delta",
			"--transfers", "4",
			"--bwlimit", "10M",
			"--conflict-resolve", "newer", // bisync-only, must not leak into copy payload
		}

		payload, err := CompileCopyPayload(args, "/tmp/photos", "onedrive:Backups/Photos", true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if payload["srcFs"] != "/tmp/photos" {
			t.Fatalf("expected srcFs '/tmp/photos', got %v", payload["srcFs"])
		}
		if dst, ok := payload["dstFs"].(string); !ok || !strings.Contains(dst, "delta=true") || !strings.HasSuffix(dst, ":Backups/Photos") {
			t.Fatalf("expected dstFs with delta=true option, got %v", payload["dstFs"])
		}
		if payload["createEmptySrcDirs"] != true {
			t.Fatalf("expected createEmptySrcDirs=true, got %v", payload["createEmptySrcDirs"])
		}
		if _, leaked := payload["conflictResolve"]; leaked {
			t.Fatalf("expected bisync-only conflictResolve not to leak into copy payload: %+v", payload)
		}
		filter, ok := payload["_filter"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected _filter map, got %T", payload["_filter"])
		}
		rules, ok := filter["ExcludeRule"].([]string)
		if !ok || len(rules) != 1 || rules[0] != "*.tmp" {
			t.Fatalf("expected ExcludeRule [*.tmp], got %v", filter["ExcludeRule"])
		}
		cfg, ok := payload["_config"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected _config map, got %T", payload["_config"])
		}
		if cfg["DryRun"] != true || cfg["Transfers"] != 4 || cfg["BwLimit"] != "10M" {
			t.Fatalf("unexpected _config: %+v", cfg)
		}
	})

	t.Run("fails closed on unrecognized or delete flags", func(t *testing.T) {
		for _, args := range [][]string{{"--delete-excluded"}, {"--unknown-flag"}} {
			if _, err := CompileCopyPayload(args, "/tmp/src", "b2:dst", false); err == nil {
				t.Fatalf("expected error for %v, got nil", args)
			}
		}
	})

	t.Run("rejects filters-file path traversal", func(t *testing.T) {
		_, err := CompileCopyPayload([]string{"--filters-file", "../../etc/passwd"}, "/tmp/src", "b2:dst", false)
		if err == nil || !strings.Contains(err.Error(), "path traversal forbidden") {
			t.Fatalf("expected path traversal error, got: %v", err)
		}
	})
}

func TestCompileBisyncPayload_StripsTrackRenamesOnResync(t *testing.T) {
	// Arrange
	tmpDir := t.TempDir()
	args := []string{"--track-renames", "--track-renames-strategy", "modtime,leaf", "--fast-list"}

	// Act: normal sync keeps TrackRenames and TrackRenamesStrategy
	syncPayload, err := CompileBisyncPayload(args, tmpDir, "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected sync compile error: %v", err)
	}
	syncCfg, _ := syncPayload["_config"].(map[string]interface{})
	if syncCfg["TrackRenames"] != true || syncCfg["TrackRenamesStrategy"] != "modtime,leaf" {
		t.Fatalf("expected TrackRenames flags preserved on normal sync, got _config=%v", syncCfg)
	}

	// Act: resyncAttempt=true strips TrackRenames flags (#251)
	resyncPayload, err := CompileBisyncPayload(args, tmpDir, "gdrive:", true, false, false)
	if err != nil {
		t.Fatalf("unexpected resync compile error: %v", err)
	}
	resyncCfg, _ := resyncPayload["_config"].(map[string]interface{})
	if _, exists := resyncCfg["TrackRenames"]; exists {
		t.Fatalf("expected TrackRenames stripped during resync, got _config=%v", resyncCfg)
	}
	if _, exists := resyncCfg["TrackRenamesStrategy"]; exists {
		t.Fatalf("expected TrackRenamesStrategy stripped during resync, got _config=%v", resyncCfg)
	}
	if resyncCfg["UseListR"] != true {
		t.Fatalf("expected unrelated config flag UseListR preserved, got _config=%v", resyncCfg)
	}

	// Act: --resync passed via argsList also strips TrackRenames flags (#251)
	argResyncPayload, err := CompileBisyncPayload(append(args, "--resync"), tmpDir, "gdrive:", false, false, false)
	if err != nil {
		t.Fatalf("unexpected --resync arg compile error: %v", err)
	}
	argResyncCfg, _ := argResyncPayload["_config"].(map[string]interface{})
	if _, exists := argResyncCfg["TrackRenames"]; exists {
		t.Fatalf("expected TrackRenames stripped when --resync in args, got _config=%v", argResyncCfg)
	}
	if _, exists := argResyncCfg["TrackRenamesStrategy"]; exists {
		t.Fatalf("expected TrackRenamesStrategy stripped when --resync in args, got _config=%v", argResyncCfg)
	}
}
