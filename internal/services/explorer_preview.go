package services

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

const (
	// MaxTextPreviewSize defines maximum preview size for text/code (2 MB).
	MaxTextPreviewSize = 2 * 1024 * 1024
	// MaxImagePreviewSize defines maximum preview size for image data URIs (5 MB).
	MaxImagePreviewSize = 5 * 1024 * 1024
)

// PreviewItem retrieves safe preview payload (UTF-8 text or base64 image data URL) for a file.
func (e *ExplorerService) PreviewItem(ctx context.Context, remote, path string, localBase ...string) (*models.FilePreviewResponse, error) {
	cleanPath := strings.Trim(strings.TrimSpace(path), "/")
	remoteClean := strings.TrimSpace(remote)

	if IsLocalRemote(remoteClean) {
		return e.previewLocalFile(remoteClean, cleanPath, localBase...)
	}

	if hasPathTraversal(remoteClean) || hasPathTraversal(cleanPath) || strings.HasPrefix(remoteClean, ":") {
		return nil, fmt.Errorf("access denied: path traversal detected")
	}

	return e.previewRemoteFile(ctx, remoteClean, cleanPath)
}

func (e *ExplorerService) previewLocalFile(remote, cleanPath string, localBase ...string) (*models.FilePreviewResponse, error) {
	rawBase := ""
	if len(localBase) > 0 && localBase[0] != "" {
		rawBase = localBase[0]
	} else if e.Config != nil {
		rawBase = e.Config.LocalPath
	}
	if rawBase == "" {
		rawBase = "~/gdrive"
	}

	resolvedRel, err := ResolveLocalJailPath(rawBase, remote, cleanPath)
	if err != nil {
		return nil, fmt.Errorf("access denied: path traversal detected")
	}

	root, _, normRel, err := OpenJailedRoot(rawBase, resolvedRel)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("access denied: path traversal detected")
		}
		return nil, fmt.Errorf("file not found: %w", err)
	}
	defer root.Close()

	fi, err := root.Stat(normRel)
	if err != nil {
		return nil, fmt.Errorf("file not found: %w", err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("cannot preview directory")
	}

	f, err := root.Open(normRel)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer f.Close()

	fileName := filepath.Base(normRel)
	size := fi.Size()

	// Sniff initial bytes for MIME detection and binary classification
	sniffBuf := make([]byte, 512)
	nSniff, _ := io.ReadFull(f, sniffBuf)
	mimeType := DetectMimeType(fileName, sniffBuf[:nSniff])

	resp := &models.FilePreviewResponse{
		Remote:   "local",
		Path:     cleanPath,
		Name:     fileName,
		Size:     size,
		MimeType: mimeType,
	}

	if mimeType == "application/pdf" {
		resp.IsBinary = true
		resp.IsPDF = true
		return resp, nil
	}

	if strings.HasPrefix(mimeType, "image/") && mimeType != "image/svg+xml" {
		if size > MaxImagePreviewSize {
			resp.Truncated = true
			resp.Error = "image exceeds maximum preview size of 5MB"
			return resp, nil
		}
		// Reset file offset to beginning for full image read
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("failed to read image file: %w", err)
		}
		imgData, err := io.ReadAll(io.LimitReader(f, MaxImagePreviewSize))
		if err != nil {
			return nil, fmt.Errorf("failed to read image: %w", err)
		}
		resp.DataURL = fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(imgData))
		return resp, nil
	}

	// For text/documents, check binary
	if isBinaryData(mimeType, sniffBuf[:nSniff]) {
		resp.IsBinary = true
		resp.Error = "preview for binary files is not allowed"
		return resp, nil
	}

	// Read up to MaxTextPreviewSize
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	limitReader := io.LimitReader(f, MaxTextPreviewSize+1)
	textBuf, err := io.ReadAll(limitReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read file content: %w", err)
	}

	if isBinaryData(mimeType, textBuf) {
		resp.IsBinary = true
		resp.Error = "preview for binary files is not allowed"
		return resp, nil
	}

	if int64(len(textBuf)) > MaxTextPreviewSize {
		resp.Truncated = true
		resp.Content = string(truncateUTF8(textBuf, MaxTextPreviewSize))
	} else {
		resp.Content = string(textBuf)
	}

	return resp, nil
}

