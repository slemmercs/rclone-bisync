package client

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// versionCache caches the running rclone version keyed to the daemon's executeId.
// It never holds mu across network I/O; concurrent refreshes are coalesced via singleflight.
type versionCache struct {
	mu        sync.RWMutex
	executeID string
	version   string
	group     singleflight.Group
}

func (vc *versionCache) get(executeID string) (string, bool) {
	vc.mu.RLock()
	defer vc.mu.RUnlock()
	if vc.version == "" {
		return "", false
	}
	if executeID != "" && vc.executeID != executeID {
		return "", false
	}
	return vc.version, true
}

func (vc *versionCache) set(executeID, version string) {
	if version == "" {
		return
	}
	vc.mu.Lock()
	defer vc.mu.Unlock()
	// Re-check: avoid overwriting a newer executeID if an older call finished late.
	if executeID != "" && vc.executeID != "" && vc.executeID != executeID && vc.version != "" {
		vc.executeID = executeID
		vc.version = version
		return
	}
	vc.executeID = executeID
	vc.version = version
}

func (vc *versionCache) invalidate() {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	vc.executeID = ""
	vc.version = ""
}

// InvalidateVersionCache clears the cached rclone version so the next lookup refreshes from /core/version.
func (c *RcloneClient) InvalidateVersionCache() {
	if c == nil {
		return
	}
	c.verCache.invalidate()
}

// RcloneVersion returns the running rclone daemon version keyed to executeID.
// Concurrent misses for the same executeID are deduplicated without holding the cache mutex during I/O.
// Fails soft returning "" on error, timeout, or invalid response.
func (c *RcloneClient) RcloneVersion(ctx context.Context, executeID string) string {
	if c == nil {
		return ""
	}
	if v, ok := c.verCache.get(executeID); ok {
		return v
	}

	key := executeID
	if key == "" {
		key = "__default__"
	}

	res, _, _ := c.verCache.group.Do(key, func() (interface{}, error) {
		if v, ok := c.verCache.get(executeID); ok {
			return v, nil
		}
		fetchCtx := ctx
		if fetchCtx == nil {
			fetchCtx = context.Background()
		}
		resp, body, err := c.postWithPolicy(fetchCtx, "/core/version", nil, CallPolicy{
			Idempotent: false,
			Timeout:    3 * time.Second,
			UseGrace:   false,
		})
		if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
			return "", nil
		}
		var payload struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(body, &payload); err != nil || payload.Version == "" {
			return "", nil
		}
		c.verCache.set(executeID, payload.Version)
		return payload.Version, nil
	})
	if v, ok := res.(string); ok {
		return v
	}
	return ""
}
