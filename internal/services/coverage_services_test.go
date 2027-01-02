package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slemmercs/bisync-hub/internal/config"
	"github.com/slemmercs/bisync-hub/internal/core/client"
	"github.com/slemmercs/bisync-hub/internal/models"
)

func TestIntegrityService_SetConfigAndPollJob(t *testing.T) {
	// Arrange: transient error then finished job
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/job/status" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		switch n {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"temporary"}`))
		case 2:
			_, _ = w.Write([]byte(`{"finished":false}`))
		default:
			_, _ = w.Write([]byte(`{"finished":true,"success":true,"output":{"checks":3,"differences":0,"errors":0}}`))
		}
	}))
	defer srv.Close()

	rc := client.NewRcloneClient(srv.URL, "u", "p")
	svc := NewIntegrityService(&config.Config{}, rc, nil, nil, nil)
	svc.SetPollSleep(2 * time.Millisecond)

	// Act: SetConfig updates config safely
	updatedCfg := &config.Config{LocalPath: t.TempDir()}
	svc.SetConfig(updatedCfg)
	if svc.Config != updatedCfg {
		t.Fatalf("expected updated config to be stored")
	}

	// Act: seed active result and run pollJob to completion
	svc.results["prof-1"] = &models.IntegrityCheckResult{
		ProfileID: "prof-1",
		JobID:     42,
		Status:    "running",
	}
	svc.pollJob(context.Background(), "prof-1", 42, "tester", false, time.Now())

	// Assert
	res := svc.results["prof-1"]
	if res == nil || res.Status != "completed" {
		t.Fatalf("expected completed integrity result, got %+v", res)
	}
	if res.Checks != 3 {
		t.Fatalf("expected 3 checks, got %d", res.Checks)
	}

	// Act: cancelled context returns immediately without panic
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.pollJob(ctx, "prof-1", 43, "tester", false, time.Now())

	// Act: error during poll with cancelled context exits cleanly
	cancelErrCtx, cancelErr := context.WithCancel(context.Background())
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancelErr()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer errSrv.Close()
	svcErr := NewIntegrityService(updatedCfg, client.NewRcloneClient(errSrv.URL, "u", "p"), nil, nil, nil)
	svcErr.SetPollSleep(1 * time.Millisecond)
	svcErr.pollJob(cancelErrCtx, "prof-err", 99, "tester", false, time.Now())
}

func TestTelemetryRemotes_Helpers(t *testing.T) {
	// parseUnderlyingRemote cases
	cases := []struct {
		in      string
		wantB   string
		wantSub string
	}{
		{"", "", ""},
		{"   ", "", ""},
		{"C:\\Data\\Docs", "", "C:\\Data\\Docs"},
		{"/local/path", "", "/local/path"},
		{"./rel/path", "", "./rel/path"},
		{"gdrive:Backups/2026", "gdrive", "Backups/2026"},
		{"onedrive", "onedrive", ""},
	}
	for _, tc := range cases {
		b, sub := parseUnderlyingRemote(tc.in)
		if b != tc.wantB || sub != tc.wantSub {
			t.Errorf("parseUnderlyingRemote(%q) = (%q, %q), want (%q, %q)", tc.in, b, sub, tc.wantB, tc.wantSub)
		}
	}

	// isProviderPublicLinkSupported cases
	for _, p := range []string{"drive", "ONEDRIVE", " dropbox ", "box", "protondrive"} {
		if !isProviderPublicLinkSupported(p) {
			t.Errorf("expected provider %q to support public links", p)
		}
	}
	for _, p := range []string{"", "s3", "local", "sftp"} {
		if isProviderPublicLinkSupported(p) {
			t.Errorf("expected provider %q NOT to support public links", p)
		}
	}

	// ensureQuotaMapsLocked & InvalidateQuota
	ts := &TelemetryService{}
	ts.InvalidateQuota("gdrive:")
	ts.ensureQuotaMapsLocked()
	ts.quotaCache["gdrive:"] = QuotaCacheEntry{}
	ts.InvalidateQuota("gdrive:")
	if _, exists := ts.quotaCache["gdrive:"]; exists {
		t.Fatalf("expected quota cache entry deleted after InvalidateQuota")
	}
}

