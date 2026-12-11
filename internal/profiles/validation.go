package profiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IncompatibleRemoteTypes defines backend remote types that cannot be used as bisync targets (ADR-017).
var IncompatibleRemoteTypes = map[string]string{
	"union":   "composite union remotes do not support reliable bidirectional state tracking",
	"combine": "composite combine remotes do not support reliable bidirectional state tracking",
}

// RemoteConfigGetter is an optional extension for RemoteChecker to inspect remote backend types.
type RemoteConfigGetter interface {
	GetRemoteConfig(ctx context.Context, name string) map[string]interface{}
}

// ValidateRemote checks if a remote exists and ensures its backend type is compatible with bisync.
func ValidateRemote(ctx context.Context, checker RemoteChecker, remote string) error {
	if checker == nil {
		return nil
	}

	remotes, err := checker.ListRemotes(ctx)
	if err != nil {
		return nil
	}
	if len(remotes) == 0 {
		return nil
	}

	cleanRemote := strings.TrimSuffix(strings.TrimSpace(remote), ":")
	matched := false
	for _, r := range remotes {
		if strings.TrimSuffix(strings.TrimSpace(r), ":") == cleanRemote {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("remote '%s' is not configured in Rclone", remote)
	}

	// If the checker supports GetRemoteConfig, check for incompatible remote types (ADR-017)
	if getter, ok := checker.(RemoteConfigGetter); ok {
		cfg := getter.GetRemoteConfig(ctx, cleanRemote)
		if cfg != nil {
			if rtype, ok := cfg["type"].(string); ok {
				rtype = strings.ToLower(strings.TrimSpace(rtype))
				if reason, forbidden := IncompatibleRemoteTypes[rtype]; forbidden {
					return fmt.Errorf("remote %q uses unsupported backend %q: %s", cleanRemote, rtype, reason)
				}
			}
		}
	}

	return nil
}

// resolveAndEnsureLocalPath validates and provisions local paths within safe boundary roots.
func resolveAndEnsureLocalPath(localPath string) (string, error) {
	cleanPath := strings.TrimSpace(localPath)
	if cleanPath == "" {
		return "", nil
	}
	if strings.Contains(cleanPath, "..") {
		return "", errors.New("relative path traversal '..' is forbidden")
	}

	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		if cleanPath == "~" {
			cleanPath = homeDir
		} else if strings.HasPrefix(cleanPath, "~/") {
			cleanPath = filepath.Join(homeDir, strings.TrimPrefix(cleanPath, "~/"))
		}
	}

	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return "", fmt.Errorf("invalid local path %q: %w", cleanPath, err)
	}
	cleanPath = filepath.Clean(absPath)

	// Collect safe roots for auto-provisioning (user home directory, temp directories, standard mount points).
	var safeRoots []string
	if homeDir != "" {
		h := filepath.Clean(homeDir)
		safeRoots = append(safeRoots, h)
		if realH, err := filepath.EvalSymlinks(h); err == nil && realH != h {
			safeRoots = append(safeRoots, realH)
		}
	}
	if tmp := os.TempDir(); tmp != "" {
		t := filepath.Clean(tmp)
		safeRoots = append(safeRoots, t)
		if realT, err := filepath.EvalSymlinks(t); err == nil && realT != t {
			safeRoots = append(safeRoots, realT)
		}
	}
	for _, mnt := range []string{"/mnt", "/media", "/Volumes"} {
		if fi, err := os.Stat(mnt); err == nil && fi.IsDir() {
			safeRoots = append(safeRoots, mnt)
		}
	}

	var matchedRoot string
	for _, root := range safeRoots {
		rootPrefix := root + string(filepath.Separator)
		if cleanPath == root || strings.HasPrefix(cleanPath, rootPrefix) {
			matchedRoot = root
			break
		}
	}
	if matchedRoot == "" {
		return "", fmt.Errorf("local path %q must reside within your home directory, /tmp, /mnt, or /media", cleanPath)
	}

	rootPrefix := matchedRoot + string(filepath.Separator)
	rel, err := filepath.Rel(matchedRoot, cleanPath)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path traversal forbidden: %q", cleanPath)
	}
	safePath := filepath.Join(matchedRoot, rel)
	if safePath == matchedRoot {
		return matchedRoot, nil
	}
	if !strings.HasPrefix(safePath, rootPrefix) {
		return "", fmt.Errorf("path traversal forbidden: %q", cleanPath)
	}

	if err := os.MkdirAll(safePath, 0750); err != nil {
		return "", fmt.Errorf("failed to create local path %q: %w", safePath, err)
	}
	return safePath, nil
}
