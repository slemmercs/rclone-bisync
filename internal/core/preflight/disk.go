package preflight

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const bytesPerGB = 1024 * 1024 * 1024

// MaxMinFreeSpaceGB is the largest finite GB value representable in uint64 bytes without overflow.
const MaxMinFreeSpaceGB = float64(math.MaxUint64) / float64(bytesPerGB)

// StatfsFunc returns available free bytes on the filesystem hosting path.
// Callers may inject a fake in unit tests.
type StatfsFunc func(path string) (uint64, error)

// DiskSpaceResult describes the outcome of a pre-flight free-disk-space check.
type DiskSpaceResult struct {
	TargetDir      string `json:"target_dir"`
	ResolvedDir    string `json:"resolved_dir"`
	AvailableBytes uint64 `json:"available_bytes"`
	RequiredBytes  uint64 `json:"required_bytes"`
	OK             bool   `json:"ok"`
	Message        string `json:"message"`
	Err            error  `json:"-"`
}

// DefaultStatfs queries available unprivileged disk space using unix.Statfs.
func DefaultStatfs(path string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0, fmt.Errorf("invalid disk block size reported by filesystem: %d", stat.Bsize)
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}

// resolveExistingDir resolves relative paths against cwd and walks up until an existing directory is found.
func resolveExistingDir(dir string) string {
	targetDir := dir
	if targetDir != "" && !filepath.IsAbs(targetDir) {
		if abs, err := filepath.Abs(targetDir); err == nil {
			targetDir = abs
		}
	}
	for targetDir != "" && targetDir != "/" && targetDir != "." {
		if fi, err := os.Stat(targetDir); err == nil && fi.IsDir() {
			return targetDir
		}
		parent := filepath.Dir(targetDir)
		if parent == targetDir {
			break
		}
		targetDir = parent
	}
	if targetDir == "" || targetDir == "." {
		return "/"
	}
	return targetDir
}

// CheckFreeDiskSpace verifies that the filesystem hosting dir has at least minFreeGB free.
// Setting minFreeGB <= 0 disables the check and returns OK: true immediately.
func CheckFreeDiskSpace(dir string, minFreeGB float64, statfsFn StatfsFunc) DiskSpaceResult {
	res := DiskSpaceResult{
		TargetDir: dir,
		OK:        true,
	}
	if math.IsNaN(minFreeGB) || math.IsInf(minFreeGB, 0) || minFreeGB > MaxMinFreeSpaceGB {
		res.OK = false
		res.Err = fmt.Errorf("invalid min_free_space_gb threshold: %v", minFreeGB)
		res.Message = res.Err.Error()
		return res
	}
	if minFreeGB <= 0 {
		res.Message = "pre-flight disk space check disabled"
		return res
	}
	if dir == "" {
		res.OK = false
		res.Err = fmt.Errorf("cannot check free disk space: local directory path is empty")
		res.Message = res.Err.Error()
		return res
	}
	if statfsFn == nil {
		statfsFn = DefaultStatfs
	}

	resolved := resolveExistingDir(dir)
	res.ResolvedDir = resolved
	reqFloat := minFreeGB * float64(bytesPerGB)
	var required uint64
	if reqFloat >= float64(math.MaxUint64) {
		required = math.MaxUint64
	} else {
		required = uint64(reqFloat)
	}
	res.RequiredBytes = required

	avail, err := statfsFn(resolved)
	if err != nil {
		res.OK = false
		res.Err = fmt.Errorf("failed to check free disk space on %q: %w", resolved, err)
		res.Message = res.Err.Error()
		return res
	}
	res.AvailableBytes = avail

	if avail < required {
		availGB := float64(avail) / float64(bytesPerGB)
		res.OK = false
		res.Err = fmt.Errorf(
			"insufficient disk space on %q: available %.2f GB, required %.2f GB (MIN_FREE_SPACE_GB)",
			resolved, availGB, minFreeGB,
		)
		res.Message = res.Err.Error()
		return res
	}

	availGB := float64(avail) / float64(bytesPerGB)
	res.Message = fmt.Sprintf("disk space OK on %q: %.2f GB available (min %.2f GB)", resolved, availGB, minFreeGB)
	return res
}
