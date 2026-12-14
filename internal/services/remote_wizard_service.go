package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

// RemoteWizardService coordinates provider catalog discovery, remote creation, and sync profile bridges.
type RemoteWizardService struct {
	Config    *config.Config
	Client    *client.RcloneClient
	Logger    *logger.Logger
	Profiles  *profiles.Service
	Telemetry *TelemetryService
	Crypt     *CryptService
	Hasher    *HasherService
	Audit     *AuditService

	mu           sync.RWMutex
	catalogCache *models.ProviderCatalogResponse
	catalogTTL   time.Time

	opMu     sync.Mutex
	inFlight map[string]*sync.Mutex
}

// NewRemoteWizardService instantiates a new RemoteWizardService.
func NewRemoteWizardService(
	cfg *config.Config,
	c *client.RcloneClient,
	log *logger.Logger,
	profSvc *profiles.Service,
	telemetrySvc *TelemetryService,
) *RemoteWizardService {
	return &RemoteWizardService{
		Config:    cfg,
		Client:    c,
		Logger:    log,
		Profiles:  profSvc,
		Telemetry: telemetrySvc,
		inFlight:  make(map[string]*sync.Mutex),
	}
}

// SetAuditService sets the optional AuditService for logging remote mutations.
func (s *RemoteWizardService) SetAuditService(auditSvc *AuditService) {
	s.Audit = auditSvc
}

// SetCryptService sets the optional CryptService for auto-wrapping encrypted remotes.
func (s *RemoteWizardService) SetCryptService(cryptSvc *CryptService) {
	s.Crypt = cryptSvc
}

// SetHasherService sets the optional HasherService for auto-wrapping hasher-accelerated remotes.
func (s *RemoteWizardService) SetHasherService(hasherSvc *HasherService) {
	s.Hasher = hasherSvc
}

// lockRemote acquires an in-process per-remote serialization mutex and returns an unlock func.
func (s *RemoteWizardService) lockRemote(cleanName string) func() {
	s.opMu.Lock()
	if s.inFlight == nil {
		s.inFlight = make(map[string]*sync.Mutex)
	}
	rmu, ok := s.inFlight[cleanName]
	if !ok {
		rmu = &sync.Mutex{}
		s.inFlight[cleanName] = rmu
	}
	s.opMu.Unlock()

	rmu.Lock()
	return func() {
		rmu.Unlock()
	}
}

// GetProvidersCatalog queries and categorizes all Rclone backend providers (with 5m caching).
func (s *RemoteWizardService) GetProvidersCatalog(ctx context.Context, forceRefresh bool) (*models.ProviderCatalogResponse, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("rclone client not configured")
	}

	if !forceRefresh {
		s.mu.RLock()
		if s.catalogCache != nil && time.Now().Before(s.catalogTTL) {
			cached := s.catalogCache
			s.mu.RUnlock()
			return cached, nil
		}
		s.mu.RUnlock()
	}

	rawProviders, err := s.Client.GetProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch rclone providers: %w", err)
	}

	items := make([]models.ProviderCatalogItem, 0, len(rawProviders))
	for _, p := range rawProviders {
		if p.Hide {
			continue
		}
		cat := CategorizeProvider(p.Name)
		supportsOAuth := models.IsOAuthProvider(p.Name) || models.IsOAuthProvider(p.Prefix)
		items = append(items, models.ProviderCatalogItem{
			Name:          p.Name,
			Description:   p.Description,
			Prefix:        p.Prefix,
			Category:      cat,
			Popular:       PopularProviders[p.Name],
			SupportsOAuth: supportsOAuth,
			Options:       p.Options,
		})
	}

	categories := []models.ProviderCategory{
		models.CategoryCloud,
		models.CategoryObject,
		models.CategoryProtocol,
		models.CategoryVirtual,
		models.CategoryOther,
	}

	resp := &models.ProviderCatalogResponse{
		Providers:  items,
		Categories: categories,
	}

	s.mu.Lock()
	s.catalogCache = resp
	s.catalogTTL = time.Now().Add(5 * time.Minute)
	s.mu.Unlock()

	return resp, nil
}

// DeleteRemote removes a remote via /config/delete, guarding against deletion if active profiles or dependent overlays depend on it.
func (s *RemoteWizardService) DeleteRemote(ctx context.Context, name string, force bool, actor string) error {
	if s.Client == nil {
		return fmt.Errorf("rclone client not configured")
	}

	cleanName := strings.TrimRight(strings.TrimSpace(name), ":")
	if cleanName == "" {
		return fmt.Errorf("remote name cannot be empty")
	}

	unlock := s.lockRemote(cleanName)
	defer unlock()

	if s.Profiles != nil {
		profs := s.Profiles.List(false)
		var dependent []string
		for _, p := range profs {
			pRemote := strings.TrimRight(p.Remote, ":")
			if pRemote == cleanName {
				dependent = append(dependent, fmt.Sprintf("%s (%s)", p.ID, p.Name))
			}
		}
		if len(dependent) > 0 && !force {
			return fmt.Errorf("cannot delete remote %q: referenced by active profile(s): %s (use force=true to override)", cleanName, strings.Join(dependent, ", "))
		}
	}

	overlays, err := s.findDependentOverlays(ctx, cleanName)
	if err == nil && len(overlays) > 0 && !force {
		return fmt.Errorf("cannot delete remote %q: referenced by dependent overlay(s): %s (use force=true to override)", cleanName, strings.Join(overlays, ", "))
	}

	if err := s.Client.DeleteRemote(ctx, cleanName); err != nil {
		return fmt.Errorf("failed to delete remote %q: %w", cleanName, err)
	}

	if s.Telemetry != nil {
		s.Telemetry.FlushRemotesCache()
	}

	if s.Logger != nil {
		s.Logger.Info("[remotes] Remote %q deleted by %s (force: %t)", cleanName, actor, force)
	}

	if s.Audit != nil {
		_, _ = s.Audit.RecordEvent("", audit.ActionRemoteDeleted, actor, map[string]any{
			"remote": cleanName,
			"force":  force,
		})
	}

	return nil
}
