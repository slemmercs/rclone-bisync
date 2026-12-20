package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type jailedFileStream struct {
	*os.File
	root *os.Root
}

func (s *jailedFileStream) Close() error {
	fErr := s.File.Close()
	rErr := s.root.Close()
	if fErr != nil {
		return fErr
	}
	return rErr
}

// DownloadStream returns an open io.ReadCloser, filename, and file size for direct downloading.
func (e *ExplorerService) DownloadStream(ctx context.Context, remote, path string, localBase ...string) (io.ReadCloser, string, int64, error) {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	remoteClean := strings.TrimSpace(remote)

	if IsLocalRemote(remoteClean) {
		rawBase := ""
		if len(localBase) > 0 && localBase[0] != "" {
			rawBase = localBase[0]
		} else if e.Config != nil {
			rawBase = e.Config.LocalPath
		}
		if rawBase == "" {
			rawBase = "~/gdrive"
		}

		resolvedRel, err := ResolveLocalJailPath(rawBase, remoteClean, cleanPath)
		if err != nil {
			return nil, "", 0, fmt.Errorf("access denied: path traversal detected")
		}

		root, _, normRel, err := OpenJailedRoot(rawBase, resolvedRel)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return nil, "", 0, fmt.Errorf("access denied: path traversal detected")
			}
			return nil, "", 0, fmt.Errorf("file not found: %w", err)
		}

		fi, err := root.Stat(normRel)
		if err != nil {
			_ = root.Close()
			return nil, "", 0, fmt.Errorf("file not found: %w", err)
		}
		if fi.IsDir() {
			_ = root.Close()
			return nil, "", 0, fmt.Errorf("cannot download directory")
		}

		f, err := root.Open(normRel)
		if err != nil {
			_ = root.Close()
			return nil, "", 0, fmt.Errorf("failed to open file: %w", err)
		}
		return &jailedFileStream{File: f, root: root}, filepath.Base(normRel), fi.Size(), nil
	}

	if hasPathTraversal(remoteClean) || hasPathTraversal(cleanPath) || strings.HasPrefix(remoteClean, ":") {
		return nil, "", 0, fmt.Errorf("access denied: path traversal detected")
	}

	if e.Client == nil {
		return nil, "", 0, fmt.Errorf("rclone client is not configured")
	}

	item, err := e.Client.StatItem(ctx, remoteClean, cleanPath)
	if err != nil {
		if isDuplicateError(err) {
			return nil, "", 0, fmt.Errorf("duplicate files found on remote: %w", err)
		}
		return nil, "", 0, fmt.Errorf("failed to stat remote item: %w", err)
	}

	if isDir, _ := item["IsDir"].(bool); isDir {
		return nil, "", 0, fmt.Errorf("cannot download directory")
	}

	var size int64
	if s, ok := item["Size"].(float64); ok {
		size = int64(s)
	}

	name, _ := item["Name"].(string)
	if name == "" {
		name = filepath.Base(cleanPath)
	}

	downloadMaxSize := size
	if downloadMaxSize <= 0 {
		downloadMaxSize = 10 * 1024 * 1024 * 1024 // 10 GB fallback ceiling
	}

	stream, _, err := e.Client.DownloadStream(ctx, remoteClean, cleanPath, downloadMaxSize)
	if err != nil {
		if isDuplicateError(err) {
			return nil, "", 0, fmt.Errorf("duplicate files found on remote: %w", err)
		}
		return nil, "", 0, fmt.Errorf("failed to open remote stream: %w", err)
	}

	return stream, name, size, nil
}
