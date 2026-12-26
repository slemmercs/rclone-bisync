package server

import (
	"bytes"
	"embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestConfigEndpoints_GetAndUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		EnvFilePath: filepath.Join(tmpDir, "bisync.env"),
		GlobalDefaults: config.GlobalDefaults{
			MaxDelete:        40,
			CanaryValidation: true,
			ConflictResolve:  "newer",
			CompareMode:      "modtime",
			RemoveEmptyDirs:  true,
			CreateEmptyDirs:  true,
		},
		JobPollInitialSleepSec:  3,
		JobPollMaxSleepSec:      15,
		JobTimeoutSeconds:       1200,
		LockStaleTimeoutSeconds: 2400,
		RateLimitBackoffHours:   2,
		WebhookURL:              "https://example.com/webhook",
		WatchdogPingURL:         "https://example.com/watchdog",
	}

	srv := NewServer(cfg, nil, embed.FS{})

	// 1. GET /api/config
	reqGet, _ := http.NewRequest("GET", "/api/config", nil)
	recGet := httptest.NewRecorder()
	srv.ServeHTTP(recGet, reqGet)

	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/config, got %d", recGet.Code)
	}

	var getResp GlobalConfigResponse
	if err := json.NewDecoder(recGet.Body).Decode(&getResp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if getResp.GlobalDefaults.MaxDelete != 40 || getResp.Daemon.JobTimeoutSeconds != 1200 {
		t.Fatalf("unexpected GET config values: %+v", getResp)
	}
	if getResp.Notifications.WebhookURL != "********" && getResp.Notifications.WebhookURL != "https://example.com/webhook" {
		t.Fatalf("unexpected webhook url: %s", getResp.Notifications.WebhookURL)
	}

	// 2. PUT /api/config with valid update
	newMaxDel := 25
	updatePayload := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete:        &newMaxDel,
			CanaryValidation: models.Ptr(false),
			ConflictResolve:  models.Ptr("larger"),
			CompareMode:      models.Ptr("checksum"),
			CustomFlags:      models.Ptr("--tpslimit 10 --checkers 8"),
		},
		Daemon: &models.ConfigDaemonPatch{
			JobTimeoutSeconds: models.Ptr(3600),
		},
		Notifications: &models.ConfigNotificationPatch{
			WebhookURL: models.Ptr("https://example.com/new-webhook"),
		},
	}
	body, _ := json.Marshal(updatePayload)
	reqPut, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(body))
	reqPut.Header.Set("X-Dashboard-Request", "1")
	reqPut.Header.Set("Origin", "http://localhost:5572")
	recPut := httptest.NewRecorder()
	srv.ServeHTTP(recPut, reqPut)

	if recPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT /api/config, got %d: %s", recPut.Code, recPut.Body.String())
	}

	var putResp GlobalConfigResponse
	if err := json.NewDecoder(recPut.Body).Decode(&putResp); err != nil {
		t.Fatalf("failed to decode put response: %v", err)
	}
	if putResp.GlobalDefaults.MaxDelete != 25 || putResp.GlobalDefaults.ConflictResolve != "larger" || putResp.GlobalDefaults.CustomFlags != "--tpslimit 10 --checkers 8" {
		t.Fatalf("expected updated global defaults, got %+v", putResp.GlobalDefaults)
	}
	if putResp.Daemon.JobTimeoutSeconds != 3600 {
		t.Fatalf("expected updated job timeout 3600, got %d", putResp.Daemon.JobTimeoutSeconds)
	}
	if putResp.Notifications.WebhookURL != "********" && putResp.Notifications.WebhookURL != "https://example.com/new-webhook" {
		t.Fatalf("expected updated webhook url, got %s", putResp.Notifications.WebhookURL)
	}

	// 3. PUT /api/config with invalid MaxDelete (150 > 100) -> 400 Bad Request
	invalidPayload := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete: models.Ptr(150),
		},
	}
	badBody, _ := json.Marshal(invalidPayload)
	reqBad, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(badBody))
	reqBad.Header.Set("X-Dashboard-Request", "1")
	reqBad.Header.Set("Origin", "http://localhost:5572")
	recBad := httptest.NewRecorder()
	srv.ServeHTTP(recBad, reqBad)

	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for max_delete > 100, got %d", recBad.Code)
	}

	// 4. PUT /api/config with CompareMode size,modtime,checksum -> 200 OK
	cmp3WayPayload := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete:   models.Ptr(30),
			CompareMode: models.Ptr("size,modtime,checksum"),
		},
	}
	cmp3Body, _ := json.Marshal(cmp3WayPayload)
	reqCmp3, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(cmp3Body))
	reqCmp3.Header.Set("X-Dashboard-Request", "1")
	reqCmp3.Header.Set("Origin", "http://localhost:5572")
	recCmp3 := httptest.NewRecorder()
	srv.ServeHTTP(recCmp3, reqCmp3)

	if recCmp3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for compare_mode 'size,modtime,checksum', got %d: %s", recCmp3.Code, recCmp3.Body.String())
	}
}

