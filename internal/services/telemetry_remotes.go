package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// RemotesCacheItem stores cached remotes summary with timestamp.
type RemotesCacheItem struct {
	Timestamp time.Time
	Data      models.RemotesResponse
}

// GetRemotesSummary queries remotes and storage metrics (default cached).
func (t *TelemetryService) GetRemotesSummary(ctx context.Context) (models.RemotesResponse, error) {
	return t.GetRemotesSummaryCached(ctx, false)
}

// GetRemotesSummaryCached queries remotes and storage metrics with 60s TTL caching.
func (t *TelemetryService) GetRemotesSummaryCached(ctx context.Context, forceRefresh bool) (models.RemotesResponse, error) {
	if t.Client == nil {
		return models.RemotesResponse{}, fmt.Errorf("client not configured")
	}

	if !forceRefresh {
		t.lockMu.Lock()
		if !t.remotesCache.Timestamp.IsZero() && time.Since(t.remotesCache.Timestamp) < 60*time.Second {
			cached := t.remotesCache.Data
			t.lockMu.Unlock()
			return cached, nil
		}
		t.lockMu.Unlock()
	}

	remotes, err := t.Client.ListRemotes(ctx)
	if err != nil {
		return models.RemotesResponse{}, err
	}

	remoteData := make([]map[string]interface{}, 0, len(remotes))
	var totalCap, totalUsed, totalFree int64

	activeRemote := ""
	if t.Config != nil {
		activeRemote = strings.TrimRight(t.Config.RemotePath, ":")
	}

	overlayMap := make(map[string][]map[string]string)
	cryptOverlayMap := make(map[string]string)
	hasherOverlayMap := make(map[string]string)

	type remoteProbe struct {
		cleanName string
		cfg       map[string]interface{}
		fsinfo    map[string]interface{}
		quota     QuotaCacheEntry
	}
	probes := make([]remoteProbe, len(remotes))
	sem := make(chan struct{}, quotaMaxConcurrency)
	var wg sync.WaitGroup
	for i, r := range remotes {
		wg.Add(1)
		go func(idx int, rawName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			cleanName := strings.TrimRight(rawName, ":")
			cfg := t.Client.GetRemoteConfig(ctx, cleanName)
			fsinfo := t.Client.GetRemoteFsInfo(ctx, cleanName)
			quota := t.fetchRemoteQuota(ctx, cleanName, fsinfo, forceRefresh)
			probes[idx] = remoteProbe{
				cleanName: cleanName,
				cfg:       cfg,
				fsinfo:    fsinfo,
				quota:     quota,
			}
		}(i, r)
	}
	wg.Wait()

	for _, p := range probes {
		cleanName := p.cleanName
		cfg := p.cfg
		fsinfo := p.fsinfo
		about := p.quota.About

		rtype := "unknown"
		underlyingPath := ""
		if cfg != nil {
			if at, ok := cfg["type"].(string); ok {
				rtype = at
			}
			if rem, ok := cfg["remote"].(string); ok {
				underlyingPath = strings.TrimSpace(rem)
			}
		}

		typeLabel := strings.ToUpper(rtype)
		if lbl, ok := ProviderLabels[rtype]; ok {
			typeLabel = lbl
		}

		isActive := (cleanName == activeRemote)

		if about != nil && p.quota.Status == "ok" {
			if total, ok := about["total"].(float64); ok {
				totalCap += int64(total)
			}
			if used, ok := about["used"].(float64); ok {
				totalUsed += int64(used)
			}
			if free, ok := about["free"].(float64); ok {
				totalFree += int64(free)
			}
		}

		if about == nil {
			about = make(map[string]interface{})
		}

		canPublicLink := false
		canCleanup := false
		if fsinfo != nil {
			if feat, ok := fsinfo["Features"].(map[string]interface{}); ok {
				if pl, ok := feat["PublicLink"].(bool); ok {
					canPublicLink = pl
				}
				if cu, ok := feat["CleanUp"].(bool); ok {
					canCleanup = cu
				}
			}
		} else {
			canPublicLink = isProviderPublicLinkSupported(rtype)
		}

		underlyingRemote, _ := parseUnderlyingRemote(underlyingPath)
		if underlyingRemote != "" {
			overlayInfo := map[string]string{
				"name": cleanName,
				"type": rtype,
			}
			overlayMap[underlyingRemote] = append(overlayMap[underlyingRemote], overlayInfo)
			if rtype == "crypt" {
				cryptOverlayMap[underlyingRemote] = cleanName
			} else if rtype == "hasher" {
				hasherOverlayMap[underlyingRemote] = cleanName
			}
		}

		item := map[string]interface{}{
			"name":             cleanName,
			"fs":               fmt.Sprintf("%s:", cleanName),
			"type":             rtype,
			"type_label":       typeLabel,
			"is_active_target": isActive,
			"about":            about,
			"quota_status":     p.quota.Status,
			"quota_stale":      p.quota.Stale,
			"supports_about":   p.quota.AboutReady,
			"can_public_link":  canPublicLink,
			"can_cleanup":      canCleanup,
		}
		if p.quota.Error != "" {
			item["quota_error"] = p.quota.Error
		}
		if !p.quota.UpdatedAt.IsZero() {
			item["quota_updated_at"] = p.quota.UpdatedAt.UTC().Format(time.RFC3339)
		}
		if underlyingRemote != "" {
			item["underlying_remote"] = underlyingRemote
		}
		if underlyingPath != "" {
			item["underlying_path"] = underlyingPath
		}
		remoteData = append(remoteData, item)
	}

	// Enrich base remotes with their discovered overlay wrappers
	for _, item := range remoteData {
		name, _ := item["name"].(string)
		if overlays, ok := overlayMap[name]; ok {
			item["overlays"] = overlays
		}
		if cryptName, ok := cryptOverlayMap[name]; ok {
			item["crypt_overlay"] = cryptName
		}
		if hasherName, ok := hasherOverlayMap[name]; ok {
			item["hasher_overlay"] = hasherName
		}
	}

	summary := map[string]interface{}{
		"total_capacity_bytes": totalCap,
		"total_used_bytes":     totalUsed,
		"total_free_bytes":     totalFree,
		"provider_count":       len(remoteData),
	}

	var activeRemoteFormatted interface{}
	if activeRemote != "" {
		activeRemoteFormatted = fmt.Sprintf("%s:", activeRemote)
	}

	resp := models.RemotesResponse{
		Remotes:      remoteData,
		Summary:      summary,
		ActiveRemote: activeRemoteFormatted,
		Count:        len(remoteData),
	}

	t.lockMu.Lock()
	t.remotesCache = RemotesCacheItem{
		Timestamp: time.Now(),
		Data:      resp,
	}
	t.lockMu.Unlock()

	return resp, nil
}