func TestFilterSimulator_LocalAndRemoteEdgeCases(t *testing.T) {
	// Arrange: local temp directory with files exceeding maxSimulatedItems
	tmpDir := t.TempDir()
	for i := 0; i < maxSimulatedItems+5; i++ {
		_ = os.WriteFile(filepath.Join(tmpDir, fmt.Sprintf("f_%04d.txt", i)), []byte("x"), 0644)
	}

	sim := NewFilterSimulatorService(&config.Config{LocalPath: tmpDir}, nil, nil, nil, nil)

	// Act 1: sub_path escaping confinement
	respEscape := &models.FilterSimulationResponse{Status: "ok"}
	sim.simulateLocal(tmpDir, "../../etc", nil, respEscape)
	if respEscape.Status != "error" || !strings.Contains(respEscape.Error, "escapes") {
		t.Fatalf("expected confinement error, got %+v", respEscape)
	}

	// Act 2: truncation at maxSimulatedItems
	respTrunc := &models.FilterSimulationResponse{Status: "ok"}
	sim.simulateLocal(tmpDir, "", nil, respTrunc)
	if !respTrunc.Truncated || len(respTrunc.Items) != maxSimulatedItems {
		t.Fatalf("expected truncated=%v len=%d, got truncated=%v len=%d", true, maxSimulatedItems, respTrunc.Truncated, len(respTrunc.Items))
	}

	// Act 3: simulateRemote with lowercase JSON fields
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/operations/list" {
			_, _ = w.Write([]byte(`{"list":[{"name":"sub","path":"","is_dir":true,"size":0},{"name":"a.tmp","path":"sub/a.tmp","is_dir":false,"size":12}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	rc := client.NewRcloneClient(srv.URL, "u", "p")
	simRemote := NewFilterSimulatorService(&config.Config{LocalPath: tmpDir}, rc, nil, nil, nil)
	respRem := &models.FilterSimulationResponse{Status: "ok"}
	simRemote.simulateRemote(context.Background(), "gdrive:root", "docs", nil, respRem)
	if len(respRem.Items) != 2 {
		t.Fatalf("expected 2 remote simulated items, got %d", len(respRem.Items))
	}
	if respRem.Items[0].Name != "sub" || !respRem.Items[0].IsDir {
		t.Fatalf("unexpected first item: %+v", respRem.Items[0])
	}
	if respRem.Items[1].Size != 12 {
		t.Fatalf("expected size 12, got %d", respRem.Items[1].Size)
	}

	// Act 4: simulateRemote error populates Partial + Warnings
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"remote boom"}`))
	}))
	defer errSrv.Close()
	simRemErr := NewFilterSimulatorService(&config.Config{LocalPath: tmpDir}, client.NewRcloneClient(errSrv.URL, "u", "p"), nil, nil, nil)
	respRemErr := &models.FilterSimulationResponse{Status: "ok"}
	simRemErr.simulateRemote(context.Background(), "gdrive:", "", nil, respRemErr)
	if !respRemErr.Partial || len(respRemErr.Warnings) == 0 {
		t.Fatalf("expected partial warning on remote error, got %+v", respRemErr)
	}

	// Act 5: simulateRemote falls back to Explorer when Client is nil
	exp := NewExplorerService(&config.Config{LocalPath: tmpDir}, nil, nil)
	simFallback := NewFilterSimulatorService(&config.Config{LocalPath: tmpDir}, nil, exp, nil, nil)
	respFB := &models.FilterSimulationResponse{Status: "ok"}
	simFallback.simulateRemote(context.Background(), "local", "", nil, respFB)
	if !strings.Contains(respFB.ScopeNote, "non-recursive") {
		t.Fatalf("expected non-recursive explorer fallback note, got %q", respFB.ScopeNote)
	}
}