func TestConfigEndpoints_BidirectionalEnvPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "bisync.env")
	initialContent := `# Initial Bisync Environment
LOCAL_PATH=~/initial_local
REMOTE_PATH=initial_remote:
JOB_TIMEOUT_SECONDS=1800
MAX_LOG_SIZE_MB=5
DEBUG_MODE=false
`
	if err := os.WriteFile(envPath, []byte(initialContent), 0644); err != nil {
		t.Fatalf("failed to write initial bisync.env: %v", err)
	}

	cfg := &config.Config{
		EnvFilePath: envPath,
		LocalPath:   "~/initial_local",
		RemotePath:  "initial_remote:",
		GlobalDefaults: config.GlobalDefaults{
			MaxDelete:        50,
			CanaryValidation: true,
			ConflictResolve:  "newer",
			CompareMode:      "size,modtime",
		},
		JobTimeoutSeconds: 1800,
		MaxLogSizeMB:      5,
		DebugMode:         false,
	}

	srv := NewServer(cfg, nil, embed.FS{})

	// 1. PUT update spanning all sections
	updatePayload := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete:          models.Ptr(35),
			CanaryValidation:   models.Ptr(true),
			ConflictResolve:    models.Ptr("larger"),
			CompareMode:        models.Ptr("checksum"),
			DefaultLocalPath:   models.Ptr("~/updated_local"),
			DefaultRemotePath:  models.Ptr("updated_remote:"),
			CustomFlags:        models.Ptr("--tpslimit 12"),
			LockExplorerRemote: models.Ptr(true),
		},
		Daemon: &models.ConfigDaemonPatch{
			JobTimeoutSeconds:       models.Ptr(2400),
			LockStaleTimeoutSeconds: models.Ptr(7200),
			RateLimitBackoffHours:   models.Ptr(2.5),
		},
		Logging: &models.ConfigLoggingPatch{
			MaxLogSizeMB:   models.Ptr(10),
			LogBackupCount: models.Ptr(8),
		},
		Cleanup: &models.ConfigCleanupPatch{
			FilesToCleanup: models.Ptr("*.tmp, *.conflict"),
		},
		Telemetry: &models.ConfigTelemetryPatch{
			EnableMetrics:     models.Ptr(true),
			MetricsMaxEntries: models.Ptr(5000),
			MetricsMaxBackups: models.Ptr(10),
		},
		Notifications: &models.ConfigNotificationPatch{
			AppName:            models.Ptr("Bisync Fleet Manager"),
			SuccessIntervalMin: models.Ptr(45.0),
			ErrorRepeatHours:   models.Ptr(12.0),
			WebhookURL:         models.Ptr("https://example.com/alerts"),
		},
		Features: &models.ConfigFeaturePatch{
			DebugMode:          models.Ptr(true),
			MCPReadOnly:        models.Ptr(true),
			StaleLockDetection: models.Ptr(true),
		},
	}

	body, _ := json.Marshal(updatePayload)
	reqPut, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(body))
	reqPut.Header.Set("X-Dashboard-Request", "1")
	reqPut.Header.Set("Origin", "http://localhost:5572")
	recPut := httptest.NewRecorder()
	srv.ServeHTTP(recPut, reqPut)

	if recPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from PUT /api/config, got %d: %s", recPut.Code, recPut.Body.String())
	}

	var resp GlobalConfigResponse
	if err := json.NewDecoder(recPut.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.GlobalDefaults.MaxDelete != 35 || resp.GlobalDefaults.DefaultLocalPath != "~/updated_local" {
		t.Fatalf("unexpected response defaults: %+v", resp.GlobalDefaults)
	}
	if resp.Logging.MaxLogSizeMB != 10 || resp.Cleanup.FilesToCleanup != "*.tmp, *.conflict" {
		t.Fatalf("unexpected logging/cleanup response: %+v, %+v", resp.Logging, resp.Cleanup)
	}
	if !resp.Features.DebugMode || !resp.Features.MCPReadOnly {
		t.Fatalf("unexpected features response: %+v", resp.Features)
	}

	// 2. Verify disk persistence: parse bisync.env directly
	parsed, err := config.ParseEnvFile(envPath)
	if err != nil {
		t.Fatalf("failed to parse updated bisync.env: %v", err)
	}

	if parsed["LOCAL_PATH"] != "~/updated_local" {
		t.Errorf("expected LOCAL_PATH=~/updated_local, got %q", parsed["LOCAL_PATH"])
	}
	if parsed["REMOTE_PATH"] != "updated_remote:" {
		t.Errorf("expected REMOTE_PATH=updated_remote:, got %q", parsed["REMOTE_PATH"])
	}
	if parsed["GLOBAL_MAX_DELETE"] != "35" {
		t.Errorf("expected GLOBAL_MAX_DELETE=35, got %q", parsed["GLOBAL_MAX_DELETE"])
	}
	if parsed["GLOBAL_CONFLICT_RESOLVE"] != "larger" {
		t.Errorf("expected GLOBAL_CONFLICT_RESOLVE=larger, got %q", parsed["GLOBAL_CONFLICT_RESOLVE"])
	}
	if parsed["JOB_TIMEOUT_SECONDS"] != "2400" {
		t.Errorf("expected JOB_TIMEOUT_SECONDS=2400, got %q", parsed["JOB_TIMEOUT_SECONDS"])
	}
	if parsed["MAX_LOG_SIZE_MB"] != "10" {
		t.Errorf("expected MAX_LOG_SIZE_MB=10, got %q", parsed["MAX_LOG_SIZE_MB"])
	}
	if parsed["FILES_TO_CLEANUP"] != "*.tmp, *.conflict" {
		t.Errorf("expected FILES_TO_CLEANUP=*.tmp, *.conflict, got %q", parsed["FILES_TO_CLEANUP"])
	}
	if parsed["ENABLE_METRICS"] != "true" {
		t.Errorf("expected ENABLE_METRICS=true, got %q", parsed["ENABLE_METRICS"])
	}
	if parsed["NOTIFICATION_APP_NAME"] != "Bisync Fleet Manager" {
		t.Errorf("expected NOTIFICATION_APP_NAME='Bisync Fleet Manager', got %q", parsed["NOTIFICATION_APP_NAME"])
	}
	if parsed["DEBUG_MODE"] != "true" {
		t.Errorf("expected DEBUG_MODE=true, got %q", parsed["DEBUG_MODE"])
	}
	if parsed["MCP_READ_ONLY"] != "true" {
		t.Errorf("expected MCP_READ_ONLY=true, got %q", parsed["MCP_READ_ONLY"])
	}
}

