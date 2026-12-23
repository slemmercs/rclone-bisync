// Package pathguard provides shared local-path normalization, bidirectional
// overlap detection, and deadlock-free overlapping-path locking used by both
// the bisync scheduler and the unified async transfer engine.
package pathguard

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// OverlapRelation describes how a target path overlaps a profile root.
type OverlapRelation string

const (
	// RelationEqual indicates the normalized paths are identical.
	RelationEqual OverlapRelation = "equal"
	// RelationInside indicates the target path is a descendant of the profile root.
	RelationInside OverlapRelation = "inside"
	// RelationContains indicates the target path is an ancestor of the profile root.
	RelationContains OverlapRelation = "contains"
)

// ProfileRoot identifies a bisync profile's local directory for overlap checks.
type ProfileRoot struct {
	ID        string
	Name      string
	LocalPath string
}

// OverlapResult captures a detected overlap between a target path and a profile root.
type OverlapResult struct {
	ProfileID   string          `json:"profile_id"`
	ProfileName string          `json:"profile_name"`
	ProfilePath string          `json:"profile_path"`
	TargetPath  string          `json:"target_path"`
	Relation    OverlapRelation `json:"relation"`
}

// IsLocalFs reports whether fsOrPath refers to a local filesystem path rather
// than a remote rclone spec (e.g. "gdrive:docs" or "s3:bucket/key").
func IsLocalFs(fsOrPath string) bool {
	s := strings.TrimSpace(fsOrPath)
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~") {
		return true
	}
	// Windows drive letter (e.g. C:\ or C:/).
	if len(s) >= 2 && s[1] == ':' && isASCIIAlpha(s[0]) {
		if len(s) == 2 || s[2] == '/' || s[2] == '\\' {
			return true
		}
	}
	return !strings.Contains(s, ":")
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// NormalizePath returns a cleaned, absolute, symlink-resolved canonical path.
// If the leaf does not exist yet, symlinks are resolved for the deepest
// existing ancestor and the remaining segments are re-attached.
func NormalizePath(p string) (string, error) {
	clean := strings.TrimSpace(p)
	if clean == "" {
		return "", nil
	}
	if clean == "~" || strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if clean == "~" {
				clean = home
			} else {
				clean = filepath.Join(home, clean[2:])
			}
		}
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)

	resolved := resolveExistingSymlinks(abs)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		resolved = strings.ToLower(resolved)
	}
	return filepath.Clean(resolved), nil
}

func resolveExistingSymlinks(abs string) string {
	var tail []string
	cur := abs
	for {
		realPath, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				realPath = filepath.Join(realPath, tail[i])
			}
			return realPath
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// CheckRelation normalizes target and root and reports whether they overlap.
// Uses filepath.Rel so sibling prefixes (e.g. /data/foo vs /data/foobar) never
// produce false positives.
func CheckRelation(target, root string) (OverlapRelation, bool) {
	nt, err := NormalizePath(target)
	if err != nil || nt == "" {
		return "", false
	}
	nr, err := NormalizePath(root)
	if err != nil || nr == "" {
		return "", false
	}
	return relationNormalized(nt, nr)
}

func relationNormalized(target, root string) (OverlapRelation, bool) {
	if target == root {
		return RelationEqual, true
	}
	if rel, err := filepath.Rel(root, target); err == nil {
		if rel == "." {
			return RelationEqual, true
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return RelationInside, true
		}
	}
	if rel, err := filepath.Rel(target, root); err == nil {
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return RelationContains, true
		}
	}
	return "", false
}

// FindOverlaps returns every profile root that overlaps target in either
// direction (equal, inside, or contains). Remote specs return nil.
func FindOverlaps(target string, roots []ProfileRoot) []OverlapResult {
	if !IsLocalFs(target) || len(roots) == 0 {
		return nil
	}
	nt, err := NormalizePath(target)
	if err != nil || nt == "" {
		return nil
	}

	var results []OverlapResult
	for _, root := range roots {
		if strings.TrimSpace(root.LocalPath) == "" {
			continue
		}
		nr, err := NormalizePath(root.LocalPath)
		if err != nil || nr == "" {
			continue
		}
		if rel, ok := relationNormalized(nt, nr); ok {
			results = append(results, OverlapResult{
				ProfileID:   root.ID,
				ProfileName: root.Name,
				ProfilePath: nr,
				TargetPath:  nt,
				Relation:    rel,
			})
		}
	}
	return results
}

// FindFirstOverlap returns the first overlapping profile root for target, if any.
func FindFirstOverlap(target string, roots []ProfileRoot) (*OverlapResult, bool) {
	overlaps := FindOverlaps(target, roots)
	if len(overlaps) == 0 {
		return nil, false
	}
	return &overlaps[0], true
}

// ProtectedDirsFromConfig collects, normalizes, and deduplicates control-plane
// parent directories from runtime configuration paths. Empty paths are skipped
// before calling filepath.Dir; when rcloneConfigFile is empty, ~/.config/rclone
// is included as the default rclone config directory when os.UserHomeDir succeeds.
func ProtectedDirsFromConfig(rcloneConfigFile, auditDBPath, profilesFile, secretsFile string) []string {
	var candidates []string
	if s := strings.TrimSpace(rcloneConfigFile); s != "" {
		candidates = append(candidates, filepath.Dir(s))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".config", "rclone"))
	}
	for _, raw := range []string{auditDBPath, profilesFile, secretsFile} {
		if s := strings.TrimSpace(raw); s != "" {
			candidates = append(candidates, filepath.Dir(s))
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, dir := range candidates {
		norm, err := NormalizePath(dir)
		if err != nil || norm == "" {
			continue
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

// ValidateLocalPathPolicy enforces control-plane directory protection and
// optional allowed-local-root confinement for local filesystem paths.
// Remote specs (where IsLocalFs returns false) are always allowed.
func ValidateLocalPathPolicy(target string, protectedDirs, allowedRoots []string) error {
	if !IsLocalFs(target) {
		return nil
	}
	normTarget, err := NormalizePath(target)
	if err != nil || normTarget == "" {
		return fmt.Errorf("invalid local path %q", target)
	}

	for _, dir := range protectedDirs {
		normDir, err := NormalizePath(dir)
		if err != nil || normDir == "" {
			continue
		}
		if rel, overlap := relationNormalized(normTarget, normDir); overlap {
			return fmt.Errorf("local path %q overlaps protected control-plane directory (%s)", target, rel)
		}
	}

	hasConfiguredRoot := false
	for _, root := range allowedRoots {
		normRoot, err := NormalizePath(root)
		if err != nil || normRoot == "" {
			continue
		}
		hasConfiguredRoot = true
		if rel, overlap := relationNormalized(normTarget, normRoot); overlap && (rel == RelationEqual || rel == RelationInside) {
			return nil
		}
	}
	if hasConfiguredRoot {
		return fmt.Errorf("local path %q is outside ALLOWED_LOCAL_ROOTS", target)
	}
	return nil
}