// FlushRemotesCache clears the cached remotes data forcing a fresh query on next read.
func (t *TelemetryService) FlushRemotesCache() {
	if t == nil {
		return
	}
	t.lockMu.Lock()
	defer t.lockMu.Unlock()
	t.remotesCache = RemotesCacheItem{}
	t.quotaCache = make(map[string]QuotaCacheEntry)
}

// isProviderPublicLinkSupported determines whether a provider type natively supports public sharing links.
func isProviderPublicLinkSupported(rtype string) bool {
	switch strings.ToLower(strings.TrimSpace(rtype)) {
	case "drive", "onedrive", "dropbox", "box", "pcloud",
		"yandex", "mega", "mailru", "opendrive", "linkbox",
		"pikpak", "zoho", "protondrive":
		return true
	default:
		return false
	}
}

// parseUnderlyingRemote extracts the base remote identifier and optional subpath from a target remote string.
func parseUnderlyingRemote(remoteTarget string) (baseName string, subpath string) {
	target := strings.TrimSpace(remoteTarget)
	if target == "" {
		return "", ""
	}
	if idx := strings.Index(target, ":"); idx != -1 {
		base := strings.TrimSpace(target[:idx])
		// Check for Windows drive letter (e.g. C:) or local slash prefix
		if len(base) == 1 || strings.HasPrefix(target, "/") || strings.HasPrefix(target, ".") {
			return "", target
		}
		return base, target[idx+1:]
	}
	if !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, ".") && !strings.Contains(target, "/") && !strings.Contains(target, "\\") {
		return target, ""
	}
	return "", target
}
