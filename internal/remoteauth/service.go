package remoteauth

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

var validRemoteNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// ValidateRemoteName checks that the remote name is alphanumeric with safe separators and no leading dash/flag syntax.
func ValidateRemoteName(name string) error {
	clean := strings.TrimRight(strings.TrimSpace(name), ":")
	if clean == "" {
		return fmt.Errorf("remote name cannot be empty")
	}
	if !validRemoteNameRegex.MatchString(clean) {
		return fmt.Errorf("invalid remote name %q: must start with an alphanumeric character and contain only alphanumeric, '.', '_', or '-' characters (max 64 chars)", clean)
	}
	return nil
}

// RemoteAuthService coordinates authentication health monitoring, reconnect flows,
// credential migration, connectivity validation, and audit logging.
type RemoteAuthService struct {
	Config           *config.Config
	Client           *client.RcloneClient
	AuditLogger      *AuditLogger
	Runner           CommandRunner
	activeReconnects map[string]context.CancelFunc
	cachedStatus     models.AuthStatusResponse
	cachedStatusTime time.Time
	mu               sync.Mutex
}

// NewRemoteAuthService constructs a configured RemoteAuthService.
func NewRemoteAuthService(cfg *config.Config, rcloneClient *client.RcloneClient, runner CommandRunner) *RemoteAuthService {
	if rcloneClient == nil && cfg != nil && cfg.RCAPIURL != "" {
		user := ""
		pass := ""
		if cfg.RCUser != "" {
			user = cfg.RCUser
			pass = cfg.RCPass
		}
		rcloneClient = client.NewRcloneClient(cfg.RCAPIURL, user, pass)
	}

	if runner == nil {
		runner = DefaultCommandRunner
	}

	return &RemoteAuthService{
		Config:           cfg,
		Client:           rcloneClient,
		AuditLogger:      NewAuditLogger(DefaultMaxAuditEvents),
		Runner:           runner,
		activeReconnects: make(map[string]context.CancelFunc),
	}
}

// GetAuthStatus queries the complete authentication health state across all configured remotes (default cached).
func (s *RemoteAuthService) GetAuthStatus(ctx context.Context) (models.AuthStatusResponse, error) {
	return s.GetAuthStatusCached(ctx, false)
}

// GetAuthStatusCached queries authentication health state with 60s TTL caching.
func (s *RemoteAuthService) GetAuthStatusCached(ctx context.Context, forceRefresh bool) (models.AuthStatusResponse, error) {
	if !forceRefresh {
		s.mu.Lock()
		if !s.cachedStatusTime.IsZero() && time.Since(s.cachedStatusTime) < 60*time.Second {
			cached := s.cachedStatus
			s.mu.Unlock()
			return cached, nil
		}
		s.mu.Unlock()
	}

	res, err := s.GetAllRemotesAuthStatus(ctx)
	if err == nil {
		s.mu.Lock()
		s.cachedStatus = res
		s.cachedStatusTime = time.Now()
		s.mu.Unlock()
	}
	return res, err
}

// InvalidateAuthCache clears cached auth state.
func (s *RemoteAuthService) InvalidateAuthCache() {
	s.mu.Lock()
	s.cachedStatusTime = time.Time{}
	s.mu.Unlock()
}

// GetAuditEvents retrieves the most recent OAuth audit lifecycle records.
func (s *RemoteAuthService) GetAuditEvents(limit int) []models.OAuthAuditEvent {
	if s.AuditLogger == nil {
		return []models.OAuthAuditEvent{}
	}
	return s.AuditLogger.GetEvents(limit)
}

func (s *RemoteAuthService) logAuditEvent(action, remote, status, details string) {
	if s.AuditLogger != nil {
		s.AuditLogger.LogEvent(action, remote, status, details)
	}
}
