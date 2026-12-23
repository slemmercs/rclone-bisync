package pathguard

import (
	"context"
	"sort"
	"sync"
)

// PathLockManager serializes concurrent operations whose normalized local paths
// overlap (equal, ancestor, or descendant). Lock acquisition is atomic across
// all requested paths, deadlock-free, and cancellable via context.
type PathLockManager struct {
	mu      sync.Mutex
	held    map[int]string
	nextID  int
	changed chan struct{}
}

// NewPathLockManager returns an initialized PathLockManager.
func NewPathLockManager() *PathLockManager {
	return &PathLockManager{
		held:    make(map[int]string),
		changed: make(chan struct{}),
	}
}

// Acquire blocks until none of the local paths in paths overlap any currently
// held path, then atomically claims all of them. Remote specs are ignored.
// The returned release function is idempotent and must be called when done.
func (m *PathLockManager) Acquire(ctx context.Context, paths ...string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	canonical, err := canonicalLocalPaths(paths)
	if err != nil {
		return nil, err
	}
	if len(canonical) == 0 {
		return func() {}, nil
	}

	m.mu.Lock()
	for m.conflictsLocked(canonical) {
		ch := m.changed
		m.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		m.mu.Lock()
	}

	ids := make([]int, len(canonical))
	for i, p := range canonical {
		id := m.nextID
		m.nextID++
		m.held[id] = p
		ids[i] = id
	}
	m.mu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			m.mu.Lock()
			for _, id := range ids {
				delete(m.held, id)
			}
			close(m.changed)
			m.changed = make(chan struct{})
			m.mu.Unlock()
		})
	}
	return release, nil
}

// TryAcquire attempts to claim all local paths without blocking. It returns
// (release, true) on success or (nil, false) if any path overlaps a held lock.
func (m *PathLockManager) TryAcquire(paths ...string) (func(), bool) {
	canonical, err := canonicalLocalPaths(paths)
	if err != nil || len(canonical) == 0 {
		if err != nil {
			return nil, false
		}
		return func() {}, true
	}

	m.mu.Lock()
	if m.conflictsLocked(canonical) {
		m.mu.Unlock()
		return nil, false
	}

	ids := make([]int, len(canonical))
	for i, p := range canonical {
		id := m.nextID
		m.nextID++
		m.held[id] = p
		ids[i] = id
	}
	m.mu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			m.mu.Lock()
			for _, id := range ids {
				delete(m.held, id)
			}
			close(m.changed)
			m.changed = make(chan struct{})
			m.mu.Unlock()
		})
	}
	return release, true
}

func (m *PathLockManager) conflictsLocked(requested []string) bool {
	if len(m.held) == 0 {
		return false
	}
	for _, req := range requested {
		for _, active := range m.held {
			if _, ok := relationNormalized(req, active); ok {
				return true
			}
		}
	}
	return false
}

func canonicalLocalPaths(paths []string) ([]string, error) {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if !IsLocalFs(p) {
			continue
		}
		np, err := NormalizePath(p)
		if err != nil {
			return nil, err
		}
		if np == "" {
			continue
		}
		if _, dup := seen[np]; dup {
			continue
		}
		seen[np] = struct{}{}
		out = append(out, np)
	}
	sort.Strings(out)
	return out, nil
}
