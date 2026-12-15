package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
)

func TestGetRuntimeConfigAndRedaction(t *testing.T) {
	cfg := &config.Config{
		BaseDir:    "/tmp/basedir",
		LocalPath:  "/tmp/local",
		RemotePath: "gdrive:",
		RCPass:     "supersecretpassword",
		RCUser:     "rclone",
		WebhookURL: "https://discord.com/api/webhooks/123/xyz",
	}

	syncSvc := NewSyncService(cfg, nil)
	runtimeCfg := syncSvc.GetRuntimeConfig()

	// Verify snake_case keys exist
	if runtimeCfg["BASE_DIR"] != "/tmp/basedir" {
		t.Fatalf("expected BASE_DIR to be /tmp/basedir, got: %v", runtimeCfg["BASE_DIR"])
	}
	if runtimeCfg["LOCAL_PATH"] != "/tmp/local" {
		t.Fatalf("expected LOCAL_PATH to be /tmp/local, got: %v", runtimeCfg["LOCAL_PATH"])
	}
	if runtimeCfg["REMOTE_PATH"] != "gdrive:" {
		t.Fatalf("expected REMOTE_PATH to be gdrive:, got: %v", runtimeCfg["REMOTE_PATH"])
	}

	// Verify sensitive keys are redacted
	if runtimeCfg["RC_PASS"] != "********" {
		t.Fatalf("expected RC_PASS to be masked, got: %v", runtimeCfg["RC_PASS"])
	}
	if runtimeCfg["RCPASS"] != "********" {
		t.Fatalf("expected RCPASS alias to be masked, got: %v", runtimeCfg["RCPASS"])
	}
	if runtimeCfg["WEBHOOK_URL"] != "********" {
		t.Fatalf("expected WEBHOOK_URL to be masked, got: %v", runtimeCfg["WEBHOOK_URL"])
	}

	// Verify non-sensitive keys are unmasked
	if runtimeCfg["RC_USER"] != "rclone" {
		t.Fatalf("expected RC_USER to be unmasked, got: %v", runtimeCfg["RC_USER"])
	}

	// Helper tests
	if toUpperSnakeCase("LocalPath") != "LOCAL_PATH" {
		t.Fatalf("expected LOCAL_PATH, got: %s", toUpperSnakeCase("LocalPath"))
	}
	if toUpperSnakeCase("BaseDir") != "BASE_DIR" {
		t.Fatalf("expected BASE_DIR, got: %s", toUpperSnakeCase("BaseDir"))
	}
	if toUpperSnakeCase("DaemonStartupTimeoutSec") != "DAEMON_STARTUP_TIMEOUT_SEC" {
		t.Fatalf("expected DAEMON_STARTUP_TIMEOUT_SEC, got: %s", toUpperSnakeCase("DaemonStartupTimeoutSec"))
	}

	if !isKeySensitive("USER_PASSWORD") || !isKeySensitive("API_SECRET") || !isKeySensitive("AUTH_TOKEN") {
		t.Fatal("expected sensitive pattern detection to match credentials")
	}
	if isKeySensitive("LOCAL_PATH") || isKeySensitive("BASE_DIR") {
		t.Fatal("unexpected sensitive match for path keys")
	}
}

func TestGetTransferStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/stats" {
			w.WriteHeader(http.StatusOK)
			eta := 45
			data := map[string]interface{}{
				"bytes":        int64(10485760),
				"totalBytes":   int64(20971520),
				"speed":        2097152.0,
				"eta":          &eta,
				"transferring": []map[string]interface{}{{"name": "file.pdf"}},
			}
			_ = json.NewEncoder(w).Encode(data)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	rClient := client.NewRcloneClient(srv.URL, "user", "pass")
	syncSvc := NewSyncService(&config.Config{}, rClient)

	stats := syncSvc.GetTransferStats(context.Background())
	if stats == nil {
		t.Fatal("expected non-nil transfer stats")
	}
	if stats.Bytes != 10485760 || stats.Percentage != 50.0 {
		t.Fatalf("unexpected stats values: bytes=%d pct=%.1f", stats.Bytes, stats.Percentage)
	}
	if len(stats.Transferring) != 1 {
		t.Fatalf("expected 1 transferring item, got: %d", len(stats.Transferring))
	}

	syncSvcBad := NewSyncService(&config.Config{}, client.NewRcloneClient("http://127.0.0.1:1", "", ""))
	if badStats := syncSvcBad.GetTransferStats(context.Background()); badStats != nil {
		t.Fatalf("expected nil stats on connection error, got: %v", badStats)
	}
}

