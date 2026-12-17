package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// CanaryFilename is the standardized name of the safety canary file.
const CanaryFilename = "RCLONE_TEST"

// CanaryService handles canary verification, creation, and deletion protection.
type CanaryService struct {
	Config *config.Config
	Client *client.RcloneClient
}

// NewCanaryService initializes a new CanaryService.
func NewCanaryService(cfg *config.Config, rcClient *client.RcloneClient) *CanaryService {
	return &CanaryService{
		Config: cfg,
		Client: rcClient,
	}
}

// SafeguardCanary checks if the target path is a protected canary file.
func (c *CanaryService) SafeguardCanary(cleanPath string) error {
	if filepath.Base(cleanPath) == CanaryFilename {
		return errors.New("canary test file (RCLONE_TEST) cannot be deleted")
	}
	return nil
}

// CheckCanaryInDir checks whether a directory (or any of its subdirectories) contains RCLONE_TEST,
// returning an error if inspection fails so callers can fail closed.
func (c *CanaryService) CheckCanaryInDir(ctx context.Context, remote, path string, localBase ...string) (bool, error) {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	remoteClean := strings.TrimSpace(remote)

	if strings.ToLower(remoteClean) == "local" || remoteClean == "" {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if c.Config != nil {
			rawBase = c.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}
		baseDir, targetDir, ok := IsLocalPathJailed(rawBase, cleanPath)
		if !ok {
			return false, nil
		}
		cleanBase := filepath.Clean(rawBase)
		if strings.HasPrefix(cleanBase, "~") {
			home, _ := os.UserHomeDir()
			cleanBase = filepath.Join(home, strings.TrimPrefix(cleanBase, "~"))
		}
		cleanBase, _ = filepath.Abs(cleanBase)
		rel, err := filepath.Rel(cleanBase, targetDir)
		if err != nil || strings.HasPrefix(rel, "..") {
			return false, nil
		}
		_ = baseDir
		root, err := os.OpenRoot(cleanBase)
		if err != nil {
			if os.IsNotExist(err) {
				return false, nil
			}
			return true, fmt.Errorf("failed to open local root: %w", err)
		}
		defer root.Close()

		relPath := filepath.ToSlash(rel)
		if relPath == "" || relPath == "/" {
			relPath = "."
		}
		if _, sErr := root.Stat(relPath); sErr != nil {
			if os.IsNotExist(sErr) {
				return false, nil
			}
			return true, fmt.Errorf("failed to stat local path: %w", sErr)
		}
		found := false
		err = fs.WalkDir(root.FS(), relPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && d.Name() == CanaryFilename {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if err != nil && err != fs.SkipAll {
			return true, err
		}
		return found, nil
	}

	if c.Client == nil {
		return false, errors.New("rclone client unavailable")
	}

	listing := c.Client.ListDirectoryRecursive(ctx, remoteClean, cleanPath)
	if listing.Error != "" {
		return true, fmt.Errorf("failed to list directory recursively: %s", listing.Error)
	}
	return listing.HasCanary, nil
}

// CanaryInDir checks whether a directory (or any of its subdirectories) contains RCLONE_TEST.
// If an inspection error occurs while client is configured, it fails closed (returns true).
func (c *CanaryService) CanaryInDir(ctx context.Context, remote, path string, localBase ...string) bool {
	hasCanary, err := c.CheckCanaryInDir(ctx, remote, path, localBase...)
	if err != nil {
		remoteClean := strings.TrimSpace(remote)
		if c.Client == nil && strings.ToLower(remoteClean) != "local" && remoteClean != "" {
			return false
		}
		return true
	}
	return hasCanary
}

// CanaryExists checks if the canary file exists locally or remotely at the target path.
func (c *CanaryService) CanaryExists(ctx context.Context, remote, path string, localBase ...string) bool {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	remoteClean := strings.TrimSpace(remote)

	if strings.ToLower(remoteClean) == "local" || remoteClean == "" {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if c.Config != nil {
			rawBase = c.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}
		baseDir, targetDir, ok := IsLocalPathJailed(rawBase, cleanPath)
		if !ok {
			return false
		}
		cleanBase := filepath.Clean(rawBase)
		if strings.HasPrefix(cleanBase, "~") {
			home, _ := os.UserHomeDir()
			cleanBase = filepath.Join(home, strings.TrimPrefix(cleanBase, "~"))
		}
		cleanBase, _ = filepath.Abs(cleanBase)
		rel, err := filepath.Rel(cleanBase, targetDir)
		if err != nil || strings.HasPrefix(rel, "..") {
			return false
		}
		_ = baseDir

		canaryRel := CanaryFilename
		if cleanPath != "" {
			canaryRel = filepath.Join(cleanPath, CanaryFilename)
		}
		_, _, canaryOk := IsLocalPathJailed(rawBase, canaryRel)
		if !canaryOk {
			return false
		}

		canaryFile := filepath.Join(targetDir, CanaryFilename)
		relCanary, err := filepath.Rel(cleanBase, canaryFile)
		if err != nil || strings.HasPrefix(relCanary, "..") {
			return false
		}
		root, err := os.OpenRoot(cleanBase)
		if err != nil {
			return false
		}
		defer root.Close()
		normCanary := filepath.ToSlash(relCanary)
		fi, err := root.Stat(normCanary)
		return err == nil && !fi.IsDir()
	}

	if c.Client == nil {
		return false
	}

	listing := c.Client.ListDirectory(ctx, remoteClean, cleanPath)
	return listing.HasCanary
}

// CreateCanary provisions an RCLONE_TEST canary file on target local or remote filesystem.
func (c *CanaryService) CreateCanary(ctx context.Context, remote, path string, localBase ...string) (models.CanaryResponse, error) {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	remoteClean := strings.TrimSpace(remote)

	if strings.ToLower(remoteClean) == "local" || remoteClean == "" {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if c.Config != nil {
			rawBase = c.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}

		baseDir, targetDir, ok := isLocalPathJailed(rawBase, cleanPath)
		if !ok {
			return models.CanaryResponse{Status: "error", Error: "Directory traversal forbidden", Remote: "local", Path: cleanPath}, nil
		}
		cleanBase := filepath.Clean(rawBase)
		if strings.HasPrefix(cleanBase, "~") {
			home, _ := os.UserHomeDir()
			cleanBase = filepath.Join(home, strings.TrimPrefix(cleanBase, "~"))
		}
		cleanBase, _ = filepath.Abs(cleanBase)
		rel, err := filepath.Rel(cleanBase, targetDir)
		if err != nil || strings.HasPrefix(rel, "..") {
			return models.CanaryResponse{Status: "error", Error: "Directory traversal forbidden", Remote: "local", Path: cleanPath}, nil
		}
		_ = baseDir
		basePrefix := cleanBase + string(filepath.Separator)
		if targetDir != cleanBase && !strings.HasPrefix(targetDir, basePrefix) {
			return models.CanaryResponse{Status: "error", Error: "Directory traversal forbidden", Remote: "local", Path: cleanPath}, nil
		}

		if _, err := os.Stat(targetDir); os.IsNotExist(err) {
			return models.CanaryResponse{Status: "error", Error: fmt.Sprintf("Target directory does not exist: %s", cleanPath), Remote: "local", Path: cleanPath}, nil
		}

		canaryFile := filepath.Join(targetDir, CanaryFilename)
		relCanary, err := filepath.Rel(cleanBase, canaryFile)
		if err != nil || strings.HasPrefix(relCanary, "..") {
			return models.CanaryResponse{Status: "error", Error: "Directory traversal forbidden", Remote: "local", Path: cleanPath}, nil
		}
		if !strings.HasPrefix(canaryFile, basePrefix) {
			return models.CanaryResponse{Status: "error", Error: "Directory traversal forbidden", Remote: "local", Path: cleanPath}, nil
		}
		root, err := os.OpenRoot(cleanBase)
		if err != nil {
			return models.CanaryResponse{Status: "error", Error: fmt.Sprintf("Failed to open safe root: %v", err), Remote: "local", Path: cleanPath}, nil
		}
		defer root.Close()

		// #nosec G304 - canaryFile is strictly confined within safe root
		f, err := root.OpenFile(filepath.ToSlash(relCanary), os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return models.CanaryResponse{Status: "error", Error: fmt.Sprintf("Failed to create canary file: %v", err), Remote: "local", Path: cleanPath}, nil
		}
		_ = f.Close()
		now := time.Now()
		_ = root.Chtimes(filepath.ToSlash(relCanary), now, now)

		return models.CanaryResponse{
			Status: "success",
			Msg:    fmt.Sprintf("Canary created successfully at %s/RCLONE_TEST", cleanPath),
			Remote: "local",
			Path:   cleanPath,
		}, nil
	}

	canaryRemotePath := CanaryFilename
	if cleanPath != "" {
		canaryRemotePath = fmt.Sprintf("%s/%s", cleanPath, CanaryFilename)
	}

	if c.Client == nil {
		return models.CanaryResponse{Status: "error", Error: "Rclone client unavailable", Remote: remoteClean, Path: cleanPath}, nil
	}

	ok, err := c.Client.TouchFile(ctx, remoteClean, canaryRemotePath)
	if err != nil || !ok {
		errStr := "Failed to create remote canary"
		if err != nil {
			errStr = err.Error()
		}
		return models.CanaryResponse{Status: "error", Error: errStr, Remote: remoteClean, Path: cleanPath}, nil
	}

	return models.CanaryResponse{
		Status: "success",
		Msg:    fmt.Sprintf("Canary created successfully at %s:%s", remoteClean, canaryRemotePath),
		Remote: remoteClean,
		Path:   cleanPath,
	}, nil
}
