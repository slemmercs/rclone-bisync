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

// DirectoryListing contains directory contents and canary indicator.
type DirectoryListing struct {
	Remote    string                   `json:"remote"`
	Path      string                   `json:"path"`
	HasCanary bool                     `json:"has_canary"`
	Items     []map[string]interface{} `json:"items"`
	Error     string                   `json:"error,omitempty"`
}

// NormalizeFs formats a remote identifier or local path into a valid rclone fs string.
// Absolute or relative local paths are preserved without a trailing colon.
// Remote identifiers are given a trailing colon (e.g., "gdrive:").
// Remote paths with subdirectories (e.g., "onedrive:documents") preserve the remote colon without adding another trailing colon.
func NormalizeFs(remote string) string {
	clean := strings.TrimSpace(remote)
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, ".") || strings.HasPrefix(clean, "~") {
		localClean := strings.TrimRight(strings.TrimLeft(remote, " \t\n\r"), "\t\n\r")
		return strings.TrimSuffix(localClean, ":")
	}
	// Windows drive letter check (e.g., C:\path or C:/path)
	if len(clean) >= 2 && clean[1] == ':' && ((clean[0] >= 'a' && clean[0] <= 'z') || (clean[0] >= 'A' && clean[0] <= 'Z')) {
		if len(clean) == 2 || clean[2] == '/' || clean[2] == '\\' {
			localClean := strings.TrimRight(strings.TrimLeft(remote, " \t\n\r"), "\t\n\r")
			return strings.TrimSuffix(localClean, ":")
		}
	}
	if strings.Contains(clean, ":") {
		return clean
	}
	return clean + ":"
}

// ValidateDestructivePath verifies that a remote and path do not attempt path traversal
// or broad destructive wipes (such as empty or root paths).
func ValidateDestructivePath(fs, remote string) error {
	trimmedRemote := strings.TrimSpace(remote)
	if strings.ContainsAny(trimmedRemote, "\\\r\n\x00") {
		return fmt.Errorf("invalid remote path %q: backslashes and control characters are forbidden", remote)
	}
	cleanRemote := strings.Trim(trimmedRemote, "/")
	if cleanRemote == "" || cleanRemote == "." {
		return fmt.Errorf("destructive operation on empty or root remote path is forbidden")
	}
	if strings.HasPrefix(cleanRemote, "-") {
		return fmt.Errorf("invalid remote path %q: leading hyphens forbidden", remote)
	}
	if strings.Contains(cleanRemote, "..") {
		for _, seg := range strings.Split(cleanRemote, "/") {
			if seg == ".." {
				return fmt.Errorf("path traversal (..) is forbidden in remote path %q", remote)
			}
		}
	}
	cleanFs := strings.TrimSpace(fs)
	if cleanFs == "" {
		return fmt.Errorf("destructive operation with empty fs identifier is forbidden")
	}
	if strings.HasPrefix(cleanFs, "-") {
		return fmt.Errorf("invalid fs identifier %q: leading hyphens forbidden", fs)
	}
	return nil
}

// ListDirectory queries /operations/list to explore contents non-recursively.
func (c *RcloneClient) ListDirectory(ctx context.Context, remote, path string) DirectoryListing {
	return c.listDirectory(ctx, remote, path, false)
}

// ListDirectoryRecursive queries /operations/list recursively to inspect entire subtree.
func (c *RcloneClient) ListDirectoryRecursive(ctx context.Context, remote, path string) DirectoryListing {
	return c.listDirectory(ctx, remote, path, true)
}