func TestGetCachedMetrics(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "metrics-cache-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	metricsFile := filepath.Join(tmpDir, "metrics.jsonl")
	cfg := &config.Config{MetricsFile: metricsFile}
	syncSvc := NewSyncService(cfg, nil)

	// Missing file returns empty slice
	empty := syncSvc.GetCachedMetrics(10)
	if len(empty) != 0 {
		t.Fatalf("expected 0 entries for missing file, got: %d", len(empty))
	}

	// Populate file
	line1 := `{"timestamp": 100.0, "success": true, "duration_seconds": 1.2}`
	line2 := `{"timestamp": 200.0, "success": false, "error_type": "RATE_LIMIT"}`
	_ = os.WriteFile(metricsFile, []byte(line1+"\n"+line2+"\n"), 0644)

	// First fetch parses from disk
	entries := syncSvc.GetCachedMetrics(10)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries parsed, got: %d", len(entries))
	}

	// Second fetch hits memory cache
	cached := syncSvc.GetCachedMetrics(10)
	if len(cached) != 2 {
		t.Fatalf("expected 2 entries from cache, got: %d", len(cached))
	}
}

func TestGetTelemetryPayload(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "telemetry-payload-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	notifFile := filepath.Join(tmpDir, "notification_state.json")
	_ = os.WriteFile(notifFile, []byte(`{"last_success_timestamp": 50.0, "last_error_type": "NONE"}`), 0644)

	metricsFile := filepath.Join(tmpDir, "metrics.jsonl")
	_ = os.WriteFile(metricsFile, []byte(`{"timestamp": 150.0, "success": true}`+"\n"), 0644)

	bisyncLog := filepath.Join(tmpDir, "bisync.log")
	_ = os.WriteFile(bisyncLog, []byte(`{"time":"2026-10-17T20:00:00Z","level":"info","msg":"sync started"}`+"\n"), 0644)

	cfg := &config.Config{
		BaseDir:               tmpDir,
		NotificationStateFile: notifFile,
		MetricsFile:           metricsFile,
		LogFile:               bisyncLog,
		LockFile:              filepath.Join(tmpDir, "bisync.lock"),
	}

	syncSvc := NewSyncService(cfg, nil)
	payload := syncSvc.GetTelemetryPayload(context.Background(), 10)

	if payload == nil {
		t.Fatal("expected non-nil telemetry payload")
	}

	notifState, ok := payload["notification_state"].(map[string]interface{})
	if !ok {
		t.Fatal("expected notification_state map in payload")
	}
	if notifState["last_success_timestamp"] != 150.0 {
		t.Fatalf("expected updated last_success_timestamp 150.0, got: %v", notifState["last_success_timestamp"])
	}

	logs, ok := payload["bisync_logs"].([]string)
	if !ok || len(logs) == 0 {
		t.Fatalf("expected parsed bisync_logs in payload: %v", payload["bisync_logs"])
	}
}
func TestTelemetryService_Direct(t *testing.T) {
	// Test nil client / empty config handling
	telNil := NewTelemetryService(nil, nil)
	healthOffline := telNil.GetDaemonHealth(context.Background())
	if healthOffline["status"] != "offline" {
		t.Fatalf("expected offline for nil client, got: %v", healthOffline["status"])
	}

	_, err := telNil.GetRemotesSummary(context.Background())
	if err == nil {
		t.Fatal("expected error from GetRemotesSummary on nil client")
	}

	statsNil := telNil.GetTransferStats(context.Background())
	if statsNil != nil {
		t.Fatalf("expected nil transfer stats for nil client, got: %v", statsNil)
	}

	metricsNil := telNil.GetCachedMetrics(10)
	if len(metricsNil) != 0 {
		t.Fatalf("expected empty metrics for nil config, got: %d", len(metricsNil))
	}

	cfgNil := telNil.GetRuntimeConfig()
	if len(cfgNil) != 0 {
		t.Fatalf("expected empty runtime config for nil config, got: %v", cfgNil)
	}

	// Mock server for TelemetryService
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/core/stats":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"bytes": 1000, "totalBytes": 2000, "speed": 102400.0, "transferring": []}`))
		case "/config/listremotes":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"remotes":["myremote:"]}`))
		case "/config/get":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"type":"drive"}`))
		case "/operations/about":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"total": 100000.0, "used": 40000.0, "free": 60000.0}`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	rcClient := client.NewRcloneClient(srv.URL, "user", "pass")
	cfg := &config.Config{
		RemotePath: "myremote:",
	}
	telSvc := NewTelemetryService(cfg, rcClient)

	// 1. GetDaemonHealth
	h := telSvc.GetDaemonHealth(context.Background())
	if h["status"] != "healthy" {
		t.Fatalf("expected healthy daemon status, got: %v", h["status"])
	}

	// 2. GetRemotesSummary
	summary, err := telSvc.GetRemotesSummary(context.Background())
	if err != nil {
		t.Fatalf("unexpected error from GetRemotesSummary: %v", err)
	}
	if summary.Count != 1 {
		t.Fatalf("expected 1 remote, got: %v", summary.Count)
	}
	if summary.Remotes[0]["can_public_link"] != true {
		t.Fatalf("expected can_public_link to be true for drive, got: %v", summary.Remotes[0]["can_public_link"])
	}

	// 3. GetTransferStats
	ts := telSvc.GetTransferStats(context.Background())
	if ts == nil || ts.Bytes != 1000 {
		t.Fatalf("expected 1000 bytes, got: %v", ts)
	}

	// 4. GetTelemetryPayload with isSyncing = true
	payload := telSvc.GetTelemetryPayload(context.Background(), true, 5)
	if payload["is_syncing"] != true {
		t.Fatalf("expected is_syncing true, got: %v", payload["is_syncing"])
	}
	if payload["transfer_stats"] == nil {
		t.Fatal("expected non-nil transfer_stats in payload when is_syncing is true")
	}

	// 5. GetTelemetryPayload with isSyncing = false
	payloadIdle := telSvc.GetTelemetryPayload(context.Background(), false, 5)
	if payloadIdle["is_syncing"] != false {
		t.Fatalf("expected is_syncing false, got: %v", payloadIdle["is_syncing"])
	}
	if payloadIdle["transfer_stats"] != nil {
		t.Fatalf("expected nil transfer_stats when idle, got: %v", payloadIdle["transfer_stats"])
	}

	// 6. Test GetCachedBisyncLogs caching
	tmpLogDir := t.TempDir()
	logFile := filepath.Join(tmpLogDir, "bisync_test.log")
	if err := os.WriteFile(logFile, []byte(`{"time":"2026-10-27T10:00:00Z","level":"info","msg":"sync pass 1"}`+"\n"), 0600); err != nil {
		t.Fatalf("failed to write test bisync log: %v", err)
	}
	cfg.LogFile = logFile

	cachedLogs1 := telSvc.GetCachedBisyncLogs(10)
	if len(cachedLogs1) != 1 {
		t.Fatalf("expected 1 cached log entry, got %d", len(cachedLogs1))
	}
	// Second call should return cached entry without error
	cachedLogs2 := telSvc.GetCachedBisyncLogs(10)
	if len(cachedLogs2) != 1 {
		t.Fatalf("expected 1 cached log entry on second read, got %d", len(cachedLogs2))
	}

	// 7. Verify remotes summary caching
	remotesCached, err := telSvc.GetRemotesSummaryCached(context.Background(), false)
	if err != nil || remotesCached.Count != 1 {
		t.Fatalf("expected cached remotes summary, got %+v, err: %v", remotesCached, err)
	}
}

func TestTelemetryService_ReconnectGracePeriodAndWatchdog(t *testing.T) {
	var isAlive atomic.Bool
	isAlive.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAlive.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/core/stats" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"bytes": 100}`))
		}
	}))
	defer srv.Close()

	rcClient := client.NewRcloneClient(srv.URL, "user", "pass")
	rcClient.MaxRetries = 0
	rcClient.BaseDelay = 1 * time.Millisecond
	cfg := &config.Config{}
	telSvc := NewTelemetryService(cfg, rcClient)

	// Configure a 400ms grace period for fast, reliable testing
	telSvc.SetReconnectGracePeriod(400 * time.Millisecond)

	// 1. Initial probe: daemon is healthy
	h1 := telSvc.GetDaemonHealth(context.Background())
	if h1["status"] != "healthy" {
		t.Fatalf("expected healthy, got %v", h1["status"])
	}
	if !telSvc.InReconnectGracePeriod() {
		t.Fatal("expected InReconnectGracePeriod to be true after being healthy")
	}

	// 2. Kill daemon
	isAlive.Store(false)
	telSvc.ResetDaemonHealthCache()

	// 3. Immediate probe: within 400ms grace period -> status must be "reconnecting"
	h2 := telSvc.GetDaemonHealth(context.Background())
	if h2["status"] != "reconnecting" {
		t.Fatalf("expected reconnecting within grace period, got %v", h2["status"])
	}

	// 4. Wait for grace period to expire
	time.Sleep(450 * time.Millisecond)
	telSvc.ResetDaemonHealthCache()

	// 5. Post-grace probe: status must be "offline"
	h3 := telSvc.GetDaemonHealth(context.Background())
	if h3["status"] != "offline" {
		t.Fatalf("expected offline after grace period expired, got %v", h3["status"])
	}

	// 6. Test WaitForDaemon: bring daemon back to life asynchronously
	go func() {
		time.Sleep(50 * time.Millisecond)
		isAlive.Store(true)
	}()

	recovered := telSvc.WaitForDaemon(context.Background(), 2*time.Second)
	if !recovered {
		t.Fatal("expected WaitForDaemon to recover successfully")
	}

	h4 := telSvc.GetDaemonHealth(context.Background())
	if h4["status"] != "healthy" {
		t.Fatalf("expected healthy after recovery, got %v", h4["status"])
	}
}

