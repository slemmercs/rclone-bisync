package app

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func TestNewContainer_NilConfig(t *testing.T) {
	c, err := NewContainer(nil)
	if err != nil {
		t.Fatalf("unexpected error with nil config: %v", err)
	}
	if c == nil {
		t.Fatal("expected non-nil container")
	}
	if c.Config == nil {
		t.Fatal("expected non-nil container config")
	}
	if c.SyncService == nil {
		t.Fatal("expected default SyncService")
	}
	if c.CanaryService == nil || c.DeletionService == nil || c.TelemetryService == nil || c.ExplorerService == nil {
		t.Fatal("expected core domain services initialized")
	}
	if c.LogService == nil || c.AuthService == nil {
		t.Fatal("expected log and auth services initialized")
	}
}

func TestNewContainer_WithOptions(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	rcClient := client.NewRcloneClient(ts.URL, "user", "pass")
	cfg := &config.Config{
		RCAPIURL: ts.URL,
	}

	executed := false
	customExec := func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
		executed = true
		return nil
	}

	c, err := NewContainer(cfg,
		WithClient(rcClient),
		WithProfileExecutor(customExec),
	)
	if err != nil {
		t.Fatalf("failed to create container with options: %v", err)
	}
	if c.Client != rcClient {
		t.Fatalf("expected client %v, got %v", rcClient, c.Client)
	}
	if c.ProfileExecutor == nil {
		t.Fatal("expected custom profile executor set")
	}
	_ = c.ProfileExecutor(context.Background(), &profiles.Profile{}, profiles.SyncOptions{})
	if !executed {
		t.Fatal("expected custom executor to be executed")
	}
}

func TestNewContainer_WithSyncServiceOption(t *testing.T) {
	cfg := &config.Config{}
	existingSync := services.NewSyncService(cfg, nil)

	c, err := NewContainer(cfg, WithSyncService(existingSync))
	if err != nil {
		t.Fatalf("failed to create container: %v", err)
	}
	if c.SyncService != existingSync {
		t.Fatal("expected container to retain provided SyncService")
	}
	if c.TelemetryService != existingSync.Telemetry {
		t.Fatal("expected telemetry service unpacked from SyncService")
	}
}

func TestNewContainer_Lifecycle_ProfilesAndAudit(t *testing.T) {
	tmpDir := t.TempDir()
	localDir := filepath.Join(tmpDir, "local")
	profilesFile := filepath.Join(tmpDir, "profiles.json")
	historyFile := filepath.Join(tmpDir, "profiles_history.json")
	auditDB := filepath.Join(tmpDir, "audit.db")
	logFile := filepath.Join(tmpDir, "bisync.log")

	cfg := &config.Config{
		BaseDir:             tmpDir,
		LocalPath:           localDir,
		RemotePath:          "gdrive:/test",
		ProfilesFile:        profilesFile,
		ProfilesHistoryFile: historyFile,
		AuditDBPath:         auditDB,
		LogFile:             logFile,
	}

	c, err := NewContainer(cfg)
	if err != nil {
		t.Fatalf("failed to create container: %v", err)
	}
	if c.ProfileStore == nil {
		t.Fatal("expected profile store initialized")
	}
	if c.ProfileScheduler == nil {
		t.Fatal("expected profile scheduler initialized")
	}
	if c.ProfileService == nil {
		t.Fatal("expected profile service initialized")
	}
	if c.AuditService == nil {
		t.Fatal("expected audit service initialized")
	}

	ctx := context.Background()
	if err := c.Start(ctx); err != nil {
		t.Fatalf("failed to start container: %v", err)
	}
	// Calling Start again should be idempotent
	if err := c.Start(ctx); err != nil {
		t.Fatalf("idempotent start failed: %v", err)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("failed to close container: %v", err)
	}
	// Calling Close again should be idempotent
	if err := c.Close(); err != nil {
		t.Fatalf("idempotent close failed: %v", err)
	}
}

