package classifier

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyError(t *testing.T) {
	tests := []struct {
		name     string
		msg      string
		expected string
	}{
		{"empty", "", "UNKNOWN"},
		{"whitespace", "   ", "UNKNOWN"},
		{"unknown error", "Some random unexpected error string", "UNKNOWN"},

		// False positive guards
		{"false positive block", "file was blocked by filter", "UNKNOWN"},
		{"false positive migrate", "migration step 401 finished", "UNKNOWN"},
		{"false positive file401", "processing file401.txt", "UNKNOWN"},
		{"false positive 14290", "transferred 14290 bytes", "UNKNOWN"},
		{"false positive clock skew", "system clock skew warning", "UNKNOWN"},
		{"false positive conflict flag", "--conflict-resolve=newer option provided", "UNKNOWN"},

		// Check access / canary
		{"canary missing", "RCLONE_TEST missing from local folder", "CHECK_ACCESS_FAILED"},
		{"checkaccess failed", "checkaccess failed on path", "CHECK_ACCESS_FAILED"},

		// Safety aborts
		{"too many deletes", "Safety abort: too many deletes found in path2", "TOO_MANY_DELETES"},
		{"resync required", "Bisync aborted. Must run --resync to recover", "RESYNC_REQUIRED"},
		{"terse bisync aborted", "bisync aborted", "RESYNC_REQUIRED"},

		// Lock and listings
		{"stale lock found", "Prior lock file found on remote path", "STALE_LOCK"},
		{"cannot find prior listings", "Fatal: cannot find prior path1 or path2 listings", "NO_LISTINGS"},

		// Daemon errors
		{"daemon connection refused", "daemon connection refused on localhost:5572", "DAEMON_ERROR"},

		// Rate limits & quotas
		{"http 429", "HTTP 429 Too Many Requests: user rate limit exceeded", "RATE_LIMIT"},
		{"google quota exceeded", "Google drive quota exceeded for user", "RATE_LIMIT"},
		{"storage quota exceeded", "storageQuotaExceeded: user drive full", "RATE_LIMIT"},
		{"too many requests", "API returned too many requests", "RATE_LIMIT"},

		// Permissions & auth
		{"http 401", "401 Unauthorized", "PERMISSION"},
		{"permission denied", "Permission Denied: access to remote refused", "PERMISSION"},
		{"oauth invalid grant", "oauth2: cannot fetch token: 400 Bad Request Response: invalid_grant", "PERMISSION"},
		{"token expired", "Token expired or revoked by user", "PERMISSION"},
		{"access denied", "Access denied by access control list", "PERMISSION"},
		{"forbidden", "HTTP 403 Forbidden", "PERMISSION"},

		// Network & transport
		{"connection timeout", "Connection timed out after 30 seconds", "NETWORK"},
		{"tls handshake", "TLS handshake error: remote host unreachable", "NETWORK"},
		{"no such host", "dial tcp: lookup rclone.org: no such host", "NETWORK"},
		{"io timeout", "read tcp: i/o timeout", "NETWORK"},
		{"unexpected EOF", "unexpected EOF during stream", "NETWORK"},
		{"context deadline", "context deadline exceeded", "NETWORK"},

		// Disk full
		{"no space left", "write /tmp/file: no space left on device", "DISK_FULL"},

		// Conflict
		{"file conflict", "Conflict detected: both path1 and path2 modified", "CONFLICT"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			act := ClassifyError(tc.msg)
			if act != tc.expected {
				t.Errorf("msg: %q, expected: %s, got: %s", tc.msg, tc.expected, act)
			}
		})
	}
}

func TestClassifyErrorWithReason(t *testing.T) {
	cat, reason := ClassifyErrorWithReason("Prior lock file found on remote path")
	if cat != CategoryStaleLock {
		t.Errorf("expected CategoryStaleLock, got %v", cat)
	}
	if reason == "" {
		t.Error("expected non-empty reason")
	}

	catEmpty, reasonEmpty := ClassifyErrorWithReason("")
	if catEmpty != CategoryUnknown || reasonEmpty == "" {
		t.Errorf("expected CategoryUnknown on empty, got %v, reason: %s", catEmpty, reasonEmpty)
	}
}