func TestTelemetryService_OverlayResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/config/listremotes":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"remotes":["base_remote:","base_remote_crypt:","base_remote_hasher:"]}`))
		case "/config/get":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			name := req["name"]
			w.WriteHeader(http.StatusOK)
			switch name {
			case "base_remote":
				_, _ = w.Write([]byte(`{"type":"local"}`))
			case "base_remote_crypt":
				_, _ = w.Write([]byte(`{"type":"crypt","remote":"base_remote:vault"}`))
			case "base_remote_hasher":
				_, _ = w.Write([]byte(`{"type":"hasher","remote":"base_remote_crypt:"}`))
			default:
				_, _ = w.Write([]byte(`{"type":"generic"}`))
			}
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	rcClient := client.NewRcloneClient(srv.URL, "user", "pass")
	telSvc := NewTelemetryService(&config.Config{}, rcClient)

	summary, err := telSvc.GetRemotesSummaryCached(context.Background(), true)
	if err != nil {
		t.Fatalf("unexpected error getting remotes summary: %v", err)
	}

	if summary.Count != 3 {
		t.Fatalf("expected 3 remotes, got %d", summary.Count)
	}

	remotesByName := make(map[string]map[string]interface{})
	for _, rem := range summary.Remotes {
		if name, ok := rem["name"].(string); ok {
			remotesByName[name] = rem
		}
	}

	// 1. Check base remote: should have crypt_overlay attached
	base := remotesByName["base_remote"]
	if base == nil {
		t.Fatal("missing base_remote in telemetry")
	}
	if cryptOverlay, _ := base["crypt_overlay"].(string); cryptOverlay != "base_remote_crypt" {
		t.Fatalf("expected crypt_overlay 'base_remote_crypt', got %v", base["crypt_overlay"])
	}

	// 2. Check crypt overlay: should link to underlying remote base_remote and have hasher_overlay attached
	crypt := remotesByName["base_remote_crypt"]
	if crypt == nil {
		t.Fatal("missing base_remote_crypt in telemetry")
	}
	if underRemote, _ := crypt["underlying_remote"].(string); underRemote != "base_remote" {
		t.Fatalf("expected underlying_remote 'base_remote', got %v", crypt["underlying_remote"])
	}
	if underPath, _ := crypt["underlying_path"].(string); underPath != "base_remote:vault" {
		t.Fatalf("expected underlying_path 'base_remote:vault', got %v", crypt["underlying_path"])
	}
	if hasherOverlay, _ := crypt["hasher_overlay"].(string); hasherOverlay != "base_remote_hasher" {
		t.Fatalf("expected hasher_overlay 'base_remote_hasher', got %v", crypt["hasher_overlay"])
	}

	// 3. Check hasher overlay: should link to underlying remote base_remote_crypt
	hasher := remotesByName["base_remote_hasher"]
	if hasher == nil {
		t.Fatal("missing base_remote_hasher in telemetry")
	}
	if underRemote, _ := hasher["underlying_remote"].(string); underRemote != "base_remote_crypt" {
		t.Fatalf("expected underlying_remote 'base_remote_crypt', got %v", hasher["underlying_remote"])
	}
}

func TestTelemetryService_GetCachedMetrics_RespectsLinesCount(t *testing.T) {
	tmpDir := t.TempDir()
	metricsPath := filepath.Join(tmpDir, "metrics.jsonl")

	var sb strings.Builder
	for i := 1; i <= 50; i++ {
		sb.WriteString(fmt.Sprintf(`{"index": %d, "timestamp": %d}`+"\n", i, 1000+i))
	}
	if err := os.WriteFile(metricsPath, []byte(sb.String()), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{MetricsFile: metricsPath}
	telSvc := NewTelemetryService(cfg, nil)

	// Fetch 10 metrics
	m10 := telSvc.GetCachedMetrics(10)
	if len(m10) != 10 {
		t.Fatalf("expected 10 metrics, got %d", len(m10))
	}

	// Fetch 30 metrics - must NOT return cached 10-item slice
	m30 := telSvc.GetCachedMetrics(30)
	if len(m30) != 30 {
		t.Fatalf("expected 30 metrics, got %d (cache key collision with 10)", len(m30))
	}
}
