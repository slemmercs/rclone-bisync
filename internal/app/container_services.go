package app

import (
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

// initDependencies unpacks dependencies from SyncService if provided and initializes Client and TicketManager.
func (c *Container) initDependencies(cfg *config.Config) {
	if c.SyncService != nil {
		if c.Client == nil && c.SyncService.Client != nil {
			c.Client = c.SyncService.Client
		}
		if c.TelemetryService == nil {
			c.TelemetryService = c.SyncService.Telemetry
		}
		if c.CanaryService == nil {
			c.CanaryService = c.SyncService.Canary
		}
		if c.DeletionService == nil {
			c.DeletionService = c.SyncService.Deletion
		}
		if c.ExplorerService == nil {
			c.ExplorerService = c.SyncService.Explorer
		}
		if c.ReviewService == nil {
			c.ReviewService = c.SyncService.Review
		}
		if c.AuditService == nil {
			c.AuditService = c.SyncService.Audit
		}
	}

	if c.TicketManager == nil {
		c.TicketManager = security.NewTicketManager(15 * time.Minute)
	}
	if c.Client == nil && cfg.RCAPIURL != "" {
		user, pass := "", ""
		if cfg.RCAuthEnabled {
			user, pass = cfg.RCUser, cfg.RCPass
		}
		c.Client = client.NewRcloneClient(cfg.RCAPIURL, user, pass)
	}
}

// initCoreServices initializes canary, deletion, telemetry, explorer, review, and primary sync services.
func (c *Container) initCoreServices(cfg *config.Config) {
	if c.CanaryService == nil {
		c.CanaryService = services.NewCanaryService(cfg, c.Client)
	}
	if c.DeletionService == nil {
		c.DeletionService = services.NewDeletionService(cfg)
	}
	if c.TelemetryService == nil {
		c.TelemetryService = services.NewTelemetryService(cfg, c.Client)
	}
	if c.ExplorerService == nil {
		c.ExplorerService = services.NewExplorerService(cfg, c.Client, c.CanaryService)
	}
	if c.ReviewService == nil {
		c.ReviewService = services.NewReviewService(cfg, c.Client)
	}

	if c.SyncService == nil {
		c.SyncService = &services.SyncService{
			Config:    cfg,
			Client:    c.Client,
			Canary:    c.CanaryService,
			Deletion:  c.DeletionService,
			Telemetry: c.TelemetryService,
			Explorer:  c.ExplorerService,
			Review:    c.ReviewService,
			Audit:     c.AuditService,
		}
	}
}

// initAuditAndAuthServices initializes audit, logging, core daemon, config encryption, and auth services.
func (c *Container) initAuditAndAuthServices(cfg *config.Config) {
	if c.AuditService == nil && cfg.AuditDBPath != "" {
		db, err := audit.OpenDB(cfg.AuditDBPath)
		if err != nil {
			c.RecordDegradedSubsystem("audit", err.Error())
		} else if db != nil {
			c.AuditService = services.NewAuditService(db, c.Logger)
			c.AuditService.DBPath = cfg.AuditDBPath
		}
	}
	if c.ReviewService != nil && c.ReviewService.Audit == nil {
		c.ReviewService.Audit = c.AuditService
	}

	if c.LogService == nil {
		c.LogService = services.NewLogService()
	}
	if c.CoreService == nil {
		c.CoreService = services.NewCoreService(cfg, c.Client)
	}
	if c.ConfigEncryptionService == nil {
		c.ConfigEncryptionService = services.NewConfigEncryptionService(cfg, c.Client, nil)
	}
	if c.AuthService == nil {
		c.AuthService = remoteauth.NewRemoteAuthService(cfg, c.Client, nil)
	}
}

// initOverlayAndIntegrityServices initializes remote wizard, hasher, crypt, dedupe, and integrity services.
func (c *Container) initOverlayAndIntegrityServices(cfg *config.Config) {
	if c.HasherService == nil {
		c.HasherService = services.NewHasherService(cfg, c.Client, c.Logger, c.ProfileService, c.TelemetryService)
	}
	if c.CryptService == nil {
		c.CryptService = services.NewCryptService(cfg, c.Client, c.Logger, c.ProfileService, c.TelemetryService)
	}
	if c.RemoteWizardService == nil {
		c.RemoteWizardService = services.NewRemoteWizardService(cfg, c.Client, c.Logger, c.ProfileService, c.TelemetryService)
	}
	if c.RemoteWizardService.Crypt == nil {
		c.RemoteWizardService.SetCryptService(c.CryptService)
	}
	if c.RemoteWizardService.Hasher == nil {
		c.RemoteWizardService.SetHasherService(c.HasherService)
	}
	if c.RemoteWizardService.Audit == nil && c.AuditService != nil {
		c.RemoteWizardService.SetAuditService(c.AuditService)
	}

	if c.DedupeService == nil {
		c.DedupeService = services.NewDedupeService(cfg, c.ExplorerService, c.AuditService, c.ProfileService)
	}
	if c.IntegrityService == nil {
		c.IntegrityService = services.NewIntegrityService(cfg, c.Client, c.Logger, c.ProfileService, c.AuditService)
	}
	if c.FilterSimulatorService == nil {
		c.FilterSimulatorService = services.NewFilterSimulatorService(cfg, c.Client, c.ExplorerService, c.ProfileService, c.Logger)
	}
}
