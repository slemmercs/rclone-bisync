package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// MoveFile moves a single file between remote or local filesystems via rclone RC operations/movefile.
func (c *RcloneClient) MoveFile(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) error {
	if err := ValidateDestructivePath(srcFs, srcRemote); err != nil {
		return fmt.Errorf("invalid src path: %w", err)
	}
	if err := ValidateDestructivePath(dstFs, dstRemote); err != nil {
		return fmt.Errorf("invalid dst path: %w", err)
	}
	payload := map[string]interface{}{
		"srcFs":     NormalizeFs(srcFs),
		"srcRemote": strings.Trim(strings.TrimSpace(srcRemote), "/"),
		"dstFs":     NormalizeFs(dstFs),
		"dstRemote": strings.Trim(strings.TrimSpace(dstRemote), "/"),
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    60 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/movefile", payload, policy)
	if err != nil {
		return fmt.Errorf("movefile request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return ExtractRCError("operations/movefile", resp.StatusCode, body)
	}
	return nil
}

// MoveDir moves a directory from srcFs to dstFs via rclone RC operations/movedir.
func (c *RcloneClient) MoveDir(ctx context.Context, srcFs, dstFs string) error {
	cleanSrc := strings.TrimSpace(srcFs)
	cleanDst := strings.TrimSpace(dstFs)
	if cleanSrc == "" || cleanDst == "" {
		return fmt.Errorf("source or destination fs cannot be empty")
	}
	if strings.HasPrefix(cleanSrc, "-") || strings.HasPrefix(cleanDst, "-") {
		return fmt.Errorf("leading hyphens forbidden in fs identifier")
	}
	for _, part := range []string{cleanSrc, cleanDst} {
		pathPart := part
		if idx := strings.Index(part, ":"); idx != -1 {
			pathPart = part[idx+1:]
		}
		for _, seg := range strings.Split(filepath.ToSlash(filepath.Clean(pathPart)), "/") {
			if seg == ".." {
				return fmt.Errorf("path traversal (..) forbidden in MoveDir: %q", part)
			}
		}
	}
	payload := map[string]interface{}{
		"srcFs": NormalizeFs(srcFs),
		"dstFs": NormalizeFs(dstFs),
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    120 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/movedir", payload, policy)
	if err != nil {
		return fmt.Errorf("movedir request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return ExtractRCError("operations/movedir", resp.StatusCode, body)
	}
	return nil
}

// Purge recursively purges a directory and all its contents via rclone RC operations/purge.
func (c *RcloneClient) Purge(ctx context.Context, fs, remote string) error {
	if err := ValidateDestructivePath(fs, remote); err != nil {
		return err
	}
	payload := map[string]interface{}{
		"fs":     NormalizeFs(fs),
		"remote": strings.Trim(strings.TrimSpace(remote), "/"),
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    60 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/purge", payload, policy)
	if err != nil {
		return fmt.Errorf("purge request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return ExtractRCError("operations/purge", resp.StatusCode, body)
	}
	return nil
}

// PublicLink retrieves or removes a public share link for an item via rclone RC operations/publiclink.
func (c *RcloneClient) PublicLink(ctx context.Context, fs, remote string, unlink bool) (*models.PublicLinkResponse, error) {
	payload := map[string]interface{}{
		"fs":     NormalizeFs(fs),
		"remote": strings.Trim(strings.TrimSpace(remote), "/"),
		"unlink": unlink,
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    30 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/publiclink", payload, policy)
	if err != nil {
		return nil, fmt.Errorf("publiclink request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		rcErr := ExtractRCError("operations/publiclink", resp.StatusCode, body)
		msgLower := strings.ToLower(rcErr.Message)
		if strings.Contains(msgLower, "not supported") || strings.Contains(msgLower, "doesn't support") {
			return &models.PublicLinkResponse{
				Status:    "error",
				Supported: false,
				Error:     "Remote provider does not support public sharing links",
			}, nil
		}
		return nil, rcErr
	}

	var res struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("failed to parse publiclink response: %w", err)
	}

	return &models.PublicLinkResponse{
		Status:    "success",
		URL:       res.URL,
		Supported: true,
	}, nil
}

// TriggerCheck calls operations/check?_async=true and returns the job ID integer.
func (c *RcloneClient) TriggerCheck(ctx context.Context, srcFs, dstFs string, download, oneWay bool) (int, error) {
	payload := map[string]interface{}{
		"srcFs": NormalizeFs(srcFs),
		"dstFs": NormalizeFs(dstFs),
	}
	if download {
		payload["download"] = true
	}
	if oneWay {
		payload["oneway"] = true
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    30 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/check?_async=true", payload, policy)
	if err != nil {
		return 0, fmt.Errorf("trigger check failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, ExtractRCError("operations/check", resp.StatusCode, body)
	}

	var res struct {
		JobID int `json:"jobid"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return 0, fmt.Errorf("failed to parse check jobid: %w", err)
	}
	if res.JobID == 0 {
		return 0, fmt.Errorf("rclone RC returned 0 or missing jobid for operations/check: %s", string(body))
	}

	return res.JobID, nil
}
