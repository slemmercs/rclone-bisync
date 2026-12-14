package lock

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// ErrLockAlreadyHeld is returned when Acquire is called on an instance that already holds a lock.
var ErrLockAlreadyHeld = errors.New("lock already held by this manager instance")

// CheckPIDExists checks if a process with the given PID is currently active.
func CheckPIDExists(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := unix.Kill(pid, 0)
	if err == nil {
		return true
	}
	return errors.Is(err, unix.EPERM)
}

// LockManager manages an exclusive process lockfile using POSIX flock.
type LockManager struct {
	LockFilePath        string
	StaleTimeoutSeconds int
	CheckStale          bool

	mu   sync.Mutex
	file *os.File
}

// NewLockManager creates a new LockManager instance.
func NewLockManager(lockFilePath string, staleTimeoutSeconds int, checkStale bool) *LockManager {
	if staleTimeoutSeconds <= 0 {
		staleTimeoutSeconds = 3600
	}
	return &LockManager{
		LockFilePath:        lockFilePath,
		StaleTimeoutSeconds: staleTimeoutSeconds,
		CheckStale:          checkStale,
	}
}

// Acquire acquires an exclusive lock without truncation until acquired.
// Returns (true, nil) if successfully acquired, (false, nil) if held by another process,
// or (false, err) on system/permission errors.
func (lm *LockManager) Acquire() (bool, error) {
	lm.mu.Lock()
	defer lm.mu.Unlock()

	if lm.file != nil {
		return false, ErrLockAlreadyHeld
	}

	if err := os.MkdirAll(filepath.Dir(lm.LockFilePath), 0700); err != nil {
		return false, fmt.Errorf("failed to create lock directory: %w", err)
	}

	f, err := os.OpenFile(lm.LockFilePath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return false, fmt.Errorf("failed to open lock file: %w", err)
	}

	// Attempt non-blocking exclusive flock with brief bounded retry against transient shared-lock probes
	var locked bool
	for attempt := 0; attempt < 3; attempt++ {
		locked, err = flockExclusiveNonBlocking(f)
		if err != nil {
			_ = f.Close()
			return false, err
		}
		if locked {
			break
		}
		if attempt < 2 {
			time.Sleep(2 * time.Millisecond)
		}
	}

	if !locked {
		_ = f.Close()
		return false, nil
	}

	// Acquired lock: safe to truncate and write PID
	if err := f.Truncate(0); err != nil {
		_ = flockUnlock(f)
		_ = f.Close()
		return false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = flockUnlock(f)
		_ = f.Close()
		return false, err
	}
	pidStr := strconv.Itoa(os.Getpid())
	if _, err := f.WriteString(pidStr); err != nil {
		_ = flockUnlock(f)
		_ = f.Close()
		return false, err
	}
	_ = f.Sync()

	lm.file = f
	return true, nil
}

// Release unlocks and closes the lockfile.
func (lm *LockManager) Release() error {
	lm.mu.Lock()
	defer lm.mu.Unlock()

	if lm.file == nil {
		return nil
	}

	// Truncate PID content before releasing to prevent stale PID remnants
	_ = lm.file.Truncate(0)
	_ = lm.file.Sync()

	flockErr := flockUnlock(lm.file)
	closeErr := lm.file.Close()
	lm.file = nil

	if flockErr != nil {
		return flockErr
	}
	return closeErr
}

// IsLocked checks whether the given lockfile is actively held by an exclusive lock.
func IsLocked(lockFilePath string) bool {
	if _, err := os.Stat(lockFilePath); os.IsNotExist(err) {
		return false
	}

	// #nosec G304 - checking state of lockfile
	f, err := os.Open(filepath.Clean(lockFilePath))
	if err != nil {
		return false
	}
	defer f.Close()

	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB)
		if err == nil {
			_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
			return false // Acquired shared lock => not exclusively locked
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return true // Exclusively locked
		}
		return false
	}
}

func flockExclusiveNonBlocking(f *os.File) (bool, error) {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return false, nil
		}
		return false, err
	}
}

func flockUnlock(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_UN)
		if err == nil || !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}
