package app

import (
	"context"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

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

	if _, bootErr := profStore.BootstrapDefault(cfg.LocalPath, cfg.RemotePath); bootErr != nil {
		c.RecordDegradedSubsystem("profiles_bootstrap", bootErr.Error())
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
			if c.TransferOrchestrator != nil {
				go func() {
					_ = c.TransferOrchestrator.CheckDeferredJobs(context.Background())
				}()
			}
		}),
	)
	c.ProfileScheduler = profiles.NewScheduler(profStore, c.ProfileExecutor, schedOpts...)
	c.ProfileService = profiles.NewService(profStore, c.Client, c.ProfileScheduler)
	if c.TicketManager != nil {
		c.ProfileService.SetTicketManager(c.TicketManager)
	}

	if c.UploadDock == nil && c.ProfileService != nil {
		c.UploadDock = services.NewUploadDock(c.ProfileService)
	}

	if c.ReviewService != nil && c.ProfileService != nil {
		c.ReviewService.Profiles = c.ProfileService
	}
}
