package server

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/services"
)

// handleExplorerPreview serves file previews (UTF-8 text or base64 image data URIs) with jail confinement.
func (s *Server) handleExplorerPreview(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "explorer service is not available"})
		return
	}

	remote := r.URL.Query().Get("remote")
	path := r.URL.Query().Get("path")
	profileID := r.URL.Query().Get("profile_id")

	if strings.TrimSpace(path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "path parameter is required"})
		return
	}

	localBase := s.resolveLocalPath(profileID)
	if err := s.checkExplorerLocalPathPolicy(remote, path, localBase); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.ExplorerService.PreviewItem(r.Context(), remote, path, localBase)
	if err != nil {
		status := http.StatusInternalServerError
		errLower := strings.ToLower(err.Error())
		if strings.Contains(errLower, "access denied") || strings.Contains(errLower, "traversal") {
			status = http.StatusForbidden
		} else if strings.Contains(errLower, "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(errLower, "cannot preview directory") {
			status = http.StatusBadRequest
		} else if strings.Contains(errLower, "duplicate") || strings.Contains(errLower, "found more than one file") {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// handleExplorerDownload streams a single file directly to the client with appropriate headers.
func (s *Server) handleExplorerDownload(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "explorer service is not available"})
		return
	}

	remote := r.URL.Query().Get("remote")
	path := r.URL.Query().Get("path")
	profileID := r.URL.Query().Get("profile_id")

	if strings.TrimSpace(path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "path parameter is required"})
		return
	}

	localBase := s.resolveLocalPath(profileID)
	if err := s.checkExplorerLocalPathPolicy(remote, path, localBase); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	stream, name, size, err := s.ExplorerService.DownloadStream(r.Context(), remote, path, localBase)
	if err != nil {
		status := http.StatusInternalServerError
		errLower := strings.ToLower(err.Error())
		if strings.Contains(errLower, "access denied") || strings.Contains(errLower, "traversal") {
			status = http.StatusForbidden
		} else if strings.Contains(errLower, "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(errLower, "cannot download directory") {
			status = http.StatusBadRequest
		} else if strings.Contains(errLower, "duplicate") || strings.Contains(errLower, "found more than one file") {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	defer stream.Close()

	if name == "" {
		name = filepath.Base(path)
	}

	// Security hardening against Stored XSS and MIME sniffing in browser contexts
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")

	safeName := sanitizeHeaderFilename(name)
	inline := r.URL.Query().Get("inline") == "true" || r.URL.Query().Get("inline") == "1"
	mimeType := services.DetectMimeType(name, nil)

	// Strictly restrict inline rendering to non-executable media and documents.
	// Active document types (.svg, .html, .xml, .js) are unconditionally downgraded to attachment.
	if inline && !isActiveDocument(name, mimeType) && isSafeInlineMime(mimeType) {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, safeName))
		w.Header().Set("Content-Type", mimeType)
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stream)
}

// sanitizeHeaderFilename removes newline characters and quotes to prevent HTTP response splitting / header injection.
func sanitizeHeaderFilename(filename string) string {
	clean := filepath.Base(filename)
	clean = strings.ReplaceAll(clean, "\r", "")
	clean = strings.ReplaceAll(clean, "\n", "")
	clean = strings.ReplaceAll(clean, `"`, "")
	if clean == "" || clean == "." {
		return "download"
	}
	return clean
}

// isActiveDocument identifies files and MIME types that can contain executable scripts or active XML/HTML DOMs.
// These are unconditionally blocked from inline browser presentation to prevent Stored XSS.
func isActiveDocument(name, mimeType string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html", ".htm", ".xhtml", ".svg", ".xml", ".js", ".mjs", ".php":
		return true
	}
	baseType := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	if baseType == "image/svg+xml" ||
		strings.Contains(baseType, "html") ||
		strings.Contains(baseType, "xml") ||
		strings.Contains(baseType, "javascript") {
		return true
	}
	return false
}

// isSafeInlineMime determines if a MIME type is safe to display inline in a browser sandbox without XSS risks.
func isSafeInlineMime(mimeType string) bool {
	baseType := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	// Explicitly reject image/svg+xml and any active markup BEFORE evaluating media types
	if baseType == "image/svg+xml" || strings.Contains(baseType, "xml") || strings.Contains(baseType, "html") {
		return false
	}
	switch baseType {
	case "application/pdf",
		"image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/vnd.microsoft.icon",
		"text/plain":
		return true
	}
	if strings.HasPrefix(baseType, "audio/") || strings.HasPrefix(baseType, "video/") {
		return true
	}
	return false
}