func TestConfigEndpoints_PartialUpdatesAndOmittedFields(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "bisync.env")
	cfg := &config.Config{
		EnvFilePath: envPath,
		LocalPath:   "/original/local",
		RemotePath:  "remote:original",
		GlobalDefaults: config.GlobalDefaults{
			MaxDelete:          45,
			CanaryValidation:   true,
			ConflictResolve:    "newer",
			CompareMode:        "size,modtime",
			RemoveEmptyDirs:    true,
			CreateEmptyDirs:    true,
			LockExplorerRemote: true,
			CustomFlags:        "--checkers 4",
		},
		JobTimeoutSeconds:       1800,
		LockStaleTimeoutSeconds: 3600,
		MaxLogSizeMB:            5,
		LogBackupCount:          3,
		FilesToCleanup:          []string{"*.bak"},
		EnableMetrics:           true,
		DebugMode:               false,
	}

	srv := NewServer(cfg, nil, embed.FS{})

	// Partial update changing only max_delete and job_timeout_seconds
	// All other fields omitted (nil pointers)
	patchReq := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete: models.Ptr(20),
		},
		Daemon: &models.ConfigDaemonPatch{
			JobTimeoutSeconds: models.Ptr(900),
		},
	}

	body, _ := json.Marshal(patchReq)
	req, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(body))
	req.Header.Set("X-Dashboard-Request", "1")
	req.Header.Set("Origin", "http://localhost:5572")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify omitted fields were retained on in-memory srv.Config
	srv.configMu.RLock()
	if srv.Config.GlobalDefaults.MaxDelete != 20 {
		t.Errorf("expected MaxDelete=20, got %d", srv.Config.GlobalDefaults.MaxDelete)
	}
	if !srv.Config.GlobalDefaults.CanaryValidation {
		t.Error("expected CanaryValidation=true retained, got false")
	}
	if srv.Config.GlobalDefaults.ConflictResolve != "newer" {
		t.Errorf("expected ConflictResolve=newer retained, got %s", srv.Config.GlobalDefaults.ConflictResolve)
	}
	if srv.Config.GlobalDefaults.CompareMode != "size,modtime" {
		t.Errorf("expected CompareMode=size,modtime retained, got %s", srv.Config.GlobalDefaults.CompareMode)
	}
	if !srv.Config.GlobalDefaults.RemoveEmptyDirs || !srv.Config.GlobalDefaults.CreateEmptyDirs {
		t.Error("expected RemoveEmptyDirs and CreateEmptyDirs retained as true")
	}
	if srv.Config.JobTimeoutSeconds != 900 {
		t.Errorf("expected JobTimeoutSeconds=900, got %d", srv.Config.JobTimeoutSeconds)
	}
	if srv.Config.LockStaleTimeoutSeconds != 3600 {
		t.Errorf("expected LockStaleTimeoutSeconds=3600 retained, got %d", srv.Config.LockStaleTimeoutSeconds)
	}
	if srv.Config.MaxLogSizeMB != 5 || srv.Config.LogBackupCount != 3 {
		t.Errorf("expected logging retained, got MB=%d, backups=%d", srv.Config.MaxLogSizeMB, srv.Config.LogBackupCount)
	}
	srv.configMu.RUnlock()
}