func TestReviewBackups_SanitizeAndResolveAndList(t *testing.T) {
	// SanitizeBackupError cases
	if got := SanitizeBackupError(os.ErrNotExist); got != "backup file not found" {
		t.Fatalf("unexpected not-exist message: %q", got)
	}
	if got := SanitizeBackupError(os.ErrPermission); got != "backup access denied" {
		t.Fatalf("unexpected permission message: %q", got)
	}
	if got := SanitizeBackupError(context.DeadlineExceeded); got != "backup restore timed out" {
		t.Fatalf("unexpected timeout message: %q", got)
	}
	if got := SanitizeBackupError(fmt.Errorf("boom")); got != "boom" {
		t.Fatalf("unexpected default message: %q", got)
	}

	// ListBackups + resolveBackupPathsAndPolicy + RestoreBackup invalid session_id
	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, ".review_backups", "sess-1")
	_ = os.MkdirAll(backupDir, 0755)
	_ = os.WriteFile(filepath.Join(backupDir, "a.txt"), []byte("hello"), 0644)

	backupDir2 := filepath.Join(tmpDir, ".review_backups", "sess-2")
	_ = os.MkdirAll(backupDir2, 0755)
	_ = os.WriteFile(filepath.Join(backupDir2, "b.txt"), []byte("world"), 0644)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"list":[]}`))
	}))
	defer srv.Close()

	cfg := &config.Config{
		LocalPath:             tmpDir,
		RemotePath:            "gdrive:docs",
		ReviewBackupsDir:      filepath.Join(tmpDir, ".review_backups"),
		ReviewBackupTTLHours:  24,
		ReviewBackupMaxSizeMB: 100,
	}
	rs := &ReviewService{
		Config: cfg,
		Client: client.NewRcloneClient(srv.URL, "u", "p"),
	}

	resp, err := rs.ListBackups(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected ListBackups error: %v", err)
	}
	if len(resp.Items) != 2 || resp.ConflictResolve != "newer" {
		t.Fatalf("unexpected ListBackups resp: %+v", resp)
	}
	if resp.RetentionTTLHours != 24 || resp.RetentionMaxSizeMB != 100 {
		t.Fatalf("expected retention metadata populated, got %+v", resp)
	}

	if _, err := rs.RestoreBackup(context.Background(), "", "tester", models.RestoreBackupRequest{SessionID: "../bad"}); err == nil {
		t.Fatal("expected RestoreBackup to reject invalid session_id")
	}
}

func TestConfigEncryption_ResolveSecretsAndPassphrase(t *testing.T) {
	// Arrange: explicit SecretsFile with passphrase
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "rc-secrets.env")
	if err := os.WriteFile(secretsPath, []byte("RCLONE_CONFIG_PASS=super-secret\n"), 0600); err != nil {
		t.Fatalf("failed to write secrets file: %v", err)
	}
	t.Setenv("RCLONE_CONFIG_PASS", "")

	svc := NewConfigEncryptionService(&config.Config{SecretsFile: secretsPath}, nil, nil)
	if got := svc.ResolveSecretsFile(); got != secretsPath {
		t.Fatalf("expected %q, got %q", secretsPath, got)
	}
	if !svc.HasDaemonPassphrase() {
		t.Fatal("expected HasDaemonPassphrase=true when set in secrets file")
	}

	// Act: empty secrets file returns false
	emptySecrets := filepath.Join(tmpDir, "empty.env")
	_ = os.WriteFile(emptySecrets, []byte(""), 0600)
	svcEmpty := NewConfigEncryptionService(&config.Config{SecretsFile: emptySecrets}, nil, nil)
	if svcEmpty.HasDaemonPassphrase() {
		t.Fatal("expected HasDaemonPassphrase=false when unset")
	}

	// Act: env var short-circuits to true
	t.Setenv("RCLONE_CONFIG_PASS", "from-env")
	if !svcEmpty.HasDaemonPassphrase() {
		t.Fatal("expected HasDaemonPassphrase=true when env var is set")
	}

	// Act: ResolveSecretsFile with no explicit path uses fallback cleanly
	svcNoCfg := NewConfigEncryptionService(&config.Config{}, nil, nil)
	if got := svcNoCfg.ResolveSecretsFile(); got == "" {
		t.Fatal("expected non-empty fallback secrets path")
	}
}

func TestExplorerDownloadAndPasswordHelper(t *testing.T) {
	// DownloadStream local edge cases
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "folder"), 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "hello.txt"), []byte("hello"), 0644)

	exp := NewExplorerService(&config.Config{LocalPath: tmpDir}, nil, nil)
	if _, _, _, err := exp.DownloadStream(context.Background(), "local", "../../etc/passwd"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, _, _, err := exp.DownloadStream(context.Background(), "local", "missing.txt"); err == nil {
		t.Fatal("expected missing file error")
	}
	if _, _, _, err := exp.DownloadStream(context.Background(), "local", "folder"); err == nil {
		t.Fatal("expected directory download error")
	}
	if _, _, _, err := exp.DownloadStream(context.Background(), ":backend", "a.txt"); err == nil {
		t.Fatal("expected leading colon remote rejected")
	}
	rc, name, size, err := exp.DownloadStream(context.Background(), "local", "hello.txt")
	if err != nil {
		t.Fatalf("unexpected download error: %v", err)
	}
	_ = rc.Close()
	if name != "hello.txt" || size != 5 {
		t.Fatalf("unexpected stream meta: name=%q size=%d", name, size)
	}

	// createPasswordHelperScript permissions and cleanup
	helperPath, err := createPasswordHelperScript()
	if err != nil {
		t.Fatalf("unexpected createPasswordHelperScript error: %v", err)
	}
	defer os.Remove(helperPath)
	fi, err := os.Stat(helperPath)
	if err != nil {
		t.Fatalf("failed to stat helper: %v", err)
	}
	if fi.Mode().Perm() != 0700 {
		t.Fatalf("expected helper mode 0700, got %o", fi.Mode().Perm())
	}

	// resolveSyncBinary fallback when BaseDir contains rclone-bisync
	binDir := t.TempDir()
	fakeBin := filepath.Join(binDir, "rclone-bisync")
	_ = os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0755)
	oldSelf := selfExecutableFn
	selfExecutableFn = func() (string, error) { return "", fmt.Errorf("unavailable") }
	defer func() { selfExecutableFn = oldSelf }()
	ss := &SyncService{Config: &config.Config{BaseDir: binDir}}
	if got := ss.resolveSyncBinary(); got != fakeBin {
		t.Fatalf("expected %q, got %q", fakeBin, got)
	}
}

func TestExplorerCopy_CanaryAndLocalHelpers(t *testing.T) {
	// mergeCanaryExcludeRules deduplication
	got := mergeCanaryExcludeRules([]string{CanaryFilename, "*.tmp"})
	if len(got) != 3 || got[2] != "**/"+CanaryFilename {
		t.Fatalf("unexpected merged rules: %v", got)
	}
	gotBoth := mergeCanaryExcludeRules([]string{CanaryFilename, "**/" + CanaryFilename})
	if len(gotBoth) != 2 {
		t.Fatalf("expected no duplicate canary rules, got %v", gotBoth)
	}

	// copyLocalFile creates nested parent dirs and rejects missing source / roots
	srcBase := t.TempDir()
	dstBase := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcBase, "note.txt"), []byte("payload"), 0644)
	if err := copyLocalFile(srcBase, "note.txt", dstBase, "deep/sub/note.txt"); err != nil {
		t.Fatalf("unexpected copyLocalFile error: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dstBase, "deep/sub/note.txt")); err != nil || string(data) != "payload" {
		t.Fatalf("unexpected copied content: %q err=%v", string(data), err)
	}
	if err := copyLocalFile(filepath.Join(srcBase, "nonexistent"), "a", dstBase, "b"); err == nil {
		t.Fatal("expected error for missing src root")
	}
	if err := copyLocalFile(srcBase, "note.txt", filepath.Join(dstBase, "nonexistent"), "b"); err == nil {
		t.Fatal("expected error for missing dst root")
	}
	if err := copyLocalFile(srcBase, "missing.txt", dstBase, "b"); err == nil {
		t.Fatal("expected error for missing src file")
	}

	// copyLocalDirRecursive skips RCLONE_TEST file & directory and copies nested content
	srcTree := t.TempDir()
	dstTree := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcTree, "dir", "nested"), 0755)
	_ = os.MkdirAll(filepath.Join(srcTree, "dir", CanaryFilename), 0755)
	_ = os.WriteFile(filepath.Join(srcTree, "dir", CanaryFilename, "ignored.txt"), []byte("no"), 0644)
	_ = os.WriteFile(filepath.Join(srcTree, "dir", "nested", "keep.txt"), []byte("yes"), 0644)
	_ = os.WriteFile(filepath.Join(srcTree, "dir", "nested", CanaryFilename), []byte("canary"), 0644)

	if err := copyLocalDirRecursive(srcTree, "dir", dstTree, "copied"); err != nil {
		t.Fatalf("unexpected copyLocalDirRecursive error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstTree, "copied", "nested", "keep.txt")); err != nil {
		t.Fatalf("expected keep.txt copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstTree, "copied", CanaryFilename)); !os.IsNotExist(err) {
		t.Fatalf("expected canary dir skipped, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dstTree, "copied", "nested", CanaryFilename)); !os.IsNotExist(err) {
		t.Fatalf("expected canary file skipped, err=%v", err)
	}
	if err := copyLocalDirRecursive(filepath.Join(srcTree, "missing"), "dir", dstTree, "copied"); err == nil {
		t.Fatal("expected error for missing src root")
	}
	if err := copyLocalDirRecursive(srcTree, "dir", filepath.Join(dstTree, "missing"), "copied"); err == nil {
		t.Fatal("expected error for missing dst root")
	}
	if err := copyLocalDirRecursive(srcTree, "", dstTree, ""); err != nil {
		t.Fatalf("unexpected empty rel copyLocalDirRecursive error: %v", err)
	}
}

func TestExplorerCompare_HashLocalFileEdgeCases(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "sub"), 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "sample.bin"), []byte("abc"), 0644)

	exp := NewExplorerService(&config.Config{LocalPath: tmpDir}, nil, nil)

	// Valid file
	okRes := exp.hashLocalFile(tmpDir, "sample.bin")
	if okRes.Error != "" || okRes.Size != 3 {
		t.Fatalf("expected valid hash result, got %+v", okRes)
	}

	// Directory rejected
	dirRes := exp.hashLocalFile(tmpDir, "sub")
	if dirRes.Error != "Target is a directory, not a file" {
		t.Fatalf("expected directory error, got %+v", dirRes)
	}

	// Missing file
	missRes := exp.hashLocalFile(tmpDir, "does-not-exist.bin")
	if missRes.Error == "" {
		t.Fatalf("expected missing file error, got %+v", missRes)
	}

	// Missing base directory
	badBase := exp.hashLocalFile(filepath.Join(tmpDir, "nope"), "a.bin")
	if badBase.Error == "" {
		t.Fatalf("expected missing base error, got %+v", badBase)
	}
}

func TestIntegrityAndSyncSmallBranches(t *testing.T) {
	// recordLastIntegrityAudit initializes nil map and skips nil Profiles
	is := &IntegrityService{}
	now := time.Now().UTC()
	is.recordLastIntegrityAudit("p1", now)
	if !is.schedLastAttempt["p1"].Equal(now) {
		t.Fatalf("expected schedLastAttempt recorded, got %v", is.schedLastAttempt)
	}
	is.SetNotifier(nil)
	if got := is.resolveNotifier(); got != nil {
		t.Fatalf("expected nil notifier when Config is nil, got %v", got)
	}
	is.SetConfig(&config.Config{})
	if got := is.resolveNotifier(); got == nil {
		t.Fatal("expected non-nil notifier when Config is set")
	}
	is.ForgetProfile("p1")

	// isOneDrivePersonalVaultPath edge cases (#252)
	if isOneDrivePersonalVaultPath("onedrive:", "", nil) {
		t.Fatal("expected empty path not to match Personal Vault")
	}
	if isOneDrivePersonalVaultPath("gdrive:", "Personal Vault", nil) {
		t.Fatal("expected non-onedrive remote without exclude not to match Personal Vault")
	}
	if isOneDrivePersonalVaultPath("onedrive:", "Documents/Reports", nil) {
		t.Fatal("expected normal folder not to match Personal Vault")
	}

	// resolveSyncBinary picks selfExecutableFn when it points to an existing file
	tmpDir := t.TempDir()
	selfBin := filepath.Join(tmpDir, "self-bin")
	_ = os.WriteFile(selfBin, []byte("#!/bin/sh\n"), 0755)
	oldSelf := selfExecutableFn
	selfExecutableFn = func() (string, error) { return selfBin, nil }
	defer func() { selfExecutableFn = oldSelf }()
	ss := &SyncService{Config: &config.Config{BaseDir: tmpDir}}
	if got := ss.resolveSyncBinary(); got != selfBin {
		t.Fatalf("expected %q, got %q", selfBin, got)
	}

	// resolveSyncBinary prefers BaseDir/bin/rclone-bisync when selfExecutableFn fails
	selfExecutableFn = func() (string, error) { return "", fmt.Errorf("missing") }
	subBinDir := filepath.Join(tmpDir, "bin")
	_ = os.MkdirAll(subBinDir, 0755)
	nestedBin := filepath.Join(subBinDir, "rclone-bisync")
	_ = os.WriteFile(nestedBin, []byte("#!/bin/sh\n"), 0755)
	if got := ss.resolveSyncBinary(); got != nestedBin {
		t.Fatalf("expected %q, got %q", nestedBin, got)
	}
}

func TestExplorerPreview_LocalEdgeCases(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "dir"), 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "readme.txt"), []byte("hello world"), 0644)

	exp := NewExplorerService(&config.Config{}, nil, nil)

	if _, err := exp.previewLocalFile("local", "../../etc/passwd", tmpDir); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := exp.previewLocalFile("local", "a.txt", filepath.Join(tmpDir, "missing-base")); err == nil {
		t.Fatal("expected missing base error")
	}
	if _, err := exp.previewLocalFile("local", "missing.txt", tmpDir); err == nil {
		t.Fatal("expected missing file error")
	}
	if _, err := exp.previewLocalFile("local", "dir", tmpDir); err == nil {
		t.Fatal("expected directory preview error")
	}
	resp, err := exp.previewLocalFile("local", "readme.txt", tmpDir)
	if err != nil {
		t.Fatalf("unexpected preview error: %v", err)
	}
	if resp.Name != "readme.txt" || resp.Size != 11 {
		t.Fatalf("unexpected preview resp: %+v", resp)
	}

	// Binary file rejected for text preview
	_ = os.WriteFile(filepath.Join(tmpDir, "bin.dat"), []byte{0x00, 0x01, 0x02, 0x03}, 0644)
	binResp, err := exp.previewLocalFile("local", "bin.dat", tmpDir)
	if err != nil || !binResp.IsBinary {
		t.Fatalf("expected binary response, got %+v err=%v", binResp, err)
	}

	// Truncated text file
	bigText := strings.Repeat("a", MaxTextPreviewSize+64)
	_ = os.WriteFile(filepath.Join(tmpDir, "big.txt"), []byte(bigText), 0644)
	bigResp, err := exp.previewLocalFile("local", "big.txt", tmpDir)
	if err != nil || !bigResp.Truncated {
		t.Fatalf("expected truncated text response, got %+v err=%v", bigResp, err)
	}

	// Small image returns data URL
	pngHeader := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	_ = os.WriteFile(filepath.Join(tmpDir, "tiny.png"), pngHeader, 0644)
	imgResp, err := exp.previewLocalFile("local", "tiny.png", tmpDir)
	if err != nil || !strings.HasPrefix(imgResp.DataURL, "data:image/png;base64,") {
		t.Fatalf("expected png data URL, got %+v err=%v", imgResp, err)
	}
}

func TestExplorerPreview_RemoteEdgeCases(t *testing.T) {
	// nil client
	expNil := NewExplorerService(&config.Config{}, nil, nil)
	if _, err := expNil.previewRemoteFile(context.Background(), "gdrive:", "a.txt"); err == nil {
		t.Fatal("expected nil client error")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/operations/stat" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		buf := make([]byte, 1024)
		n, _ := r.Body.Read(buf)
		body := string(buf[:n])
		switch {
		case strings.Contains(body, "dup.txt"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"duplicate object found in source - ignoring"}`))
		case strings.Contains(body, "folder"):
			_, _ = w.Write([]byte(`{"item":{"Name":"folder","IsDir":true}}`))
		case strings.Contains(body, "doc.pdf"):
			_, _ = w.Write([]byte(`{"item":{"Name":"doc.pdf","IsDir":false,"Size":123,"MimeType":"application/pdf"}}`))
		case strings.Contains(body, "huge.png"):
			_, _ = w.Write([]byte(`{"item":{"Name":"huge.png","IsDir":false,"Size":99999999,"MimeType":"image/png"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"object not found"}`))
		}
	}))
	defer srv.Close()

	exp := NewExplorerService(&config.Config{}, client.NewRcloneClient(srv.URL, "u", "p"), nil)

	dupResp, err := exp.previewRemoteFile(context.Background(), "gdrive:", "dup.txt")
	if err != nil || !dupResp.IsDuplicateCollision {
		t.Fatalf("expected duplicate collision response, got %+v err=%v", dupResp, err)
	}
	if _, err := exp.previewRemoteFile(context.Background(), "gdrive:", "folder"); err == nil {
		t.Fatal("expected directory error")
	}
	if _, err := exp.previewRemoteFile(context.Background(), "gdrive:", "missing.txt"); err == nil {
		t.Fatal("expected stat error")
	}
	pdfResp, err := exp.previewRemoteFile(context.Background(), "gdrive:", "doc.pdf")
	if err != nil || !pdfResp.IsPDF || !pdfResp.IsBinary {
		t.Fatalf("expected PDF preview flags, got %+v err=%v", pdfResp, err)
	}
	imgResp, err := exp.previewRemoteFile(context.Background(), "gdrive:", "huge.png")
	if err != nil || !imgResp.Truncated {
		t.Fatalf("expected oversized image truncated, got %+v err=%v", imgResp, err)
	}
}