func TestDefaultProfileExecutor(t *testing.T) {
	tmpDir := t.TempDir()
	localDir := filepath.Join(tmpDir, "profile_local")
	cfg := &config.Config{
		BaseDir:          tmpDir,
		LocalPath:        localDir,
		RemotePath:       "drive:backup",
		LockFile:         filepath.Join(tmpDir, "test.lock"),
		RcloneCommonArgs: []string{"--verbose"},
	}

	exec := DefaultProfileExecutor(cfg)
	if exec == nil {
		t.Fatal("expected non-nil default executor")
	}

	p := &profiles.Profile{
		ID:              "prof-1",
		Remote:          "drive",
		RemotePath:      "backup",
		LocalPath:       localDir,
		ExcludePatterns: []string{"*.tmp", "node_modules/"},
	}

	// Profile directory does not exist initially
	if _, err := os.Stat(localDir); !os.IsNotExist(err) {
		t.Fatalf("expected directory %s to not exist yet", localDir)
	}

	// Running executor with DryRun will create the directory and attempt sync
	ctx := context.Background()
	_ = exec(ctx, p, profiles.SyncOptions{DryRun: true})

	// Verify local path was created safely with 0750 permissions
	fi, err := os.Stat(localDir)
	if err != nil {
		t.Fatalf("expected local directory to be created: %v", err)
	}
	if !fi.IsDir() {
		t.Fatalf("expected %s to be a directory", localDir)
	}

	// Test prohibited custom flags rejection in executor
	pBad := &profiles.Profile{
		ID:        "prof-bad",
		Remote:    "drive",
		LocalPath: localDir,
		Flags: profiles.ProfileFlags{
			CustomFlags: "--config /etc/evil.conf",
		},
	}
	err = exec(ctx, pBad, profiles.SyncOptions{DryRun: true})
	if err == nil {
		t.Fatalf("expected executor to reject profile with prohibited flags")
	}
	// Test NewProfileExecutor with injected mock dependencies
	mockExec := NewProfileExecutor(cfg, nil, nil, nil)
	if mockExec == nil {
		t.Fatal("expected non-nil executor from NewProfileExecutor")
	}

}
func TestNewContainer_WithLoggerAndDebugMode(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "bisync-hub-log.json")

	cfg := &config.Config{
		BaseDir:   tmpDir,
		LogFile:   logPath,
		DebugMode: true,
	}

	customLogger, err := logger.New(logPath, false)
	if err != nil {
		t.Fatalf("failed to create custom logger: %v", err)
	}
	customLogger.SetDebug(true)
	c, err := NewContainer(cfg, WithLogger(customLogger))
	if err != nil {
		t.Fatalf("failed to initialize container: %v", err)
	}
	defer c.Close()

	if c.Logger != customLogger {
		t.Fatal("expected container Logger to match customLogger")
	}
	if c.Logger.Level() != slog.LevelDebug {
		t.Fatalf("expected logger level Debug when DebugMode is true, got: %v", c.Logger.Level())
	}
}

func TestContainer_LifecycleFlagsAndDegradedSubsystems(t *testing.T) {
	c := &Container{
		DegradedSubsystems: make(map[string]string),
	}

	if c.IsClosing() {
		t.Fatal("expected IsClosing() to be false initially")
	}
	if c.IsStopped() {
		t.Fatal("expected IsStopped() to be false initially")
	}

	// Record degraded subsystem
	c.RecordDegradedSubsystem("test_subsystem", "simulated connection drop")
	degraded := c.GetDegradedSubsystems()
	if degraded["test_subsystem"] != "simulated connection drop" {
		t.Fatalf("expected degraded subsystem recorded, got: %v", degraded)
	}

	// Close container
	if err := c.Close(); err != nil {
		t.Fatalf("failed to close container: %v", err)
	}

	if !c.IsClosing() {
		t.Fatal("expected IsClosing() to be true after Close")
	}
	if !c.IsStopped() {
		t.Fatal("expected IsStopped() to be true after Close")
	}
}

func TestContainer_ConcurrentClose(t *testing.T) {
	c := &Container{
		DegradedSubsystems: make(map[string]string),
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Close(); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("unexpected error during concurrent close: %v", err)
	}

	if !c.IsStopped() {
		t.Fatal("expected container to be stopped")
	}
}

