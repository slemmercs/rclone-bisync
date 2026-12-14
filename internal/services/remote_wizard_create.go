package services

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

// hasPathTraversal checks if any path segment contains ".." before or after cleaning, or escapes root.
func hasPathTraversal(p string) bool {
	raw := strings.TrimSpace(p)
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '/' || r == '\\'
	})
	for _, part := range parts {
		if part == ".." {
			return true
		}
	}
	clean := filepath.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return true
	}
	return false
}

// validateCreateRequest verifies arguments, constraints, and provider incompatibilities.
func (s *RemoteWizardService) validateCreateRequest(req models.CreateRemoteBridgeRequest, cleanName, cleanType string) error {
	if cleanName == "" {
		return fmt.Errorf("remote name cannot be empty")
	}
	if !validRemoteNameRegex.MatchString(cleanName) {
		return fmt.Errorf("invalid remote name %q: must contain only alphanumeric, period, dash, or underscore", cleanName)
	}
	if cleanType == "" {
		return fmt.Errorf("remote type cannot be empty")
	}
	cleanTypeLower := strings.ToLower(cleanType)

	if isBisyncIncompatible(cleanTypeLower) && req.CreateProfile {
		return fmt.Errorf("profile creation rejected: %s remotes are unsupported as targets for bidirectional sync", cleanType)
	}
	if CategorizeProvider(cleanTypeLower) == models.CategoryVirtual {
		if req.EncryptRemote {
			return fmt.Errorf("cannot wrap virtual remote %q (type: %s) in crypt", cleanName, cleanType)
		}
		if req.AccelerateHasher {
			return fmt.Errorf("cannot wrap virtual remote %q (type: %s) in hasher", cleanName, cleanType)
		}
	}
	subpathClean := strings.Trim(req.RemoteSubpath, "/\\ ")
	if isBucketBased(cleanTypeLower) && (req.EncryptRemote || req.AccelerateHasher) && subpathClean == "" {
		return fmt.Errorf("wrapping bucket-based provider %q in crypt or hasher requires specifying a bucket in remote_subpath", cleanType)
	}
	if req.CreateProfile && req.LocalPath != "" && hasPathTraversal(req.LocalPath) {
		return fmt.Errorf("invalid local_path %q: path traversal forbidden", req.LocalPath)
	}
	return nil
}

// CreateRemote validates configuration, calls /config/create, flushes caches, and optionally creates a sync profile.
func (s *RemoteWizardService) CreateRemote(ctx context.Context, req models.CreateRemoteBridgeRequest, actor string) (*models.CreateRemoteResult, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("rclone client not configured")
	}

	cleanName := strings.TrimRight(strings.TrimSpace(req.Name), ":")
	cleanType := strings.TrimSpace(req.Type)
	if err := s.validateCreateRequest(req, cleanName, cleanType); err != nil {
		return nil, err
	}

	unlock := s.lockRemote(cleanName)
	defer unlock()

	subpathClean := strings.Trim(req.RemoteSubpath, "/\\ ")

	// Guard against existing remote collision
	existing, err := s.Client.ListRemotes(ctx)
	if err == nil {
		for _, r := range existing {
			if strings.TrimRight(r, ":") == cleanName {
				return nil, fmt.Errorf("remote %q already exists", cleanName)
			}
		}
	}

	// Issue Rclone RC config/create
	if err := s.Client.CreateRemote(ctx, cleanName, cleanType, req.Parameters, req.Opt); err != nil {
		return nil, fmt.Errorf("failed to create remote %q: %w", cleanName, err)
	}

	if s.Telemetry != nil {
		s.Telemetry.FlushRemotesCache()
	}

	// Probe OAuth status in case this provider initiated an interactive OAuth flow
	needsAuth := false
	authURL := ""
	status := "created"
	if s.Client != nil {
		if oStatus, oURL, err := s.Client.OAuthStatus(ctx); err == nil && (oStatus == "running" || oURL != "") {
			needsAuth = true
			authURL = oURL
			status = "oauth_pending"
		}
	}

	if s.Logger != nil {
		s.Logger.Info("[remotes] Remote %q (type: %s) created by %s (status: %s)", cleanName, cleanType, actor, status)
	}

	res := &models.CreateRemoteResult{
		RemoteName: cleanName,
		RemoteType: cleanType,
		NeedsAuth:  needsAuth,
		AuthURL:    authURL,
		Status:     status,
		Success:    true,
		Message:    fmt.Sprintf("Remote %q created successfully", cleanName),
	}
	if needsAuth && authURL != "" {
		res.Message = fmt.Sprintf("Remote %q created. Browser authorization required at: %s", cleanName, authURL)
	}

	targetRemoteForProfile, targetRemoteSubpath, cryptErr := s.applyCryptOverlay(ctx, req, cleanName, subpathClean, actor, res)
	if cryptErr != nil {
		return res, nil
	}

	targetRemoteForProfile, targetRemoteSubpath, hasherErr := s.applyHasherOverlay(ctx, req, cleanName, targetRemoteForProfile, targetRemoteSubpath, actor, res)
	if hasherErr != nil {
		return res, nil
	}

	if req.CreateProfile {
		s.provisionProfile(ctx, req, targetRemoteForProfile, targetRemoteSubpath, cleanName, res)
	}

	if s.Audit != nil {
		redactedParams := security.RedactSecrets(req.Parameters)
		details := map[string]any{
			"remote":     cleanName,
			"type":       cleanType,
			"parameters": redactedParams,
		}
		if res.ProfileID != "" {
			details["profile_id"] = res.ProfileID
		}
		if targetRemoteForProfile != cleanName {
			details["overlay_remote"] = targetRemoteForProfile
		}
		_, _ = s.Audit.RecordEvent("", audit.ActionRemoteCreated, actor, details)
	}

	return res, nil
}

// provisionProfile provisions an associated sync profile for the created remote.
func (s *RemoteWizardService) provisionProfile(
	ctx context.Context,
	req models.CreateRemoteBridgeRequest,
	targetRemoteForProfile string,
	targetRemoteSubpath string,
	cleanName string,
	res *models.CreateRemoteResult,
) {
	localPath := strings.TrimSpace(req.LocalPath)
	if localPath == "" {
		res.Message += " (profile skipped: local_path required)"
		return
	}

	if hasPathTraversal(localPath) {
		res.Message += " (profile skipped: invalid path traversal in local_path)"
		return
	}

	cleanLocal := filepath.Clean(localPath)
	if s.Profiles == nil {
		res.Message += " (profile skipped: profiles service not initialized)"
		return
	}

	profName := strings.TrimSpace(req.ProfileName)
	if profName == "" {
		profName = targetRemoteForProfile
	}

	newProf := &profiles.Profile{
		Name:       profName,
		Remote:     targetRemoteForProfile,
		RemotePath: targetRemoteSubpath,
		LocalPath:  cleanLocal,
		Schedule:   strings.TrimSpace(req.Schedule),
	}

	createdProf, err := s.Profiles.Create(ctx, newProf)
	if err != nil {
		res.Message = fmt.Sprintf("Remote %q created, but profile provisioning failed: %v", cleanName, err)
		return
	}

	res.ProfileID = createdProf.ID
	res.ProfileName = createdProf.Name
	res.Message = fmt.Sprintf("Remote %q and profile %q created successfully", targetRemoteForProfile, createdProf.Name)
}
