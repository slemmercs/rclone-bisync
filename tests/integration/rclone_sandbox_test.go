package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/classifier"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/engine/review"
)

// startRcloneSandboxCustom spawns an ephemeral real `rclone rcd` process bound to an ephemeral port
// with isolated cache, optional log file, and null config, guaranteeing zero impact on user cloud remotes or state.
func startRcloneSandboxCustom(t *testing.T, withLog bool) (*client.RcloneClient, string, string) {
	t.Helper()

	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("rclone binary not found in PATH, skipping Tier 4 integration test")
	}

	sandboxDir := t.TempDir()
	cacheDir := filepath.Join(sandboxDir, "cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		t.Fatalf("failed to create sandbox cache dir: %v", err)
	}

	// Allocate free TCP port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate free port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	args := []string{
		"rcd",
		"--rc-addr", addr,
		"--rc-no-auth",
		"--config", "/dev/null",
		"--cache-dir", cacheDir,
	}

	var logPath string
	if withLog {
		logPath = filepath.Join(sandboxDir, "rclone.log")
		args = append(args, "--log-file", logPath, "--log-level", "INFO")
	}

	cmd := exec.Command("rclone", args...)

	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start ephemeral rclone rcd process: %v", err)
	}

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})

	rcClient := client.NewRcloneClient(fmt.Sprintf("http://%s", addr), "", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ok, err := rcClient.WaitForHealthy(ctx, 10*time.Second)
	if !ok || err != nil {
		t.Fatalf("ephemeral rclone daemon failed to reach healthy state: %v", err)
	}

	return rcClient, sandboxDir, logPath
}

// startRcloneSandbox spawns an ephemeral real `rclone rcd` process without dedicated log file.
func startRcloneSandbox(t *testing.T) (*client.RcloneClient, string) {
	rc, dir, _ := startRcloneSandboxCustom(t, false)
	return rc, dir
}

// startRcloneSandboxWithLog spawns an ephemeral real `rclone rcd` process capturing daemon logs.
func startRcloneSandboxWithLog(t *testing.T) (*client.RcloneClient, string, string) {
	return startRcloneSandboxCustom(t, true)
}

func TestRcloneSandbox_HealthAndStats(t *testing.T) {
	rcClient, _ := startRcloneSandbox(t)
	ctx := context.Background()

	// 1. Health check verification against real Rclone RC
	healthy, latency, err := rcClient.CheckHealth(ctx, 2, 50*time.Millisecond)
	if !healthy || err != nil {
		t.Fatalf("expected healthy daemon, got healthy=%v err=%v", healthy, err)
	}
	if latency <= 0 {
		t.Errorf("expected positive latency, got %f ms", latency)
	}

	// 2. Query /core/stats on real daemon
	statsBytes, err := rcClient.GetCoreStats(ctx)
	if err != nil {
		t.Fatalf("unexpected error fetching core stats: %v", err)
	}
	var stats map[string]interface{}
	if err := json.Unmarshal(statsBytes, &stats); err != nil {
		t.Fatalf("failed to unmarshal real core stats: %v", err)
	}
	if _, ok := stats["bytes"]; !ok {
		t.Errorf("expected 'bytes' metric in core stats response: %s", string(statsBytes))
	}
}

