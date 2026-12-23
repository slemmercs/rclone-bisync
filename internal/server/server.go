package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/remoteauth"
	"github.com/slemmercs/rclone-bisync/internal/services"
	"github.com/slemmercs/rclone-bisync/internal/transfer"
)

type Server struct {
	inflightMu              sync.RWMutex
	configMu                sync.RWMutex
	Container               *app.Container
	Config                  *config.Config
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
	ProfileService          *profiles.Service
	TransferOrchestrator    *transfer.Orchestrator
	UploadDock              *services.UploadDock
	RemoteWizardService     *services.RemoteWizardService
	DedupeService           *services.DedupeService
	HasherService           *services.HasherService
	CryptService            *services.CryptService
	IntegrityService        *services.IntegrityService
	FilterSimulatorService  *services.FilterSimulatorService
	TicketManager           *security.TicketManager
	FrontendFS              fs.FS
	Mux                     *http.ServeMux
	Version                 string
	StartTime               time.Time
}

var versionRegex = regexp.MustCompile(`^v?(\d+)\.(\d+)`)

// FormatMajorMinor normalizes a version string into vMajor.Minor format (e.g. "v1.0.0-beta.1" -> "v1.0", "dev" -> "v1.0").
func FormatMajorMinor(raw string) string {
	matches := versionRegex.FindStringSubmatch(strings.TrimSpace(raw))
	if len(matches) >= 3 {
		return "v" + matches[1] + "." + matches[2]
	}
	return "v1.0"
}

// FormatMajorMinorVersion returns the configured version in vMajor.Minor format.
func (s *Server) FormatMajorMinorVersion() string {
	return FormatMajorMinor(s.Version)
}

// NewServerWithContainer creates a Server instance bound to an initialized Container.
func NewServerWithContainer(container *app.Container, frontendFS fs.FS) *Server {
	if container == nil {
		container, _ = app.NewContainer(&config.Config{})
	}
	s := &Server{
		Container:               container,
		Config:                  container.Config,
		SyncService:             container.SyncService,
		TelemetryService:        container.TelemetryService,
		CanaryService:           container.CanaryService,
		DeletionService:         container.DeletionService,
		ExplorerService:         container.ExplorerService,
		ReviewService:           container.ReviewService,
		AuditService:            container.AuditService,
		LogService:              container.LogService,
		CoreService:             container.CoreService,
		ConfigEncryptionService: container.ConfigEncryptionService,
		AuthService:             container.AuthService,
		ProfileService:          container.ProfileService,
		TransferOrchestrator:    container.TransferOrchestrator,
		UploadDock:              container.UploadDock,
		RemoteWizardService:     container.RemoteWizardService,
		DedupeService:           container.DedupeService,
		HasherService:           container.HasherService,
		CryptService:            container.CryptService,
		IntegrityService:        container.IntegrityService,
		FilterSimulatorService:  container.FilterSimulatorService,
		TicketManager:           container.TicketManager,
		FrontendFS:              frontendFS,
		Mux:                     http.NewServeMux(),
		StartTime:               time.Now(),
	}
	if s.UploadDock == nil {
		s.UploadDock = services.NewUploadDock(s.ProfileService)
	}
	s.routes()
	return s
}

// NewServer initializes a new Server using the central DI container.
func NewServer(cfg *config.Config, syncService *services.SyncService, frontendFS fs.FS) *Server {
	var opts []app.Option
	if syncService != nil {
		opts = append(opts, app.WithSyncService(syncService))
		if syncService.Client != nil {
			opts = append(opts, app.WithClient(syncService.Client))
		}
	}
	container, _ := app.NewContainer(cfg, opts...)
	if container != nil && container.ProfileScheduler != nil {
		_ = container.ProfileScheduler.Start(context.Background())
	}
	return NewServerWithContainer(container, frontendFS)
}

type statusRecordingWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *statusRecordingWriter) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecordingWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusRecordingWriter) Status() int {
	if w.statusCode == 0 {
		return http.StatusOK
	}
	return w.statusCode
}

func (w *statusRecordingWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *Server) getLogger() *logger.Logger {
	if s.AuditService != nil && s.AuditService.Logger != nil {
		return s.AuditService.Logger
	}
	if s.Container != nil && s.Container.Logger != nil {
		return s.Container.Logger
	}
	return nil
}

func (s *Server) getTicketManager() *security.TicketManager {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if s.TicketManager != nil {
		return s.TicketManager
	}
	if s.Container != nil && s.Container.TicketManager != nil {
		s.TicketManager = s.Container.TicketManager
		return s.TicketManager
	}
	s.TicketManager = security.NewTicketManager(15 * time.Minute)
	return s.TicketManager
}