func TestConfigEndpoints_DisallowUnknownFields(t *testing.T) {
	srv := NewServer(&config.Config{}, nil, embed.FS{})

	body := []byte(`{"global_defaults":{"unknown_rogue_field":123}}`)
	req, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(body))
	req.Header.Set("X-Dashboard-Request", "1")
	req.Header.Set("Origin", "http://localhost:5572")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unknown field, got %d", rec.Code)
	}
}

func TestConfigEndpoints_AuditLoggingOnUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	auditDBPath := filepath.Join(tmpDir, "audit.db")
	db, err := audit.OpenDB(auditDBPath)
	if err != nil {
		t.Fatalf("failed to open audit db: %v", err)
	}
	defer db.Close()

	auditSvc := services.NewAuditService(db, nil)
	auditSvc.DBPath = auditDBPath

	cfg := &config.Config{
		EnvFilePath: filepath.Join(tmpDir, "bisync.env"),
		GlobalDefaults: config.GlobalDefaults{
			MaxDelete: 50,
		},
	}
	srv := NewServer(cfg, nil, embed.FS{})
	srv.AuditService = auditSvc

	updateReq := UpdateConfigRequest{
		GlobalDefaults: &models.GlobalDefaultsPatch{
			MaxDelete: models.Ptr(33),
		},
	}
	body, _ := json.Marshal(updateReq)
	req, _ := http.NewRequest("PUT", "/api/config", bytes.NewBuffer(body))
	req.Header.Set("X-Dashboard-Request", "1")
	req.Header.Set("Origin", "http://localhost:5572")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	records, total, err := auditSvc.Query(audit.Filter{Action: audit.ActionConfigUpdated})
	if err != nil {
		t.Fatalf("failed to query audit records: %v", err)
	}
	if total != 0 || len(records) != 0 {
		t.Fatalf("expected 0 CONFIG_UPDATED audit records (mutation-only ledger), got total=%d, len=%d", total, len(records))
	}
}