func TestClassifyError_RulePrecedence(t *testing.T) {
	tests := []struct {
		name             string
		msg              string
		expectedCategory Category
	}{
		{
			name:             "cannot find prior takes precedence over must run resync",
			msg:              "ERROR : Bisync critical error: cannot find prior Path1 or Path2 listings. Must run --resync first.",
			expectedCategory: CategoryNoListings,
		},
		{
			name:             "prior lock file found takes precedence over must run resync",
			msg:              "ERROR : Bisync critical error: Prior lock file found on Path1. Bisync aborted. Must run --resync to recover.",
			expectedCategory: CategoryStaleLock,
		},
		{
			name:             "prior bisync lock file found variant takes precedence",
			msg:              "ERROR : Prior bisync lock file found on Path2. Must run --resync or clear lock.",
			expectedCategory: CategoryStaleLock,
		},
		{
			name:             "canary failure takes precedence over must run resync",
			msg:              "ERROR : Bisync critical error: checkaccess failed on Path1: RCLONE_TEST missing. Must run --resync to recover.",
			expectedCategory: CategoryCheckAccessFailed,
		},
		{
			name:             "generic resync error without specific cause falls back to resync required",
			msg:              "ERROR : Bisync critical error: Bisync aborted. Must run --resync to recover.",
			expectedCategory: CategoryResyncRequired,
		},
		{
			name:             "standalone bisync aborted falls back to resync required",
			msg:              "bisync aborted",
			expectedCategory: CategoryResyncRequired,
		},
		{
			name:             "too many deletes takes precedence over bisync aborted",
			msg:              "ERROR : Bisync aborted. Too many deletes (3) on Path1",
			expectedCategory: CategoryTooManyDeletes,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cat, reason := ClassifyErrorWithReason(tc.msg)
			if cat != tc.expectedCategory {
				t.Fatalf("expected category %s, got %s (reason: %s)", tc.expectedCategory, cat, reason)
			}
		})
	}
}

func TestClassifyError_LargeTraceTailPreservation(t *testing.T) {
	// Construct a large trace (>10KB) with deleted file listings in preamble and fatal error at the tail
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.WriteString("2026/10/24 10:00:00 INFO  : - Path1             File was deleted                            - path/to/sample_file_" + string(rune('a'+(i%26))) + ".txt\n")
	}
	sb.WriteString("2026/10/24 10:00:05 ERROR : too many deletes (>0%, 50 of 100) on Path1. Run with --force if desired.\n")

	longTrace := sb.String()
	if len(longTrace) <= 8192 {
		t.Fatalf("trace length (%d) must exceed maxScanLen (8192)", len(longTrace))
	}

	cat, _ := ClassifyErrorWithReason(longTrace)
	if cat != CategoryTooManyDeletes {
		t.Fatalf("expected CategoryTooManyDeletes from tail of large trace, got: %s", cat)
	}
}

func TestClassifyError_GoldenLogMatrix(t *testing.T) {
	prefixToCategory := map[string]Category{
		"too_many_deletes":    CategoryTooManyDeletes,
		"check_access_failed": CategoryCheckAccessFailed,
		"stale_lock":          CategoryStaleLock,
		"no_listings":         CategoryNoListings,
		"resync_required":     CategoryResyncRequired,
		"rate_limit":          CategoryRateLimit,
		"permission":          CategoryPermission,
		"network":             CategoryNetwork,
		"disk_full":           CategoryDiskFull,
		"conflict":            CategoryConflict,
	}

	testdataDir := filepath.Join(".", "testdata")
	versions, err := os.ReadDir(testdataDir)
	if err != nil {
		t.Fatalf("failed to read testdata dir: %v", err)
	}

	totalFixtures := 0
	for _, v := range versions {
		if !v.IsDir() {
			continue
		}
		versionName := v.Name()
		versionDir := filepath.Join(testdataDir, versionName)

		files, err := os.ReadDir(versionDir)
		if err != nil {
			t.Fatalf("failed to read version dir %s: %v", versionDir, err)
		}

		for _, file := range files {
			if file.IsDir() {
				continue
			}
			fileName := file.Name()
			var expectedCategory Category
			found := false
			for prefix, cat := range prefixToCategory {
				if strings.HasPrefix(fileName, prefix) {
					expectedCategory = cat
					found = true
					break
				}
			}

			if !found {
				t.Fatalf("unmapped testdata fixture file prefix: %s", fileName)
			}

			totalFixtures++
			testName := versionName + "/" + fileName
			t.Run(testName, func(t *testing.T) {
				filePath := filepath.Join(versionDir, fileName)
				content, err := os.ReadFile(filePath)
				if err != nil {
					t.Fatalf("failed to read fixture file %s: %v", filePath, err)
				}

				msg := string(content)
				cat, reason := ClassifyErrorWithReason(msg)
				if cat != expectedCategory {
					t.Errorf("fixture %s classified as %s, expected %s (reason: %s)",
						testName, cat, expectedCategory, reason)
				}

				// Also verify legacy string return
				legacyCat := ClassifyError(msg)
				if legacyCat != string(expectedCategory) {
					t.Errorf("legacy ClassifyError mismatch: expected %s, got %s",
						expectedCategory, legacyCat)
				}
			})
		}
	}

	if totalFixtures == 0 {
		t.Fatal("no golden log fixtures found under testdata/")
	}
}

func TestClassifyError_PreflightDiskSpace(t *testing.T) {
	cases := []string{
		`insufficient disk space on "/data": available 2.50 GB, required 10.00 GB (MIN_FREE_SPACE_GB)`,
		`Sync aborted: LOW_DISK_SPACE`,
	}
	for _, msg := range cases {
		cat, _ := ClassifyErrorWithReason(msg)
		if cat != CategoryDiskFull {
			t.Errorf("expected %s for %q, got %s", CategoryDiskFull, msg, cat)
		}
	}
}
