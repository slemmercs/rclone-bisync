package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// applyCryptOverlay creates an encrypted crypt overlay remote if requested.
func (s *RemoteWizardService) applyCryptOverlay(
	ctx context.Context,
	req models.CreateRemoteBridgeRequest,
	cleanName string,
	targetRemoteSubpath string,
	actor string,
	res *models.CreateRemoteResult,
) (targetRemote string, subpath string, err error) {
	targetRemote = cleanName
	subpath = targetRemoteSubpath

	if !req.EncryptRemote {
		return targetRemote, subpath, nil
	}

	if s.Crypt == nil {
		res.Message += " (crypt overlay skipped: crypt service not initialized)"
		return targetRemote, subpath, nil
	}
	if strings.TrimSpace(req.CryptPassword) == "" {
		res.Message += " (crypt overlay skipped: crypt password required)"
		return targetRemote, subpath, nil
	}

	cryptName := cleanName + "_crypt"
	cryptTarget := cleanName + ":"
	if targetRemoteSubpath != "" {
		cryptTarget += targetRemoteSubpath
	}
	cryptReq := models.CryptWrapRequest{
		Name:                    cryptName,
		Remote:                  cryptTarget,
		Password:                req.CryptPassword,
		Password2:               req.CryptPassword2,
		FilenameEncryption:      req.CryptFilenameEncryption,
		DirectoryNameEncryption: true,
	}
	cryptRes, cryptErr := s.Crypt.WrapRemoteInCrypt(ctx, cryptReq, actor)
	if cryptErr != nil {
		res.Success = false
		res.Message = fmt.Sprintf("Base remote %q created, but crypt overlay failed: %v (rolling back base remote)", cleanName, cryptErr)
		if delErr := s.Client.DeleteRemote(ctx, cleanName); delErr != nil {
			res.Message += fmt.Sprintf(" (rollback failed: %v)", delErr)
		}
		return targetRemote, subpath, cryptErr
	}
	targetRemote = cryptRes.RemoteName
	subpath = ""
	res.Message = fmt.Sprintf("Remote %q and encrypted overlay %q created successfully", cleanName, cryptRes.RemoteName)
	return targetRemote, subpath, nil
}

// applyHasherOverlay creates an accelerated hasher overlay remote if requested.
func (s *RemoteWizardService) applyHasherOverlay(
	ctx context.Context,
	req models.CreateRemoteBridgeRequest,
	cleanName string,
	targetRemoteForProfile string,
	targetRemoteSubpath string,
	actor string,
	res *models.CreateRemoteResult,
) (targetRemote string, subpath string, err error) {
	targetRemote = targetRemoteForProfile
	subpath = targetRemoteSubpath

	if !req.AccelerateHasher {
		return targetRemote, subpath, nil
	}

	if s.Hasher == nil {
		res.Message += " (hasher overlay skipped: hasher service not initialized)"
		return targetRemote, subpath, nil
	}

	hasherName := cleanName + "_hasher"
	if req.EncryptRemote {
		hasherName = cleanName + "_crypt_hasher"
	}
	hasherTarget := targetRemoteForProfile + ":"
	if targetRemoteSubpath != "" {
		hasherTarget += targetRemoteSubpath
	}
	hashesStr := "auto"
	if len(req.HasherHashes) > 0 {
		hashesStr = strings.Join(req.HasherHashes, ",")
	}
	hasherReq := models.HasherWrapRequest{
		Name:   hasherName,
		Remote: hasherTarget,
		Hashes: hashesStr,
		MaxAge: "off",
	}
	hasherRes, hasherErr := s.Hasher.WrapRemoteInHasher(ctx, hasherReq, actor)
	if hasherErr != nil {
		res.Success = false
		res.Message = fmt.Sprintf("Base remote %q created, but hasher overlay failed: %v (rolling back created remotes)", cleanName, hasherErr)
		if targetRemoteForProfile != cleanName {
			_ = s.Client.DeleteRemote(ctx, targetRemoteForProfile)
		}
		if delErr := s.Client.DeleteRemote(ctx, cleanName); delErr != nil {
			res.Message += fmt.Sprintf(" (rollback failed: %v)", delErr)
		}
		return targetRemote, subpath, hasherErr
	}
	targetRemote = hasherRes.RemoteName
	subpath = ""
	res.Message = fmt.Sprintf("Remote %q and overlay %q created successfully", cleanName, hasherRes.RemoteName)
	return targetRemote, subpath, nil
}

// findDependentOverlays scans configured remotes and returns names of overlays targeting targetRemote.
func (s *RemoteWizardService) findDependentOverlays(ctx context.Context, targetRemote string) ([]string, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("rclone client not configured")
	}
	cleanTarget := strings.TrimRight(strings.TrimSpace(targetRemote), ":")

	dump, err := s.Client.DumpConfig(ctx)
	if err != nil {
		// Fallback: list remotes and inspect individually if config/dump fails
		remotes, listErr := s.Client.ListRemotes(ctx)
		if listErr != nil {
			return nil, fmt.Errorf("failed to inspect dependent remotes: %w", err)
		}
		var dependents []string
		for _, r := range remotes {
			rClean := strings.TrimRight(r, ":")
			if rClean == cleanTarget {
				continue
			}
			cfg := s.Client.GetRemoteConfig(ctx, rClean)
			if cfg == nil {
				continue
			}
			if target, ok := cfg["remote"].(string); ok {
				if overlayTargetMatches(target, cleanTarget) {
					dependents = append(dependents, rClean)
				}
			}
		}
		return dependents, nil
	}

	var dependents []string
	for rClean, cfg := range dump {
		rClean = strings.TrimRight(rClean, ":")
		if rClean == cleanTarget {
			continue
		}
		if target, ok := cfg["remote"].(string); ok {
			if overlayTargetMatches(target, cleanTarget) {
				dependents = append(dependents, rClean)
			}
		}
	}
	return dependents, nil
}

// overlayTargetMatches checks if an overlay's remote parameter (e.g. "myremote:path" or "myremote:") targets baseRemote.
func overlayTargetMatches(targetStr, baseRemote string) bool {
	targetClean := strings.TrimSpace(targetStr)
	if idx := strings.Index(targetClean, ":"); idx != -1 {
		return targetClean[:idx] == baseRemote
	}
	return targetClean == baseRemote
}
