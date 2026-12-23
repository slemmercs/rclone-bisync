package services

import (
	"context"
	"strings"
	"time"
)

const (
	quotaSuccessTTL     = 5 * time.Minute
	quotaErrorTTL       = 45 * time.Second
	quotaMaxConcurrency = 4
)

// QuotaCacheEntry caches a single remote's quota lookup result with TTL and status metadata.
type QuotaCacheEntry struct {
	Status     string
	About      map[string]interface{}
	Error      string
	Stale      bool
	UpdatedAt  time.Time
	ExpiresAt  time.Time
	AboutReady bool
}

type quotaFlight struct {
	done  chan struct{}
	entry QuotaCacheEntry
}

func fsinfoSupportsAbout(fsinfo map[string]interface{}) (known bool, supported bool) {
	if fsinfo == nil {
		return false, true
	}
	feat, ok := fsinfo["Features"].(map[string]interface{})
	if !ok {
		return false, true
	}
	val, exists := feat["About"]
	if !exists {
		return false, true
	}
	b, ok := val.(bool)
	if !ok {
		return false, true
	}
	return true, b
}

func copyAboutMap(src map[string]interface{}) map[string]interface{} {
	if src == nil {
		return map[string]interface{}{}
	}
	dst := make(map[string]interface{}, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (t *TelemetryService) ensureQuotaMapsLocked() {
	if t.quotaCache == nil {
		t.quotaCache = make(map[string]QuotaCacheEntry)
	}
	if t.quotaInflight == nil {
		t.quotaInflight = make(map[string]*quotaFlight)
	}
}

// InvalidateQuota removes any cached quota entry for the given remote name so the next lookup refreshes it.
func (t *TelemetryService) InvalidateQuota(cleanName string) {
	if t == nil {
		return
	}
	t.lockMu.Lock()
	defer t.lockMu.Unlock()
	if t.quotaCache != nil {
		delete(t.quotaCache, cleanName)
	}
}

// fetchRemoteQuota performs a capability-gated, TTL-cached, singleflight-coalesced quota lookup.
func (t *TelemetryService) fetchRemoteQuota(ctx context.Context, cleanName string, fsinfo map[string]interface{}, forceRefresh bool) QuotaCacheEntry {
	now := time.Now()

	t.lockMu.Lock()
	t.ensureQuotaMapsLocked()
	cached, hasCached := t.quotaCache[cleanName]
	if !forceRefresh && hasCached && now.Before(cached.ExpiresAt) {
		res := cached
		res.About = copyAboutMap(cached.About)
		t.lockMu.Unlock()
		return res
	}
	if flight, inFlight := t.quotaInflight[cleanName]; inFlight {
		t.lockMu.Unlock()
		select {
		case <-flight.done:
			res := flight.entry
			res.About = copyAboutMap(flight.entry.About)
			return res
		case <-ctx.Done():
			if hasCached {
				res := cached
				res.Stale = true
				res.About = copyAboutMap(cached.About)
				return res
			}
			return QuotaCacheEntry{Status: "error", Error: ctx.Err().Error(), About: map[string]interface{}{}}
		}
	}
	flight := &quotaFlight{done: make(chan struct{})}
	t.quotaInflight[cleanName] = flight
	t.lockMu.Unlock()

	entry := t.executeQuotaLookup(ctx, cleanName, fsinfo, cached, hasCached, forceRefresh)

	t.lockMu.Lock()
	t.ensureQuotaMapsLocked()
	t.quotaCache[cleanName] = entry
	flight.entry = entry
	close(flight.done)
	delete(t.quotaInflight, cleanName)
	t.lockMu.Unlock()

	res := entry
	res.About = copyAboutMap(entry.About)
	return res
}

func (t *TelemetryService) executeQuotaLookup(
	ctx context.Context,
	cleanName string,
	fsinfo map[string]interface{},
	stale QuotaCacheEntry,
	hasStale bool,
	forceRefresh bool,
) QuotaCacheEntry {
	now := time.Now()
	if known, supported := fsinfoSupportsAbout(fsinfo); known && !supported {
		return QuotaCacheEntry{
			Status:     "unsupported",
			About:      map[string]interface{}{},
			UpdatedAt:  now,
			ExpiresAt:  now.Add(quotaSuccessTTL),
			AboutReady: false,
		}
	}

	about, err := t.Client.GetRemoteAboutWithError(ctx, cleanName)
	if err != nil {
		errMsg := strings.TrimSpace(err.Error())
		if hasStale && !forceRefresh && stale.Status == "ok" {
			return QuotaCacheEntry{
				Status:     stale.Status,
				About:      copyAboutMap(stale.About),
				Error:      errMsg,
				Stale:      true,
				UpdatedAt:  stale.UpdatedAt,
				ExpiresAt:  now.Add(quotaErrorTTL),
				AboutReady: true,
			}
		}
		return QuotaCacheEntry{
			Status:     "error",
			About:      map[string]interface{}{},
			Error:      errMsg,
			UpdatedAt:  now,
			ExpiresAt:  now.Add(quotaErrorTTL),
			AboutReady: true,
		}
	}

	if about == nil {
		about = map[string]interface{}{}
	}
	total, hasTotal := about["total"].(float64)
	status := "ok"
	if !hasTotal || total <= 0 {
		status = "unmetered"
	}

	return QuotaCacheEntry{
		Status:     status,
		About:      copyAboutMap(about),
		UpdatedAt:  now,
		ExpiresAt:  now.Add(quotaSuccessTTL),
		AboutReady: true,
	}
}