func (c *RcloneClient) listDirectory(ctx context.Context, remote, path string, recurse bool) DirectoryListing {
	fs := NormalizeFs(remote)
	cleanPath := strings.Trim(path, "/")

	payload := map[string]interface{}{
		"fs":     fs,
		"remote": cleanPath,
		"opt":    map[string]interface{}{"recurse": recurse},
	}

	listing := DirectoryListing{
		Remote: fs,
		Path:   cleanPath,
		Items:  make([]map[string]interface{}, 0),
	}

	timeout := 10 * time.Second
	if recurse {
		timeout = 30 * time.Second
	}

	resp, body, err := c.post(ctx, "operations/list", payload, timeout)
	if err != nil {
		listing.Error = err.Error()
		return listing
	}
	if resp.StatusCode != http.StatusOK {
		rcErr := ExtractRCError("operations/list", resp.StatusCode, body)
		listing.Error = rcErr.Error()
		return listing
	}

	var res struct {
		List []map[string]interface{} `json:"list"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		listing.Error = err.Error()
		return listing
	}

	listing.Items = res.List
	for _, it := range listing.Items {
		name, _ := it["Name"].(string)
		p, _ := it["Path"].(string)
		isDir, _ := it["IsDir"].(bool)

		if cleanPath != "" {
			if p == "" {
				p = name
			}
			if !strings.HasPrefix(p, cleanPath) {
				p = fmt.Sprintf("%s/%s", cleanPath, p)
				it["Path"] = p
			}
		}
		if !isDir {
			if name == "RCLONE_TEST" || filepath.Base(p) == "RCLONE_TEST" || strings.HasSuffix(p, "/RCLONE_TEST") || p == "RCLONE_TEST" {
				listing.HasCanary = true
			}
		}
	}

	return listing
}

// ListRemoteEntries queries /operations/list and returns standardized directory entries.
func (c *RcloneClient) ListRemoteEntries(ctx context.Context, remote, path string) ([]models.RemoteDirEntry, error) {
	listing := c.ListDirectory(ctx, remote, path)
	if listing.Error != "" {
		return nil, fmt.Errorf("list directory %s:%s failed: %s", remote, path, listing.Error)
	}

	entries := make([]models.RemoteDirEntry, 0, len(listing.Items))
	for _, it := range listing.Items {
		name, _ := it["Name"].(string)
		p, _ := it["Path"].(string)
		isDir, _ := it["IsDir"].(bool)

		var modTime time.Time
		if mtStr, ok := it["ModTime"].(string); ok && mtStr != "" {
			if t, err := time.Parse(time.RFC3339Nano, mtStr); err == nil {
				modTime = t
			} else if t, err := time.Parse(time.RFC3339, mtStr); err == nil {
				modTime = t
			}
		}

		entries = append(entries, models.RemoteDirEntry{
			Name:    name,
			Path:    p,
			IsDir:   isDir,
			ModTime: modTime,
		})
	}

	return entries, nil
}

// TouchFile calls /core/command with "touch" to create/update timestamp on a file.
func (c *RcloneClient) TouchFile(ctx context.Context, remote, path string) (bool, error) {
	fs := NormalizeFs(remote)
	cleanPath := strings.Trim(path, "/")

	var target string
	if strings.HasSuffix(fs, ":") {
		target = fs + cleanPath
	} else {
		target = filepath.Join(fs, cleanPath)
	}

	payload := map[string]interface{}{
		"command": "touch",
		"arg":     []string{target},
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    15 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "core/command", payload, policy)
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, ExtractRCError("core/command", resp.StatusCode, body)
	}

	var cmdResp struct {
		Error  bool   `json:"error"`
		Result string `json:"result"`
	}
	if err := json.Unmarshal(body, &cmdResp); err == nil && cmdResp.Error {
		errMsg := strings.TrimSpace(cmdResp.Result)
		if errMsg == "" {
			errMsg = "unknown error from rclone touch"
		}
		return false, fmt.Errorf("touch failed: %s", errMsg)
	}

	return true, nil
}

// Dedupe calls /core/command with "dedupe".
// If byHash is true, passes "--by-hash" for cross-directory checksum matching.
// If byHash is false, runs standard name deduplication within each directory.
func (c *RcloneClient) Dedupe(ctx context.Context, remote, path, mode string, byHash bool) (string, error) {
	fs := NormalizeFs(remote)
	cleanPath := strings.Trim(path, "/")

	var target string
	if strings.HasSuffix(fs, ":") {
		target = fs + cleanPath
	} else {
		target = filepath.Join(fs, cleanPath)
	}

	if mode == "" {
		mode = "oldest"
	}

	args := []string{}
	if byHash {
		args = append(args, "--by-hash")
	}
	if strings.Contains(strings.ToLower(remote), "onedrive") || strings.Contains(strings.ToLower(target), "onedrive") {
		args = append(args, "--exclude", "Personal Vault/**")
	}
	args = append(args, "--dedupe-mode", mode, target)

	payload := map[string]interface{}{
		"command": "dedupe",
		"arg":     args,
	}

	policy := CallPolicy{
		Idempotent: false,
		Timeout:    60 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "core/command", payload, policy)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", ExtractRCError("core/command", resp.StatusCode, body)
	}

	var cmdResp struct {
		Error  bool   `json:"error"`
		Result string `json:"result"`
	}
	if err := json.Unmarshal(body, &cmdResp); err == nil {
		if cmdResp.Error {
			return "", fmt.Errorf("dedupe error: %s", cmdResp.Result)
		}
		return cmdResp.Result, nil
	}

	return string(body), nil
}

// CopyFile calls /operations/copyfile to copy an individual file.
func (c *RcloneClient) CopyFile(ctx context.Context, srcFs, srcRemote, dstFs, dstRemote string) (bool, error) {
	payload := map[string]string{
		"srcFs":     NormalizeFs(srcFs),
		"srcRemote": srcRemote,
		"dstFs":     NormalizeFs(dstFs),
		"dstRemote": dstRemote,
	}
	policy := CallPolicy{
		Idempotent: false,
		Timeout:    30 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/copyfile", payload, policy)
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, ExtractRCError("operations/copyfile", resp.StatusCode, body)
	}
	return true, nil
}

// CopyDir calls /sync/copy to copy an entire directory tree with optional exclude filter rules.
func (c *RcloneClient) CopyDir(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error) {
	payload := map[string]interface{}{
		"srcFs": NormalizeFs(srcFs),
		"dstFs": NormalizeFs(dstFs),
	}
	if len(excludeRules) > 0 && len(excludeRules[0]) > 0 {
		payload["_filter"] = map[string]interface{}{
			"ExcludeRule": excludeRules[0],
		}
	}
	policy := CallPolicy{
		Idempotent: false,
		Timeout:    120 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "sync/copy", payload, policy)
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, ExtractRCError("sync/copy", resp.StatusCode, body)
	}
	return true, nil
}

func (c *RcloneClient) destructiveDirOp(ctx context.Context, op, fs, remote string, timeout time.Duration) (bool, error) {
	if err := ValidateDestructivePath(fs, remote); err != nil {
		return false, err
	}
	policy := CallPolicy{Idempotent: false, Timeout: timeout, UseGrace: false}
	payload := map[string]string{"fs": NormalizeFs(fs), "remote": strings.Trim(remote, "/")}
	resp, body, err := c.postWithPolicy(ctx, "operations/"+op, payload, policy)
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, ExtractRCError("operations/"+op, resp.StatusCode, body)
	}
	return true, nil
}

// DeleteFile calls /operations/deletefile to delete a single file.
func (c *RcloneClient) DeleteFile(ctx context.Context, fs, remote string) (bool, error) {
	return c.destructiveDirOp(ctx, "deletefile", fs, remote, 20*time.Second)
}

// PurgeDir calls /operations/purge to delete an entire directory.
func (c *RcloneClient) PurgeDir(ctx context.Context, fs, remote string) (bool, error) {
	return c.destructiveDirOp(ctx, "purge", fs, remote, 30*time.Second)
}

// Mkdir calls /operations/mkdir to create a directory on a remote.
func (c *RcloneClient) Mkdir(ctx context.Context, fs, remote string) (bool, error) {
	cleanFs := NormalizeFs(fs)
	cleanRemote := strings.Trim(strings.TrimSpace(remote), "/")
	if cleanRemote != "" && strings.Contains(cleanRemote, "..") {
		for _, seg := range strings.Split(cleanRemote, "/") {
			if seg == ".." {
				return false, fmt.Errorf("path traversal (..) is forbidden in remote path %q", remote)
			}
		}
	}
	payload := map[string]string{
		"fs":     cleanFs,
		"remote": cleanRemote,
	}
	policy := CallPolicy{
		Idempotent: false,
		Timeout:    20 * time.Second,
		UseGrace:   false,
	}
	resp, body, err := c.postWithPolicy(ctx, "operations/mkdir", payload, policy)
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, ExtractRCError("operations/mkdir", resp.StatusCode, body)
	}
	return true, nil
}