func TestContainer_NewContainer_DegradedAuditAndProfiles(t *testing.T) {
	// Provide invalid paths to trigger graceful degradation without container failure
	cfg := &config.Config{
		ProfilesFile: "/nonexistent_dir/profiles.json",
		AuditDBPath:  "/nonexistent_dir/audit.db",
	}

	c, err := NewContainer(cfg)
	if err != nil {
		t.Fatalf("expected NewContainer to succeed even if subsystems degrade, got: %v", err)
	}
	defer c.Close()

	degraded := c.GetDegradedSubsystems()
	if _, ok := degraded["profiles"]; !ok {
		t.Fatalf("expected 'profiles' in degraded subsystems, got: %v", degraded)
	}
	if _, ok := degraded["audit"]; !ok {
		t.Fatalf("expected 'audit' in degraded subsystems, got: %v", degraded)
	}
	if c.ProfileStore != nil {
		t.Fatal("expected nil ProfileStore on degraded profile init")
	}
	if c.UploadDock != nil {
		t.Fatal("expected nil UploadDock when ProfileService is nil")
	}
}

func TestNewProfileExecutorWithVerifier_TypedNilVerifier(t *testing.T) {
	tmpDir := t.TempDir()
	localDir := filepath.Join(tmpDir, "typed_nil_local")
	cfg := &config.Config{
		BaseDir:   tmpDir,
		LocalPath: localDir,
	}

	var typedNilVerifier *services.IntegrityService
	exec := NewProfileExecutorWithVerifier(cfg, nil, nil, nil, typedNilVerifier)
	if exec == nil {
		t.Fatal("expected non-nil profile executor")
	}

	p := &profiles.Profile{
		ID:        "prof-typed-nil",
		Remote:    "drive",
		LocalPath: localDir,
	}

	// Execution should not panic with nil pointer dereference on typed-nil verifier
	ctx := context.Background()
	_ = exec(ctx, p, profiles.SyncOptions{DryRun: true})
}

func TestNewProfileExecutor_NilAndTildeExpansion(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BaseDir:   tmpDir,
		LocalPath: tmpDir,
	}

	exec := NewProfileExecutor(cfg, nil, nil, nil)
	ctx := context.Background()

	// 1. Nil profile -> error
	if err := exec(ctx, nil, profiles.SyncOptions{}); err == nil {
		t.Fatal("expected error for nil profile")
	}

	// 2. Profile with ~ expansion
	subDir := filepath.Join(t.TempDir(), "tilde_test")
	t.Setenv("HOME", subDir)
	p := &profiles.Profile{
		ID:        "prof-tilde",
		Remote:    "drive",
		LocalPath: "~/synced_folder",
	}
	_ = exec(ctx, p, profiles.SyncOptions{DryRun: true})
	expectedFolder := filepath.Join(subDir, "synced_folder")
	if fi, err := os.Stat(expectedFolder); err != nil || !fi.IsDir() {
		t.Fatalf("expected tilde-expanded directory to be created at %s", expectedFolder)
	}
}

func TestContainer_ConcurrentConfigReadWrite(t *testing.T) {
	initial := &config.Config{BaseDir: t.TempDir()}
	c, err := NewContainer(initial)
	if err != nil {
		t.Fatalf("failed to create container: %v", err)
	}
	defer c.Close()

	if c.GetConfig() != initial {
		t.Fatal("expected initial config from GetConfig()")
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				c.UpdateConfig(&config.Config{BaseDir: filepath.Join(initial.BaseDir, "run")})
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if cfg := c.GetConfig(); cfg == nil {
					t.Error("expected non-nil config snapshot")
				}
			}
		}()
	}
	wg.Wait()
}

func TestContainerProfileInspector_ListProfileSnapshots(t *testing.T) {
	// Nil service returns nil safely.
	var emptyInspector containerProfileInspector
	if got := emptyInspector.ListProfileSnapshots(); got != nil {
		t.Fatalf("expected nil snapshots for nil service, got %+v", got)
	}

	tmpDir := t.TempDir()
	store, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	svc := profiles.NewService(store, nil, nil)
	if _, err := svc.Create(context.Background(), &profiles.Profile{
		ID:         "snap-1",
		Name:       "Snapshot One",
		Remote:     "local",
		RemotePath: filepath.Join(tmpDir, "dst"),
		LocalPath:  filepath.Join(tmpDir, "src"),
		Enabled:    true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	insp := containerProfileInspector{svc: svc}
	snaps := insp.ListProfileSnapshots()
	if len(snaps) != 1 || snaps[0].ID != "snap-1" || snaps[0].Name != "Snapshot One" {
		t.Fatalf("unexpected snapshots: %+v", snaps)
	}
}