func TestConfigEndpoints_PersistErrorRedactsPath(t *testing.T) {
	// Point EnvFilePath at an existing directory so persisting fails without leaking its path.
	envDir := t.TempDir()
	srv := NewServer(&config.Config{EnvFilePath: envDir}, nil, embed.FS{})

	body := []byte(`{"global_defaults":{"max_delete":25}}`)
	req := httptest.NewRequest(http.MethodPut, "/api/config", bytes.NewBuffer(body))
	req.Header.Set("X-Dashboard-Request", "1")
	req.Header.Set("Origin", "http://localhost:5572")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error, got %d (%s)", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(envDir)) {
		t.Fatalf("response leaked host filesystem path %q: %s", envDir, rec.Body.String())
	}
}

func TestConfigEndpoints_ServicePointerPropagationAndValidation_Race(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, "bisync.env")
	cfg := &config.Config{
		EnvFilePath: envPath,
		LocalPath:   "/original/local",
		RemotePath:  "remote:original",
		GlobalDefaults: config.GlobalDefaults{
			MaxDelete: 50,
		},
		DashboardAPIKey: "",
	}

	srv := NewServer(cfg, nil, embed.FS{})

	// 1. Validation tests
	invalidCases := []struct {
		name    string
		payload UpdateConfigRequest
	}{
		{
			name: "local path traversal",
			payload: UpdateConfigRequest{
				GlobalDefaults: &models.GlobalDefaultsPatch{
					DefaultLocalPath: models.Ptr("../outside"),
				},
			},
		},
		{
			name: "local path leading flag",
			payload: UpdateConfigRequest{
				GlobalDefaults: &models.GlobalDefaultsPatch{
					DefaultLocalPath: models.Ptr("--inject-flag"),
				},
			},
		},
		{
			name: "remote path traversal",
			payload: UpdateConfigRequest{
				GlobalDefaults: &models.GlobalDefaultsPatch{
					DefaultRemotePath: models.Ptr("remote:../outside"),
				},
			},
		},
		{
			name: "remote path leading flag",
			payload: UpdateConfigRequest{
				GlobalDefaults: &models.GlobalDefaultsPatch{
					DefaultRemotePath: models.Ptr("-flag:path"),
				},
			},
		},
		{
			name: "invalid webhook scheme",
			payload: UpdateConfigRequest{
				Notifications: &models.ConfigNotificationPatch{
					WebhookURL: models.Ptr("javascript:alert(1)"),
				},
			},
		},
		{
			name: "invalid watchdog scheme",
			payload: UpdateConfigRequest{
				Notifications: &models.ConfigNotificationPatch{
					WatchdogPingURL: models.Ptr("ftp://example.com/ping"),
				},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(tc.payload)
			req := httptest.NewRequest(http.MethodPut, "/api/config", bytes.NewBuffer(b))
			req.Header.Set("X-Dashboard-Request", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}

	// 2. Concurrency test under -race: continuous GETs while PUT /api/config propagates pointer updates
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
			}
		}
	}()

	for i := 0; i < 20; i++ {
		patch := UpdateConfigRequest{
			GlobalDefaults: &models.GlobalDefaultsPatch{
				MaxDelete: models.Ptr(10 + (i % 40)),
			},
			Features: &models.ConfigFeaturePatch{
				DebugMode: models.Ptr(i%2 == 0),
			},
		}
		b, _ := json.Marshal(patch)
		req := httptest.NewRequest(http.MethodPut, "/api/config", bytes.NewBuffer(b))
		req.Header.Set("X-Dashboard-Request", "1")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("iteration %d: expected 200 OK, got %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	close(done)

	// Verify propagation across server and container
	if srv.Container == nil || srv.Container.GetConfig() == nil {
		t.Fatal("expected container config to be populated")
	}
	if srv.Container.GetConfig().GlobalDefaults.MaxDelete != srv.currentConfig().GlobalDefaults.MaxDelete {
		t.Fatalf("expected container config to match server config: %d vs %d",
			srv.Container.GetConfig().GlobalDefaults.MaxDelete, srv.currentConfig().GlobalDefaults.MaxDelete)
	}
}

func TestConfigUpdateSections_NotificationsAndDaemon(t *testing.T) {
	cfg := &config.Config{
		WebhookURL:      "https://keep.example/hook",
		WatchdogPingURL: "https://keep.example/ping",
		WebhookURLs:     "discord://keep",
		WebhookHeaders:  `{"X-Keep":"1"}`,
	}
	env := make(map[string]string)

	// Nil patches are no-ops.
	applyDaemonPatch(cfg, nil, env)
	if err := applyNotificationsPatch(cfg, nil, env); err != nil {
		t.Fatalf("nil notifications patch: %v", err)
	}

	applyDaemonPatch(cfg, &models.ConfigDaemonPatch{
		JobPollInitialSleepSec:     models.Ptr(2.5),
		JobPollMaxSleepSec:         models.Ptr(30.0),
		JobPollBackoffMultiplier:   models.Ptr(1.5),
		CheckStaleLocks:            models.Ptr(true),
		RateLimitRetryAfterBackoff: models.Ptr(true),
	}, env)
	if cfg.JobPollInitialSleepSec != 2.5 || cfg.JobPollMaxSleepSec != 30 || cfg.JobPollBackoffMultiplier != 1.5 ||
		!cfg.CheckStaleLocks || !cfg.RateLimitRetryAfterBackoff {
		t.Fatalf("daemon patch not applied: %+v", cfg)
	}

	// Masked placeholders preserve existing secret values.
	err := applyNotificationsPatch(cfg, &models.ConfigNotificationPatch{
		WebhookURL:         models.Ptr("********"),
		WatchdogPingURL:    models.Ptr("********"),
		WebhookURLs:        models.Ptr("********"),
		WebhookHeaders:     models.Ptr("********"),
		WebhookTimeoutSec:  models.Ptr(120), // clamped to 30
		WebhookMode:        models.Ptr(""),
		WebhookTag:         models.Ptr("ops"),
		WebhookFormat:      models.Ptr(""),
		WebhookTemplate:    models.Ptr(`{"msg":"{{json .Message}}"}`),
		WatchdogTimeoutSec: models.Ptr(15),
	}, env)
	if err != nil {
		t.Fatalf("unexpected notifications patch error: %v", err)
	}
	if cfg.WebhookURL != "https://keep.example/hook" || cfg.WatchdogPingURL != "https://keep.example/ping" ||
		cfg.WebhookURLs != "discord://keep" || cfg.WebhookHeaders != `{"X-Keep":"1"}` {
		t.Fatalf("masked secrets were overwritten: url=%q ping=%q urls=%q headers=%q",
			cfg.WebhookURL, cfg.WatchdogPingURL, cfg.WebhookURLs, cfg.WebhookHeaders)
	}
	if cfg.WebhookTimeoutSec != 30 || cfg.WebhookMode != "apprise" || cfg.WebhookFormat != "text" ||
		cfg.WebhookTag != "ops" || cfg.WatchdogTimeoutSec != 15 {
		t.Fatalf("unexpected normalized webhook fields: %+v", cfg)
	}

	// Empty strings clear URLs; valid values update them.
	if err := applyNotificationsPatch(cfg, &models.ConfigNotificationPatch{
		WebhookURL:      models.Ptr(""),
		WatchdogPingURL: models.Ptr("https://ping.example/ok"),
		WebhookURLs:     models.Ptr("ntfy://topic"),
		WebhookHeaders:  models.Ptr(`{"Authorization":"Bearer tok"}`),
		WebhookMode:     models.Ptr("custom"),
		WebhookFormat:   models.Ptr("markdown"),
	}, env); err != nil {
		t.Fatalf("unexpected valid update error: %v", err)
	}
	if cfg.WebhookURL != "" || cfg.WatchdogPingURL != "https://ping.example/ok" ||
		cfg.WebhookMode != "custom" || cfg.WebhookFormat != "markdown" {
		t.Fatalf("unexpected updated fields: %+v", cfg)
	}
	if err := applyNotificationsPatch(cfg, &models.ConfigNotificationPatch{
		WatchdogPingURL: models.Ptr(""),
	}, env); err != nil || cfg.WatchdogPingURL != "" {
		t.Fatalf("expected WatchdogPingURL cleared, got %q (err=%v)", cfg.WatchdogPingURL, err)
	}

	// Validation error branches.
	badPatches := []models.ConfigNotificationPatch{
		{WebhookMode: models.Ptr("sms")},
		{WebhookFormat: models.Ptr("xml")},
		{WebhookHeaders: models.Ptr("{not-json")},
		{WebhookTemplate: models.Ptr("{{.Unclosed")},
	}
	for _, bp := range badPatches {
		if err := applyNotificationsPatch(cfg, &bp, env); err == nil {
			t.Fatalf("expected validation error for patch %+v", bp)
		}
	}
}

func TestApplyDaemonPatch_MinFreeSpaceValidation(t *testing.T) {
	cfg := &config.Config{MinFreeSpaceGB: 5}
	env := map[string]string{}

	if err := applyDaemonPatch(cfg, &models.ConfigDaemonPatch{
		MinFreeSpaceGB: models.Ptr(-1.0),
	}, env); err == nil {
		t.Fatalf("expected error for negative min_free_space_gb")
	}
	if err := applyDaemonPatch(cfg, &models.ConfigDaemonPatch{
		MinFreeSpaceGB: models.Ptr(1e12),
	}, env); err == nil {
		t.Fatalf("expected error for overflow min_free_space_gb")
	}
	if cfg.MinFreeSpaceGB != 5 {
		t.Fatalf("expected existing MinFreeSpaceGB preserved on error, got %v", cfg.MinFreeSpaceGB)
	}

	if err := applyDaemonPatch(cfg, &models.ConfigDaemonPatch{
		MinFreeSpaceGB: models.Ptr(12.5),
	}, env); err != nil {
		t.Fatalf("unexpected error for valid min_free_space_gb: %v", err)
	}
	if cfg.MinFreeSpaceGB != 12.5 || env["MIN_FREE_SPACE_GB"] != "12.5" {
		t.Fatalf("expected MinFreeSpaceGB updated to 12.5, got cfg=%v env=%q", cfg.MinFreeSpaceGB, env["MIN_FREE_SPACE_GB"])
	}
}
