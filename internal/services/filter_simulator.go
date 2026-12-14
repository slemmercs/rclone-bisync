package services

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

const maxSimulatedItems = 1000

// FilterSimulatorService evaluates and previews filter and exclude rules against local & remote filesystems.
type FilterSimulatorService struct {
	Config   *config.Config
	Client   *client.RcloneClient
	Explorer *ExplorerService
	Profiles *profiles.Service
	Logger   *logger.Logger
}

// NewFilterSimulatorService constructs a FilterSimulatorService instance.
func NewFilterSimulatorService(
	cfg *config.Config,
	c *client.RcloneClient,
	exp *ExplorerService,
	profs *profiles.Service,
	log *logger.Logger,
) *FilterSimulatorService {
	return &FilterSimulatorService{
		Config:   cfg,
		Client:   c,
		Explorer: exp,
		Profiles: profs,
		Logger:   log,
	}
}

// Simulate executes filter evaluation across local and remote directory trees without side effects.
func (s *FilterSimulatorService) Simulate(
	ctx context.Context,
	req models.FilterSimulationRequest,
) (*models.FilterSimulationResponse, error) {
	var localPath string
	var remoteTarget string

	if req.ProfileID != "" {
		if s.Profiles == nil {
			return nil, fmt.Errorf("profiles service not configured")
		}
		p, err := s.Profiles.Get(req.ProfileID)
		if err != nil || p == nil {
			return nil, fmt.Errorf("profile %q not found: %w", req.ProfileID, err)
		}
		localPath = p.LocalPath
		remoteTarget = p.FullRemoteTarget()
		if len(req.FilterRules) == 0 && len(req.ExcludePatterns) == 0 && len(p.ExcludePatterns) > 0 {
			req.ExcludePatterns = p.ExcludePatterns
		}
	}

	entries, compiled := s.ParseFilterRules(req.FilterRules, req.ExcludePatterns)
	allValid := true
	for _, e := range entries {
		if !e.Valid {
			allValid = false
			break
		}
	}

	resp := &models.FilterSimulationResponse{
		Status:      "success",
		Valid:       allValid,
		ParsedRules: entries,
		Items:       []models.SimulatedFileEntry{},
	}

	if !allValid {
		resp.Status = "error"
		resp.Error = "one or more filter rules failed syntax validation"
		return resp, nil
	}

	cleanSub := filepath.Clean(strings.Trim(req.SubPath, "/\\"))
	if cleanSub == "." || cleanSub == "/" || cleanSub == "\\" {
		cleanSub = ""
	}
	if hasPathTraversal(cleanSub) || filepath.IsAbs(cleanSub) {
		resp.Status = "error"
		resp.Error = "invalid sub_path: directory traversal forbidden"
		return resp, nil
	}

	if localPath != "" && !req.RemoteSide {
		s.simulateLocal(localPath, cleanSub, compiled, resp)
	}

	if req.RemoteSide && remoteTarget != "" && s.Explorer != nil {
		s.simulateRemote(ctx, remoteTarget, cleanSub, compiled, resp)
	}

	for _, item := range resp.Items {
		switch item.Status {
		case "INCLUDED":
			resp.IncludedCount++
		case "EXCLUDED":
			resp.ExcludedCount++
		case "SKIPPED":
			resp.SkippedCount++
		}
	}

	return resp, nil
}

func (s *FilterSimulatorService) simulateLocal(
	localPath, cleanSub string,
	compiled []*CompiledRule,
	resp *models.FilterSimulationResponse,
) {
	baseAbs, err := filepath.Abs(localPath)
	if err != nil {
		resp.Status = "error"
		resp.Error = "invalid local path"
		return
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err == nil {
		baseAbs = realBase
	}
	baseClean := filepath.Clean(baseAbs)
	basePrefix := baseClean + string(filepath.Separator)
	cleanTarget := baseClean
	if cleanSub != "" {
		cleanTarget = filepath.Clean(filepath.Join(baseClean, cleanSub))
		if realTarget, err := filepath.EvalSymlinks(cleanTarget); err == nil {
			cleanTarget = realTarget
		}
		if !strings.HasPrefix(cleanTarget, basePrefix) && cleanTarget != baseClean {
			resp.Status = "error"
			resp.Error = "sub_path escapes local path confinement"
			return
		}
	}

	if fi, sErr := os.Stat(cleanTarget); sErr == nil && fi.IsDir() {
		_ = filepath.Walk(cleanTarget, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				resp.Partial = true
				resp.Warnings = append(resp.Warnings, fmt.Sprintf("cannot access %s: %v", path, err))
				return nil
			}
			if len(resp.Items) >= maxSimulatedItems {
				resp.Truncated = true
				return fs.SkipAll
			}
			cleanItem := filepath.Clean(path)
			if !strings.HasPrefix(cleanItem, basePrefix) && cleanItem != baseClean {
				return nil
			}
			rel, rErr := filepath.Rel(baseClean, cleanItem)
			if rErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
				return nil
			}
			isDir := info.IsDir()
			status, matched := s.EvaluateItem(rel, isDir, compiled)
			resp.Items = append(resp.Items, models.SimulatedFileEntry{
				Path:        rel,
				Name:        info.Name(),
				Side:        "local",
				IsDir:       isDir,
				Size:        info.Size(),
				Status:      status,
				MatchedRule: matched,
			})
			return nil
		})
	}
}

func (s *FilterSimulatorService) simulateRemote(
	ctx context.Context,
	remoteTarget, cleanSub string,
	compiled []*CompiledRule,
	resp *models.FilterSimulationResponse,
) {
	resp.ScopeNote = fmt.Sprintf("remote simulation listed root folder for %s (non-recursive)", remoteTarget)
	listing := s.Explorer.BrowsePathWithOptions(ctx, remoteTarget, cleanSub, BrowseOptions{})
	for _, raw := range listing.Items {
		if len(resp.Items) >= maxSimulatedItems {
			resp.Truncated = true
			break
		}
		name, _ := raw["name"].(string)
		path, _ := raw["path"].(string)
		isDir, _ := raw["is_dir"].(bool)
		var size int64
		if sz, ok := raw["size"].(float64); ok {
			size = int64(sz)
		}
		if path == "" {
			path = name
		}
		status, matched := s.EvaluateItem(path, isDir, compiled)
		resp.Items = append(resp.Items, models.SimulatedFileEntry{
			Path:        path,
			Name:        name,
			Side:        "remote",
			IsDir:       isDir,
			Size:        size,
			Status:      status,
			MatchedRule: matched,
		})
	}
}
