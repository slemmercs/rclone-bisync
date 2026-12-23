package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
	"github.com/slemmercs/rclone-bisync/internal/services"
	"github.com/slemmercs/rclone-bisync/internal/transfer"
)

// Container manages dependency injection, service instantiation, and lifecycle hooks for bisync-hub.
type Container struct {
	mu                      sync.Mutex
	configPtr               atomic.Pointer[config.Config]
	// Config mirrors configPtr; always mutate via UpdateConfig so GetConfig stays consistent.
	Config                  *config.Config
	Logger                  *logger.Logger
	Client                  *client.RcloneClient
	SyncService             *services.SyncService
	TelemetryService        *services.TelemetryService
	CanaryService           *services.CanaryService
	DeletionService         *services.DeletionService
	ExplorerService         *services.ExplorerService
	ReviewService           *services.ReviewService
	AuditService            *services.AuditService
	LogService              *services.LogService
	CoreService             *services.CoreService
	ConfigEncryptionService *services.ConfigEncryptionService
	AuthService             *remoteauth.RemoteAuthService
	ProfileStore            *profiles.Store
	ProfileScheduler        *profiles.Scheduler
	ProfileService          *profiles.Service
	ProfileExecutor         profiles.SyncExecutor
	PathLocks               *pathguard.PathLockManager
	TransferOrchestrator    *transfer.Orchestrator
	UploadDock              *services.UploadDock
	RemoteWizardService     *services.RemoteWizardService
	DedupeService           *services.DedupeService
	HasherService           *services.HasherService
	CryptService            *services.CryptService
	TicketManager           *security.TicketManager
	IntegrityService        *services.IntegrityService
	FilterSimulatorService  *services.FilterSimulatorService
	started                 bool
	closing                 bool
	stopped                 bool
	DegradedSubsystems      map[string]string
}

// Option configures a Container instance during initialization.
type Option func(*Container)

// WithLogger overrides the centralized application logger.
func WithLogger(l *logger.Logger) Option {
	return func(ctr *Container) {
		ctr.Logger = l
	}
}

// WithClient overrides the default Rclone RC client.
func WithClient(c *client.RcloneClient) Option {
	return func(ctr *Container) {
		ctr.Client = c
	}
}

// WithSyncService overrides the SyncService and pre-populates services if provided.
func WithSyncService(s *services.SyncService) Option {
	return func(ctr *Container) {
		ctr.SyncService = s
	}
}

// WithProfileExecutor overrides the profile sync executor.
func WithProfileExecutor(exec profiles.SyncExecutor) Option {
	return func(ctr *Container) {
		ctr.ProfileExecutor = exec
	}
}

// NewContainer builds a centralized dependency container from configuration and options.
func NewContainer(cfg *config.Config, opts ...Option) (*Container, error) {
	if cfg == nil {
		cfg = &config.Config{}
	}

	c := &Container{
		Config:             cfg,
		DegradedSubsystems: make(map[string]string),
	}
	c.configPtr.Store(cfg)

	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	// 0. Initialize Centralized Application Logger
	if c.Logger == nil && cfg.LogFile != "" {
		l, err := logger.New(cfg.LogFile, true)
		if err == nil {
			c.Logger = l
		}
	}
	if c.Logger != nil {
		if cfg.DebugMode {
			c.Logger.SetDebug(true)
		}
		c.Logger.SetAsDefault()
	}

	// 1. Unpack SyncService dependencies and initialize client/ticket manager
	c.initDependencies(cfg)

	// 2. Initialize Core Domain Services
	c.initCoreServices(cfg)

	// 3. Initialize Logging, Audit, Core Daemon, and Auth Services
	c.initAuditAndAuthServices(cfg)

	// 4. Initialize Profiles Subsystem
	c.initProfilesSubsystem(cfg)

	// 5. Initialize Remote Wizard, Hasher, Crypt, Dedupe, and Integrity Services
	c.initOverlayAndIntegrityServices(cfg)

	return c, nil
}