func TestRcloneSandbox_FileAndDirectoryOperations(t *testing.T) {
	rcClient, sandboxDir := startRcloneSandbox(t)
	ctx := context.Background()

	srcDir := filepath.Join(sandboxDir, "src")
	dstDir := filepath.Join(sandboxDir, "dst")

	// 1. Mkdir on real filesystem via RC
	if _, err := rcClient.Mkdir(ctx, sandboxDir, "src"); err != nil {
		t.Fatalf("failed to Mkdir src: %v", err)
	}
	if fi, err := os.Stat(srcDir); err != nil || !fi.IsDir() {
		t.Fatalf("srcDir not created as directory on disk: %v", err)
	}

	// 2. TouchFile
	fileName := "sample.txt"
	if _, err := rcClient.TouchFile(ctx, srcDir, fileName); err != nil {
		t.Fatalf("failed to TouchFile: %v", err)
	}
	filePath := filepath.Join(srcDir, fileName)
	if err := os.WriteFile(filePath, []byte("sandbox-content-verified"), 0600); err != nil {
		t.Fatalf("failed to populate sample file: %v", err)
	}

	// 3. ListDirectory
	listing := rcClient.ListDirectory(ctx, sandboxDir, "src")
	if listing.Error != "" {
		t.Fatalf("ListDirectory failed: %v", listing.Error)
	}
	if listing.HasCanary {
		t.Errorf("expected HasCanary=false when no canary file exists")
	}
	if len(listing.Items) != 1 {
		t.Fatalf("unexpected items listed: %+v", listing.Items)
	}

	// Plant canary file and verify detection
	canaryPath := filepath.Join(srcDir, "RCLONE_TEST")
	if err := os.WriteFile(canaryPath, []byte("canary"), 0600); err != nil {
		t.Fatalf("failed to write canary: %v", err)
	}
	listingWithCanary := rcClient.ListDirectory(ctx, sandboxDir, "src")
	if listingWithCanary.Error != "" || !listingWithCanary.HasCanary {
		t.Fatalf("expected HasCanary=true, got %v (err: %v)", listingWithCanary.HasCanary, listingWithCanary.Error)
	}
	if len(listingWithCanary.Items) != 2 {
		t.Errorf("expected 2 items with canary, got %d", len(listingWithCanary.Items))
	}

	// 4. CopyFile via RC
	if _, err := rcClient.Mkdir(ctx, sandboxDir, "dst"); err != nil {
		t.Fatalf("failed to Mkdir dst: %v", err)
	}
	if _, err := rcClient.CopyFile(ctx, sandboxDir, "src/sample.txt", sandboxDir, "dst/sample_copy.txt"); err != nil {
		t.Fatalf("failed to CopyFile: %v", err)
	}
	copiedData, err := os.ReadFile(filepath.Join(dstDir, "sample_copy.txt"))
	if err != nil || string(copiedData) != "sandbox-content-verified" {
		t.Fatalf("copied content mismatch: got %q, err: %v", string(copiedData), err)
	}

	// 5. DeleteFile
	if _, err := rcClient.DeleteFile(ctx, sandboxDir, "src/sample.txt"); err != nil {
		t.Fatalf("failed to DeleteFile: %v", err)
	}
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Errorf("expected sample.txt to be deleted, stat err: %v", err)
	}

	// 6. PurgeDir
	if _, err := rcClient.PurgeDir(ctx, sandboxDir, "dst"); err != nil {
		t.Fatalf("failed to PurgeDir: %v", err)
	}
	if _, err := os.Stat(dstDir); !os.IsNotExist(err) {
		t.Errorf("expected dstDir to be purged, stat err: %v", err)
	}
}

func TestRcloneSandbox_RealBisyncLifecycle(t *testing.T) {
	rcClient, sandboxDir := startRcloneSandbox(t)
	ctx := context.Background()

	srcDir := filepath.Join(sandboxDir, "sync_src")
	dstDir := filepath.Join(sandboxDir, "sync_dst")
	if err := os.MkdirAll(srcDir, 0700); err != nil {
		t.Fatalf("failed to create sync_src: %v", err)
	}
	if err := os.MkdirAll(dstDir, 0700); err != nil {
		t.Fatalf("failed to create sync_dst: %v", err)
	}

	// Step 1: Seed initial file in src
	seedFile := filepath.Join(srcDir, "seed.txt")
	if err := os.WriteFile(seedFile, []byte("bisync-seed-data"), 0600); err != nil {
		t.Fatalf("failed to write seed file: %v", err)
	}

	// Step 2: Trigger initial resync via RC
	jobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1":  srcDir,
		"path2":  dstDir,
		"resync": true,
	}, "sandbox-resync")
	if err != nil {
		t.Fatalf("TriggerBisync resync failed: %v", err)
	}

	// Step 3: Monitor job completion
	res := rcClient.MonitorJob(ctx, jobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if !res.Success {
		t.Fatalf("resync job %d failed or timed out: success=%v err=%v", jobID, res.Success, res.ErrorMessage)
	}

	// Verify file arrived at destination
	dstSeed := filepath.Join(dstDir, "seed.txt")
	gotData, err := os.ReadFile(dstSeed)
	if err != nil || string(gotData) != "bisync-seed-data" {
		t.Fatalf("seed file not synced to destination: got %q, err: %v", string(gotData), err)
	}

	// Step 4: Write secondary file in dst for bidirectional test
	twoWayFile := filepath.Join(dstDir, "reply.txt")
	if err := os.WriteFile(twoWayFile, []byte("two-way-response"), 0600); err != nil {
		t.Fatalf("failed to write two-way reply file: %v", err)
	}

	// Step 5: Trigger normal bidirectional sync (without resync)
	twoWayJobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1": srcDir,
		"path2": dstDir,
	}, "sandbox-bidirectional")
	if err != nil {
		t.Fatalf("TriggerBisync bidirectional failed: %v", err)
	}

	res2 := rcClient.MonitorJob(ctx, twoWayJobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if !res2.Success {
		t.Fatalf("bidirectional sync job %d failed: success=%v err=%v", twoWayJobID, res2.Success, res2.ErrorMessage)
	}

	// Verify reply file arrived back at source
	srcReply := filepath.Join(srcDir, "reply.txt")
	replyData, err := os.ReadFile(srcReply)
	if err != nil || string(replyData) != "two-way-response" {
		t.Fatalf("reply file not synced back to src: got %q, err: %v", string(replyData), err)
	}
}

