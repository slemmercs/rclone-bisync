package server

import (
	"fmt"
	"path/filepath"

	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func (s *Server) explorerPathPolicy() (protectedDirs, allowedRoots []string) {
	cfg := s.currentConfig()
	if cfg == nil {
		return pathguard.ProtectedDirsFromConfig("", "", "", ""), nil
	}
	return pathguard.ProtectedDirsFromConfig(
		cfg.RcloneConfigFile,
		cfg.AuditDBPath,
		cfg.ProfilesFile,
		cfg.SecretsFile,
	), cfg.AllowedLocalRoots
}

func (s *Server) checkExplorerLocalPathPolicy(remote, relPath, localBase string) error {
	if !services.IsLocalRemote(remote) {
		return nil
	}
	protectedDirs, allowedRoots := s.explorerPathPolicy()
	resolvedRel, err := services.ResolveLocalJailPath(localBase, remote, relPath)
	if err != nil {
		return fmt.Errorf("access denied: path traversal forbidden")
	}
	absTarget := filepath.Join(localBase, resolvedRel)
	return pathguard.ValidateLocalPathPolicy(absTarget, protectedDirs, allowedRoots)
}

func resolveCompareProfileID(topLevel string, items []models.CompareItemRequest) string {
	if topLevel != "" {
		return topLevel
	}
	for _, item := range items {
		if item.ProfileID != "" {
			return item.ProfileID
		}
	}
	return ""
}