func (e *ExplorerService) previewRemoteFile(ctx context.Context, remote, cleanPath string) (*models.FilePreviewResponse, error) {
	if e.Client == nil {
		return nil, fmt.Errorf("rclone client is not configured")
	}

	item, err := e.Client.StatItem(ctx, remote, cleanPath)
	if err != nil {
		if isDuplicateError(err) {
			return &models.FilePreviewResponse{
				Remote:               remote,
				Path:                 cleanPath,
				Name:                 filepath.Base(cleanPath),
				IsDuplicateCollision: true,
				Error:                "Multiple duplicate files exist with this name on remote storage. File preview is ambiguous until duplicates are resolved via the Deduplication Workspace.",
			}, nil
		}
		return nil, fmt.Errorf("failed to stat remote item: %w", err)
	}

	if isDir, _ := item["IsDir"].(bool); isDir {
		return nil, fmt.Errorf("cannot preview directory")
	}

	fileName, _ := item["Name"].(string)
	if fileName == "" {
		fileName = filepath.Base(cleanPath)
	}

	var size int64
	if s, ok := item["Size"].(float64); ok {
		size = int64(s)
	}

	mimeType, _ := item["MimeType"].(string)
	if mimeType == "" {
		mimeType = DetectMimeType(fileName, nil)
	}

	resp := &models.FilePreviewResponse{
		Remote:   remote,
		Path:     cleanPath,
		Name:     fileName,
		Size:     size,
		MimeType: mimeType,
	}

	if mimeType == "application/pdf" {
		resp.IsBinary = true
		resp.IsPDF = true
		return resp, nil
	}

	if strings.HasPrefix(mimeType, "image/") && mimeType != "image/svg+xml" {
		if size > MaxImagePreviewSize {
			resp.Truncated = true
			resp.Error = "image exceeds maximum preview size of 5MB"
			return resp, nil
		}
		// Attempt direct streaming first (supports >2MB if --rc-serve is active)
		stream, _, streamErr := e.Client.DownloadStream(ctx, remote, cleanPath, MaxImagePreviewSize)
		if streamErr == nil && stream != nil {
			defer stream.Close()
			imgData, readErr := io.ReadAll(io.LimitReader(stream, MaxImagePreviewSize))
			if readErr == nil && len(imgData) > 0 {
				resp.DataURL = fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(imgData))
				return resp, nil
			}
		}
		// Fallback to CatFile clamped to Rclone's 2MB built-in ceiling
		imgData, err := e.Client.CatFile(ctx, remote, cleanPath, 0, client.RcloneGetFileMaxBytes, client.RcloneGetFileMaxBytes)
		if err != nil {
			if isDuplicateError(err) {
				resp.IsDuplicateCollision = true
				resp.Error = "Multiple duplicate files exist with this name on remote storage. Preview stream is ambiguous until duplicates are resolved via the Deduplication Workspace."
				return resp, nil
			}
			if isLimitExceededError(err) {
				resp.Truncated = true
				resp.Error = "Image exceeds Rclone 2MB preview ceiling; download the file to view full resolution."
				return resp, nil
			}
			return nil, fmt.Errorf("failed to read remote image: %w", err)
		}
		resp.DataURL = fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(imgData))
		return resp, nil
	}

	readCount := int64(MaxTextPreviewSize)
	if size > 0 && size < readCount {
		readCount = size
	}
	if size > MaxTextPreviewSize {
		resp.Truncated = true
	}

	buf, err := e.Client.CatFile(ctx, remote, cleanPath, 0, readCount, readCount)
	if err != nil {
		if isDuplicateError(err) {
			resp.IsDuplicateCollision = true
			resp.Error = "Multiple duplicate files exist with this name on remote storage. Preview stream is ambiguous until duplicates are resolved via the Deduplication Workspace."
			return resp, nil
		}
		if isLimitExceededError(err) {
			resp.Truncated = true
			resp.Error = "file exceeds maximum preview limit; download the file to inspect full content"
			return resp, nil
		}
		return nil, fmt.Errorf("failed to read remote file: %w", err)
	}

	if isBinaryData(mimeType, buf) {
		resp.IsBinary = true
		resp.Error = "preview for binary files is not allowed"
		return resp, nil
	}

	if int64(len(buf)) >= MaxTextPreviewSize && size > MaxTextPreviewSize {
		resp.Truncated = true
		resp.Content = string(truncateUTF8(buf, MaxTextPreviewSize))
	} else {
		resp.Content = string(buf)
	}

	return resp, nil
}

// isDuplicateError detects whether an rclone or filesystem error indicates ambiguous duplicate identical filenames.
func isDuplicateError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "found more than one file") ||
		strings.Contains(msg, "duplicate object found") ||
		strings.Contains(msg, "duplicate file")
}

// isLimitExceededError detects whether an rclone error indicates the file exceeded the operations/getfile maxSize ceiling.
func isLimitExceededError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "exceeds maximum limit") ||
		strings.Contains(msg, "maximum limit exceeded") ||
		strings.Contains(msg, "limit exceeded") ||
		strings.Contains(msg, "cannot exceed built-in maximum") ||
		strings.Contains(msg, "maxsize cannot exceed") ||
		strings.Contains(msg, "larger than maxsize") ||
		strings.Contains(msg, "larger than max")
}
