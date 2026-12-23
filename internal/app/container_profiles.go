package app

import (
	"context"
	"path/filepath"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
	"github.com/slemmercs/rclone-bisync/internal/transfer"
)

type containerProfileInspector struct {
	svc *profiles.Service
}

func (i containerProfileInspector) ListProfileSnapshots() []transfer.ProfileSnapshot {
	if i.svc == nil {
		return nil
	}
	list := i.svc.List(false)
	out := make([]transfer.ProfileSnapshot, 0, len(list))
	for _, p := range list {
		out = append(out, transfer.ProfileSnapshot{
			ID:        p.ID,
			Name:      p.Name,
			LocalPath: p.LocalPath,
			State:     string(p.State.Status),
		})
	}
	return out
}

// initProfilesSubsystem initializes ProfileStore, ProfileScheduler, ProfileService, and UploadDock.
func (c *Container) initProfilesSubsystem(cfg *config.Config) {
	if cfg == nil || cfg.ProfilesFile == "" {
		return
	}

	profStore, err := profiles.NewStore(cfg.ProfilesFile, cfg.ProfilesHistoryFile)
	if err != nil {
		c.RecordDegradedSubsystem("profiles", err.Error())
		return
	}

	if cfg.LocalPathExplicit && cfg.RemotePathExplicit && cfg.LocalPath != "" && cfg.RemotePath != "" {
		if _, bootErr := profStore.BootstrapDefault(cfg.LocalPath, cfg.RemotePath); bootErr != nil {
			c.RecordDegradedSubsystem("profiles_bootstrap", bootErr.Error())
		}
	}

	c.ProfileStore = profStore
	if c.ProfileExecutor == nil {
		c.ProfileExecutor = func(ctx context.Context, p *profiles.Profile, opts profiles.SyncOptions) error {
			exec := NewProfileExecutorWithVerifier(c.GetConfig(), c.Client, c.Logger, c.AuditService, c.IntegrityService, c.TicketManager)
			return exec(ctx, p, opts)
		}
	}
	var schedOpts []profiles.SchedulerOption
	if c.Client != nil {
		schedOpts = append(schedOpts, profiles.WithEngineClient(c.Client))
	}
	schedOpts = append(schedOpts, profiles.WithFleetFlags(func() string {
		cfg := c.GetConfig()
		if cfg != nil {
			return cfg.GlobalDefaults.CustomFlags
		}
		return ""
	}))
	if c.PathLocks == nil {
		c.PathLocks = pathguard.NewPathLockManager()
	}
	schedOpts = append(schedOpts,
		profiles.WithPathLockManager(c.PathLocks),
		profiles.WithStateChangeHook(func(_ string, _ string) {
			c.mu.Lock()
			orch := c.TransferOrchestrator
			c.mu.Unlock()
			if orch != nil {
				go func() {
					_ = orch.CheckDeferredJobs(context.Background())
				}()
			}
		}),
	)
	c.ProfileScheduler = profiles.NewScheduler(profStore, c.ProfileExecutor, schedOpts...)
	c.ProfileService = profiles.NewService(profStore, c.Client, c.ProfileScheduler)
	if c.TicketManager != nil {
		c.ProfileService.SetTicketManager(c.TicketManager)
	}

	if c.TransferOrchestrator == nil {
		dbDir := filepath.Dir(cfg.ProfilesFile)
		if cfg.AuditDBPath != "" {
			dbDir = filepath.Dir(cfg.AuditDBPath)
		}
		store, storeErr := transfer.OpenStore(filepath.Join(dbDir, "transfers.db"))
		if storeErr != nil {
			c.RecordDegradedSubsystem("transfer", storeErr.Error())
		} else {
			var auditFn transfer.AuditRecorder
			if c.AuditService != nil {
				auditSvc := c.AuditService
				auditFn = func(action audit.Action, actor string, details map[string]any) {
					_, _ = auditSvc.RecordEvent("", action, actor, details)
				}
			}
			c.mu.Lock()
			c.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
				Store:             store,
				RC:                transfer.NewHTTPTransferRC(c.Client),
				PathLocks:         c.PathLocks,
				Profiles:          containerProfileInspector{svc: c.ProfileService},
				Audit:             auditFn,
				ProtectedDirs:     pathguard.ProtectedDirsFromConfig(cfg.RcloneConfigFile, cfg.AuditDBPath, cfg.ProfilesFile, cfg.SecretsFile),
				AllowedLocalRoots: cfg.AllowedLocalRoots,
			})
			c.mu.Unlock()
		}
	}

	if c.UploadDock == nil && c.ProfileService != nil {
		c.UploadDock = services.NewUploadDock(c.ProfileService)
	}

	if c.ReviewService != nil && c.ProfileService != nil {
		c.ReviewService.Profiles = c.ProfileService
	}
}
