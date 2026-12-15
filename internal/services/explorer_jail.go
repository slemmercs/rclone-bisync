package services

import (
	"os"
	"path/filepath"
	"strings"
)

// resolveBaseRealPath resolves cleanBase to its canonical physical path,
// safely handling not-yet-created directories by resolving their closest existing ancestor.
func resolveBaseRealPath(cleanBase string) (string, bool) {
	realBase, err := filepath.EvalSymlinks(cleanBase)
	if err == nil {
		return realBase, true
	}
	if !os.IsNotExist(err) {
		return "", false
	}

	curr := cleanBase
	for {
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
		realParent, pErr := filepath.EvalSymlinks(curr)
		if pErr == nil {
			rel, rErr := filepath.Rel(curr, cleanBase)
			if rErr != nil || strings.HasPrefix(rel, "..") || hasPathTraversal(rel) {
				return "", false
			}
			return filepath.Join(realParent, rel), true
		}
		if !os.IsNotExist(pErr) {
			return "", false
		}
	}
	return cleanBase, true
}

// IsLocalPathJailed verifies that relPath resolved against rawBaseDir is strictly contained inside rawBaseDir.
// It resolves real paths on disk using filepath.EvalSymlinks to prevent symlink jail escapes.
// It returns baseAbs, targetAbs, and true if safe, or false if path traversal is detected.
func IsLocalPathJailed(rawBaseDir, relPath string) (string, string, bool) {
	if hasPathTraversal(relPath) {
		return "", "", false
	}
	if strings.HasPrefix(rawBaseDir, "~") {
		home, _ := os.UserHomeDir()
		rawBaseDir = filepath.Join(home, strings.TrimPrefix(rawBaseDir, "~"))
	}
	baseDir, err := filepath.Abs(rawBaseDir)
	if err != nil {
		return "", "", false
	}
	cleanBase := filepath.Clean(baseDir)
	basePrefix := cleanBase + string(filepath.Separator)

	targetDir, err := filepath.Abs(filepath.Join(cleanBase, relPath))
	if err != nil {
		return cleanBase, "", false
	}
	cleanTarget := filepath.Clean(targetDir)

	// First: lexical confinement check
	if !strings.HasPrefix(cleanTarget, basePrefix) && cleanTarget != cleanBase {
		return cleanBase, "", false
	}
	rel, err := filepath.Rel(cleanBase, cleanTarget)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return cleanBase, "", false
	}
	safeTarget := filepath.Join(cleanBase, rel)
	if !strings.HasPrefix(safeTarget, basePrefix) && safeTarget != cleanBase {
		return cleanBase, "", false
	}

	// Second: symlink realpath confinement check
	realBase, baseOk := resolveBaseRealPath(cleanBase)
	if !baseOk {
		return cleanBase, "", false
	}
	realBasePrefix := realBase + string(filepath.Separator)

	// Verify every intermediate path segment from cleanBase down to safeTarget against symlink jail escapes
	relFromBase, rErr := filepath.Rel(cleanBase, safeTarget)
	if rErr == nil && relFromBase != "." {
		parts := strings.Split(relFromBase, string(filepath.Separator))
		curr := cleanBase
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			if part == ".." {
				return cleanBase, "", false
			}
			curr = filepath.Join(curr, part)
			cleanCurr := filepath.Clean(curr)
			relCurr, err := filepath.Rel(cleanBase, cleanCurr)
			if err != nil || strings.HasPrefix(relCurr, "..") {
				return cleanBase, "", false
			}
			if !strings.HasPrefix(cleanCurr, basePrefix) {
				return cleanBase, "", false
			}
			fi, lstatErr := os.Lstat(cleanCurr)
			if lstatErr == nil && fi.Mode()&os.ModeSymlink != 0 {
				linkDest, err := os.Readlink(cleanCurr)
				if err != nil {
					return cleanBase, "", false
				}
				if !filepath.IsAbs(linkDest) {
					linkDest = filepath.Join(filepath.Dir(curr), linkDest)
				}
				cleanDest := filepath.Clean(linkDest)

				if realDest, err := filepath.EvalSymlinks(cleanDest); err == nil {
					if realDest != realBase && !strings.HasPrefix(realDest, realBasePrefix) {
						return cleanBase, "", false
					}
					realRel, err := filepath.Rel(realBase, realDest)
					if err != nil || strings.HasPrefix(realRel, "..") {
						return cleanBase, "", false
					}
				} else if os.IsNotExist(err) {
					// Destination is dangling (does not exist yet)
					insideClean := false
					if bRel, bErr := filepath.Rel(cleanBase, cleanDest); bErr == nil && !strings.HasPrefix(bRel, "..") && !filepath.IsAbs(bRel) {
						insideClean = true
					}
					insideReal := false
					if rRel, rErr := filepath.Rel(realBase, cleanDest); rErr == nil && !strings.HasPrefix(rRel, "..") && !filepath.IsAbs(rRel) {
						insideReal = true
					}
					if !insideClean && !insideReal {
						return cleanBase, "", false
					}

					// Check closest existing ancestor of the dangling target
					ancestor := filepath.Dir(cleanDest)
					for {
						if realAnc, aErr := filepath.EvalSymlinks(ancestor); aErr == nil {
							if realAnc != realBase && !strings.HasPrefix(realAnc, realBasePrefix) {
								return cleanBase, "", false
							}
							realRel, rErr := filepath.Rel(realBase, realAnc)
							if rErr != nil || strings.HasPrefix(realRel, "..") {
								return cleanBase, "", false
							}
							break
						} else if !os.IsNotExist(aErr) {
							return cleanBase, "", false
						}
						nextAnc := filepath.Dir(ancestor)
						if nextAnc == ancestor {
							break
						}
						ancestor = nextAnc
					}
				} else {
					return cleanBase, "", false
				}
			} else if lstatErr != nil && !os.IsNotExist(lstatErr) {
				return cleanBase, "", false
			}
		}
	}

	realTarget, err := filepath.EvalSymlinks(safeTarget)
	if err == nil {
		if realTarget != realBase && !strings.HasPrefix(realTarget, realBasePrefix) {
			return cleanBase, "", false
		}
		realRel, err := filepath.Rel(realBase, realTarget)
		if err != nil || strings.HasPrefix(realRel, "..") {
			return cleanBase, "", false
		}
	} else if os.IsNotExist(err) {
		// Target does not exist yet (e.g. file to be created or copied)
		// Verify closest existing parent directory below cleanBase
		parentDir := filepath.Dir(safeTarget)
		for {
			if parentDir == cleanBase {
				break
			}
			if realParent, pErr := filepath.EvalSymlinks(parentDir); pErr == nil {
				if realParent != realBase && !strings.HasPrefix(realParent, realBasePrefix) {
					return cleanBase, "", false
				}
				realRel, rErr := filepath.Rel(realBase, realParent)
				if rErr != nil || strings.HasPrefix(realRel, "..") {
					return cleanBase, "", false
				}
				break
			} else if !os.IsNotExist(pErr) {
				return cleanBase, "", false
			}
			nextParent := filepath.Dir(parentDir)
			if nextParent == parentDir {
				break
			}
			parentDir = nextParent
		}
	} else {
		return cleanBase, "", false
	}

	return cleanBase, safeTarget, true
}

func isLocalPathJailed(rawBaseDir, relPath string) (string, string, bool) {
	return IsLocalPathJailed(rawBaseDir, relPath)
}

// OpenJailedRoot validates rawBaseDir and relPath with IsLocalPathJailed,
// computes the relative path normalized for io/fs and os.Root,
// and opens an *os.Root capability handle on cleanBase.
// If access is denied due to traversal, os.ErrPermission is returned.
func OpenJailedRoot(rawBaseDir, relPath string) (*os.Root, string, string, error) {
	cleanBase, targetAbs, ok := IsLocalPathJailed(rawBaseDir, relPath)
	if !ok {
		return nil, "", "", os.ErrPermission
	}
	rel, err := filepath.Rel(cleanBase, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil, cleanBase, "", os.ErrPermission
	}
	normRel := filepath.ToSlash(rel)
	if normRel == "" || normRel == "/" {
		normRel = "."
	}
	root, err := os.OpenRoot(cleanBase)
	if err != nil {
		return nil, cleanBase, normRel, err
	}
	return root, cleanBase, normRel, nil
}