// Start begins background services including the profile scheduler.
func (c *Container) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return nil
	}
	if c.ProfileScheduler != nil {
		if err := c.ProfileScheduler.Start(ctx); err != nil {
			return fmt.Errorf("failed to start profile scheduler: %w", err)
		}
	}
	c.started = true
	return nil
}

// Close gracefully terminates background workers and releases database connections.
func (c *Container) Close() error {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return nil
	}
	c.closing = true
	c.stopped = true
	sched := c.ProfileScheduler
	xferOrch := c.TransferOrchestrator
	auditSvc := c.AuditService
	logSvc := c.Logger
	c.mu.Unlock()

	if sched != nil {
		sched.Stop()
	}

	var errs []error
	if xferOrch != nil {
		if err := xferOrch.Close(); err != nil {
			errs = append(errs, fmt.Errorf("transfer orchestrator close: %w", err))
		}
	}
	if auditSvc != nil {
		if err := auditSvc.Close(); err != nil {
			errs = append(errs, fmt.Errorf("audit service close: %w", err))
		}
	}

	if logSvc != nil {
		if err := logSvc.Close(); err != nil {
			errs = append(errs, fmt.Errorf("logger close: %w", err))
		}
	}

	return errors.Join(errs...)
}

// IsClosing returns true if the container has initiated shutdown.
func (c *Container) IsClosing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closing
}

// IsStopped returns true if the container has completed or entered stopped state.
func (c *Container) IsStopped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopped
}

// GetDegradedSubsystems returns a copy of the degraded subsystems map.
func (c *Container) GetDegradedSubsystems() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make(map[string]string, len(c.DegradedSubsystems))
	for k, v := range c.DegradedSubsystems {
		result[k] = v
	}
	return result
}

// RecordDegradedSubsystem logs and records a degraded subsystem in a thread-safe manner.
func (c *Container) RecordDegradedSubsystem(subsystem, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.DegradedSubsystems == nil {
		c.DegradedSubsystems = make(map[string]string)
	}
	c.DegradedSubsystems[subsystem] = reason
	if c.Logger != nil {
		c.Logger.Warn(fmt.Sprintf("subsystem degraded: [%s] %s", subsystem, reason))
	}
}

// GetConfig returns a thread-safe snapshot of the current configuration.
func (c *Container) GetConfig() *config.Config {
	if cfg := c.configPtr.Load(); cfg != nil {
		return cfg
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Config
}

// UpdateConfig updates the container's configuration and propagates it to all non-nil domain services.
func (c *Container) UpdateConfig(next *config.Config) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if next == nil {
		return
	}
	c.configPtr.Store(next)
	c.Config = next
	if c.Logger != nil {
		c.Logger.SetDebug(next.DebugMode)
	}
	if c.SyncService != nil {
		c.SyncService.Config = next
	}
	if c.TelemetryService != nil {
		c.TelemetryService.Config = next
	}
	if c.CanaryService != nil {
		c.CanaryService.Config = next
	}
	if c.DeletionService != nil {
		c.DeletionService.Config = next
	}
	if c.ExplorerService != nil {
		c.ExplorerService.Config = next
	}
	if c.ReviewService != nil {
		c.ReviewService.Config = next
	}
	if c.CoreService != nil {
		c.CoreService.Config = next
	}
	if c.ConfigEncryptionService != nil {
		c.ConfigEncryptionService.Config = next
	}
	if c.AuthService != nil {
		c.AuthService.Config = next
	}
	if c.HasherService != nil {
		c.HasherService.Config = next
	}
	if c.CryptService != nil {
		c.CryptService.Config = next
	}
	if c.DedupeService != nil {
		c.DedupeService.Config = next
	}
	if c.RemoteWizardService != nil {
		c.RemoteWizardService.Config = next
	}
	if c.IntegrityService != nil {
		c.IntegrityService.Config = next
	}
	if c.FilterSimulatorService != nil {
		c.FilterSimulatorService.Config = next
	}
}