func (s *Server) propagateConfigLocked(next *config.Config) {
	s.Config = next
	if s.Container != nil {
		s.Container.UpdateConfig(next)
		return
	}
	if s.SyncService != nil {
		s.SyncService.Config = next
	}
	if s.TelemetryService != nil {
		s.TelemetryService.Config = next
	}
	if s.CanaryService != nil {
		s.CanaryService.Config = next
	}
	if s.DeletionService != nil {
		s.DeletionService.Config = next
	}
	if s.ExplorerService != nil {
		s.ExplorerService.Config = next
	}
	if s.ReviewService != nil {
		s.ReviewService.Config = next
	}
	if s.CoreService != nil {
		s.CoreService.Config = next
	}
	if s.ConfigEncryptionService != nil {
		s.ConfigEncryptionService.Config = next
	}
	if s.AuthService != nil {
		s.AuthService.Config = next
	}
	if s.RemoteWizardService != nil {
		s.RemoteWizardService.Config = next
	}
	if s.DedupeService != nil {
		s.DedupeService.Config = next
	}
	if s.HasherService != nil {
		s.HasherService.Config = next
	}
	if s.CryptService != nil {
		s.CryptService.Config = next
	}
	if s.IntegrityService != nil {
		s.IntegrityService.Config = next
	}
	if s.FilterSimulatorService != nil {
		s.FilterSimulatorService.Config = next
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	isConfigUpdate := r.Method == http.MethodPut && r.URL.Path == "/api/config"
	if !isConfigUpdate {
		s.inflightMu.RLock()
		defer s.inflightMu.RUnlock()
	}

	start := time.Now()
	actor := s.resolveActor(r)
	r = r.WithContext(security.ContextWithActor(r.Context(), actor))

	sw := &statusRecordingWriter{ResponseWriter: w, statusCode: http.StatusOK}

	defer func() {
		durMs := float64(time.Since(start).Microseconds()) / 1000.0
		lvl := slog.LevelDebug
		if sw.Status() >= 400 {
			lvl = slog.LevelWarn
		}
		slog.Log(r.Context(), lvl, "http_access",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.Status(),
			"duration_ms", durMs,
			"remote_addr", r.RemoteAddr,
			"actor", actor,
		)
	}()

	isMutating := r.Method == http.MethodPost || r.Method == http.MethodPut ||
		r.Method == http.MethodDelete || r.Method == http.MethodPatch

	// 1. Host header validation: block DNS rebinding attacks against local/private control plane
	if !isAllowedHost(r) {
		writeJSONError(sw, http.StatusForbidden, fmt.Sprintf("Security policy violation: Untrusted Host header '%s'.", r.Host))
		return
	}

	// 2. Security perimeter for /api/ routes
	if strings.HasPrefix(r.URL.Path, "/api/") {
		cfg := s.currentConfig()
		hasValidAPIKey := s.validateAPIKey(r, cfg)
		secFetchSite := r.Header.Get("Sec-Fetch-Site")

		// Block cross-site browser requests to API endpoints unless authenticated via API key
		if secFetchSite == "cross-site" && !hasValidAPIKey {
			writeJSONError(sw, http.StatusForbidden, "Security policy violation: Cross-site request rejected.")
			return
		}

		// When DashboardAPIKey is configured, all /api/* requests strictly require authentication.
		// Exemption: Direct loopback GET /api/health probes for container/systemd healthchecks (ADR-020).
		if cfg != nil && cfg.DashboardAPIKey != "" {
			if !hasValidAPIKey {
				if !s.isDirectLoopbackHealthProbe(r) {
					writeJSONError(sw, http.StatusUnauthorized, "Unauthorized: Invalid or missing API key.")
					return
				}
			}
		}

		// CSRF & Origin checks for unauthenticated mutating requests (when API key is not configured)
		if isMutating && !hasValidAPIKey {
			if r.Header.Get("X-Dashboard-Request") != "1" {
				writeJSONError(sw, http.StatusForbidden, "Security policy violation: Missing required X-Dashboard-Request header.")
				return
			}

			origin := r.Header.Get("Origin")
			if origin != "" && !isAllowedOrigin(origin) {
				writeJSONError(sw, http.StatusForbidden, fmt.Sprintf("Security policy violation: Untrusted request origin '%s'.", origin))
				return
			}

			referer := r.Header.Get("Referer")
			if referer != "" && !isAllowedOrigin(referer) {
				writeJSONError(sw, http.StatusForbidden, "Security policy violation: Untrusted request referer.")
				return
			}
		}
	}

	s.Mux.ServeHTTP(sw, r)
}

func writeJSON(w http.ResponseWriter, statusCode int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	redacted := security.RedactSecrets(data)
	_ = json.NewEncoder(w).Encode(redacted)
}

func writeJSONError(w http.ResponseWriter, statusCode int, msg string) {
	writeJSON(w, statusCode, models.NewErrorResponse(msg))
}