func TestRcloneSandbox_CandidateDiscovery_TooManyDeletes(t *testing.T) {
	rcClient, sandboxDir, logPath := startRcloneSandboxWithLog(t)
	ctx := context.Background()

	path1 := filepath.Join(sandboxDir, "p1")
	path2 := filepath.Join(sandboxDir, "p2")
	if err := os.MkdirAll(path1, 0700); err != nil {
		t.Fatalf("failed to create path1: %v", err)
	}
	if err := os.MkdirAll(path2, 0700); err != nil {
		t.Fatalf("failed to create path2: %v", err)
	}

	// 1. Seed path1 with multiple files
	files := []string{"alpha.txt", "beta.txt", "gamma.txt", "delta.txt"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(path1, f), []byte("content-"+f), 0600); err != nil {
			t.Fatalf("failed to write %s: %v", f, err)
		}
	}

	// 2. Initial resync
	initJobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1":  path1,
		"path2":  path2,
		"resync": true,
	}, "sandbox-tmd-init")
	if err != nil {
		t.Fatalf("resync trigger failed: %v", err)
	}
	initRes := rcClient.MonitorJob(ctx, initJobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if !initRes.Success {
		t.Fatalf("resync job failed: %s", initRes.ErrorMessage)
	}

	// 3. Delete 2 files on path1 to trigger >0% deletion safety circuit breaker
	if err := os.Remove(filepath.Join(path1, "alpha.txt")); err != nil {
		t.Fatalf("failed to remove alpha.txt: %v", err)
	}
	if err := os.Remove(filepath.Join(path1, "beta.txt")); err != nil {
		t.Fatalf("failed to remove beta.txt: %v", err)
	}

	// 4. Trigger regular bisync with maxDelete=0, which trips too_many_deletes
	tripJobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1":     path1,
		"path2":     path2,
		"maxDelete": 0,
	}, "sandbox-tmd-trip")
	if err != nil {
		t.Fatalf("bisync trigger failed: %v", err)
	}

	tripRes := rcClient.MonitorJob(ctx, tripJobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if tripRes.Success {
		t.Fatal("expected bisync to fail due to too_many_deletes, but job succeeded")
	}

	// 5. Verify error classification
	cat := classifier.ClassifyError(tripRes.ErrorMessage)
	if cat != string(classifier.CategoryTooManyDeletes) {
		t.Fatalf("expected CategoryTooManyDeletes (%s), got: %s (err: %s)",
			classifier.CategoryTooManyDeletes, cat, tripRes.ErrorMessage)
	}

	// 6. Read daemon log file and verify candidate discovery
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("failed to read daemon log file: %v", err)
	}
	logCat := classifier.ClassifyError(string(logBytes))
	if logCat != string(classifier.CategoryTooManyDeletes) {
		t.Errorf("expected CategoryTooManyDeletes from daemon log, got: %s", logCat)
	}

	logLines := strings.Split(string(logBytes), "\n")
	deletions, _, err := review.DiscoverCandidates(logLines, "", path1)
	if err != nil {
		t.Fatalf("DiscoverCandidates failed: %v", err)
	}

	if len(deletions) == 0 {
		t.Fatalf("expected discovered deletion candidates from real Rclone log, got 0. Log content:\n%s", string(logBytes))
	}

	foundAlpha := false
	for _, del := range deletions {
		if strings.Contains(del.Path, "alpha.txt") || del.Name == "alpha.txt" {
			foundAlpha = true
			break
		}
	}
	if !foundAlpha {
		t.Errorf("expected alpha.txt in discovered deletion candidates: %+v", deletions)
	}
}

func TestRcloneSandbox_CheckAccess_CanaryFailure(t *testing.T) {
	rcClient, sandboxDir, logPath := startRcloneSandboxWithLog(t)
	ctx := context.Background()

	path1 := filepath.Join(sandboxDir, "canary_p1")
	path2 := filepath.Join(sandboxDir, "canary_p2")
	if err := os.MkdirAll(path1, 0700); err != nil {
		t.Fatalf("failed to create path1: %v", err)
	}
	if err := os.MkdirAll(path2, 0700); err != nil {
		t.Fatalf("failed to create path2: %v", err)
	}

	// Plant canary ONLY on path1, leaving path2 missing RCLONE_TEST
	if err := os.WriteFile(filepath.Join(path1, "RCLONE_TEST"), []byte("canary"), 0600); err != nil {
		t.Fatalf("failed to write canary on path1: %v", err)
	}

	jobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1":       path1,
		"path2":       path2,
		"resync":      true,
		"checkAccess": true,
	}, "sandbox-canary-test")
	if err != nil {
		t.Fatalf("TriggerBisync checkAccess failed to dispatch: %v", err)
	}

	res := rcClient.MonitorJob(ctx, jobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if res.Success {
		t.Fatal("expected bisync with missing canary to fail, but job succeeded")
	}

	// In real Rclone RC, job status error is terse ("bisync aborted");
	// full diagnostic details are captured in the daemon log.
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("failed to read daemon log: %v", err)
	}

	logContent := string(logBytes)
	cat := classifier.ClassifyError(logContent)
	if cat != string(classifier.CategoryCheckAccessFailed) {
		t.Fatalf("expected CategoryCheckAccessFailed, got: %s (job err: %s, log: %s)",
			cat, res.ErrorMessage, logContent)
	}
}

func TestRcloneSandbox_ParameterAcceptance(t *testing.T) {
	rcClient, sandboxDir := startRcloneSandbox(t)
	ctx := context.Background()

	path1 := filepath.Join(sandboxDir, "params_p1")
	path2 := filepath.Join(sandboxDir, "params_p2")
	if err := os.MkdirAll(path1, 0700); err != nil {
		t.Fatalf("failed to create path1: %v", err)
	}
	if err := os.MkdirAll(path2, 0700); err != nil {
		t.Fatalf("failed to create path2: %v", err)
	}

	// Populate canaries on both sides
	if err := os.WriteFile(filepath.Join(path1, "RCLONE_TEST"), []byte("canary1"), 0600); err != nil {
		t.Fatalf("failed to write canary on path1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(path2, "RCLONE_TEST"), []byte("canary2"), 0600); err != nil {
		t.Fatalf("failed to write canary on path2: %v", err)
	}

	// Create test file on path1
	sampleFile := filepath.Join(path1, "preview.txt")
	if err := os.WriteFile(sampleFile, []byte("preview-content"), 0600); err != nil {
		t.Fatalf("failed to write sample file: %v", err)
	}

	// Trigger bisync with resync, dryRun, and checkAccess all set
	jobID, err := rcClient.TriggerBisync(ctx, map[string]interface{}{
		"path1":       path1,
		"path2":       path2,
		"resync":      true,
		"dryRun":      true,
		"checkAccess": true,
	}, "sandbox-params-test")
	if err != nil {
		t.Fatalf("TriggerBisync rejected parameters: %v", err)
	}

	res := rcClient.MonitorJob(ctx, jobID, 100*time.Millisecond, 1*time.Second, 1.5, 3, 15*time.Second)
	if !res.Success {
		t.Fatalf("bisync dryRun with parameters failed: %v", res.ErrorMessage)
	}

	// Verify dryRun didn't copy the file to destination
	dstPreview := filepath.Join(path2, "preview.txt")
	if _, err := os.Stat(dstPreview); !os.IsNotExist(err) {
		t.Errorf("dryRun modified destination disk; %s exists", dstPreview)
	}
}

