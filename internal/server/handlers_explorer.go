package server

import (
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func (s *Server) resolveLocalPath(profileID string) string {
	if s.ProfileService != nil && profileID != "" {
		if p, err := s.ProfileService.Get(profileID); err == nil && p != nil && p.LocalPath != "" {
			return p.LocalPath
		}
	}
	cfg := s.currentConfig()
	if cfg != nil && cfg.LocalPath != "" {
		return cfg.LocalPath
	}
	return "~/gdrive"
}

func (s *Server) resolveExcludePatterns(profileID string) []string {
	if s.ProfileService != nil && profileID != "" {
		if p, err := s.ProfileService.Get(profileID); err == nil && p != nil && len(p.ExcludePatterns) > 0 {
			return p.ExcludePatterns
		}
	}
	cfg := s.currentConfig()
	if cfg != nil && len(cfg.RcloneCommonArgs) > 0 {
		var rules []string
		for i := 0; i < len(cfg.RcloneCommonArgs); i++ {
			if cfg.RcloneCommonArgs[i] == "--exclude" && i+1 < len(cfg.RcloneCommonArgs) {
				rules = append(rules, cfg.RcloneCommonArgs[i+1])
				i++
			}
		}
		return rules
	}
	return nil
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, client.DirectoryListing{
			Error: "explorer service not configured",
		})
		return
	}
	var req models.BrowseRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, client.DirectoryListing{
			Error: "Invalid request payload: " + err.Error(),
		})
		return
	}
	if strings.Contains(req.Path, "..") {
		writeJSON(w, http.StatusOK, client.DirectoryListing{
			Remote: req.Remote,
			Path:   req.Path,
			Error:  "Path traversal forbidden",
		})
		return
	}
	remote := req.Remote
	if remote == "" {
		remote = "local"
	}
	localBase := s.resolveLocalPath(req.ProfileID)
	if err := s.checkExplorerLocalPathPolicy(remote, req.Path, localBase); err != nil {
		writeJSON(w, http.StatusOK, client.DirectoryListing{
			Remote: remote,
			Path:   req.Path,
			Error:  err.Error(),
		})
		return
	}
	opts := services.BrowseOptions{
		LocalBase: localBase,
	}
	if s.ProfileService != nil {
		pID := req.ProfileID
		var prof *profiles.Profile
		if pID != "" {
			prof, _ = s.ProfileService.Get(pID)
		} else {
			list := s.ProfileService.List(false)
			if len(list) > 0 {
				prof = list[0]
			}
		}
		if prof != nil {
			if prof.Flags.ProviderOptions != nil && prof.Flags.ProviderOptions["drive_skip_gdocs"] == "true" {
				opts.SkipGdocs = true
			}
			if strings.ToLower(remote) != "local" && (strings.TrimSuffix(remote, ":") == strings.TrimSuffix(prof.Remote, ":") || prof.Remote == "") {
				opts.RemoteRoot = prof.RemotePath
			}
		}
	}
	res := s.ExplorerService.BrowsePathWithOptions(r.Context(), remote, req.Path, opts)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProvisionCanary(w http.ResponseWriter, r *http.Request) {
	if s.CanaryService == nil {
		writeJSON(w, http.StatusInternalServerError, models.CanaryResponse{
			Status: "error",
			Error:  "canary service not configured",
		})
		return
	}
	var req models.BrowseRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.CanaryResponse{Status: "error", Error: "Invalid request payload: " + err.Error()})
		return
	}
	if hasPathTraversal(req.Path) {
		writeJSON(w, http.StatusOK, models.CanaryResponse{Status: "error", Error: "Path traversal forbidden"})
		return
	}
	remote := req.Remote
	if remote == "" {
		remote = "local"
	}
	localBase := s.resolveLocalPath(req.ProfileID)
	if err := s.checkExplorerLocalPathPolicy(remote, req.Path, localBase); err != nil {
		writeJSON(w, http.StatusOK, models.CanaryResponse{Status: "error", Error: err.Error()})
		return
	}
	res, err := s.CanaryService.CreateCanary(r.Context(), remote, req.Path, localBase)
	if err != nil {
		writeJSON(w, http.StatusOK, models.CanaryResponse{Status: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCopyItem(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, models.CopyResponse{Status: "error", Error: "explorer service not configured"})
		return
	}
	var req models.CopyRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.CopyResponse{Status: "error", Error: "Invalid request body: " + err.Error()})
		return
	}
	if hasPathTraversal(req.SrcPath) || hasPathTraversal(req.DstPath) {
		writeJSON(w, http.StatusOK, models.CopyResponse{Status: "error", Error: "Path traversal forbidden"})
		return
	}
	localBase := s.resolveLocalPath(req.ProfileID)
	cleanLocalBase := filepath.Clean(localBase)
	relSrc, errSrc := filepath.Rel(cleanLocalBase, filepath.Join(cleanLocalBase, req.SrcPath))
	relDst, errDst := filepath.Rel(cleanLocalBase, filepath.Join(cleanLocalBase, req.DstPath))
	if errSrc != nil || strings.HasPrefix(relSrc, "..") || errDst != nil || strings.HasPrefix(relDst, "..") {
		writeJSON(w, http.StatusOK, models.CopyResponse{Status: "error", Error: "Path traversal forbidden"})
		return
	}
	if req.SrcPath != "" {
		req.SrcPath = relSrc
	}
	if req.DstPath != "" {
		req.DstPath = relDst
	}
	if err := s.checkExplorerLocalPathPolicy(req.SrcRemote, req.SrcPath, localBase); err != nil {
		writeJSON(w, http.StatusOK, models.CopyResponse{Status: "error", Error: err.Error()})
		return
	}
	if err := s.checkExplorerLocalPathPolicy(req.DstRemote, req.DstPath, localBase); err != nil {
		writeJSON(w, http.StatusOK, models.CopyResponse{Status: "error", Error: err.Error()})
		return
	}
	excludes := s.resolveExcludePatterns(req.ProfileID)
	res, err := s.ExplorerService.CopyItemWithOptions(r.Context(), req.SrcRemote, req.SrcPath, req.DstRemote, req.DstPath, req.IsDir, localBase, excludes)
	if err != nil {
		writeJSON(w, http.StatusOK, models.CopyResponse{Status: "error", Error: err.Error()})
		return
	}
	if res.Status == "success" && s.AuditService != nil {
		_, _ = s.AuditService.RecordEvent(req.ProfileID, audit.ActionWorkspaceItemCopied, s.resolveActor(r), map[string]any{
			"src_remote": req.SrcRemote,
			"src_path":   req.SrcPath,
			"dst_remote": req.DstRemote,
			"dst_path":   req.DstPath,
			"is_dir":     req.IsDir,
			"source":     "WORKSPACE_STAGING",
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, models.DeleteResponse{Status: "error", Error: "explorer service not configured"})
		return
	}
	var req models.DeleteRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.DeleteResponse{Status: "error", Error: "Invalid request body: " + err.Error()})
		return
	}
	if hasPathTraversal(req.Path) {
		writeJSON(w, http.StatusOK, models.DeleteResponse{Status: "error", Error: "Path traversal forbidden"})
		return
	}

	cleanPath := filepath.Clean(strings.TrimSpace(req.Path))
	if filepath.Base(cleanPath) == "RCLONE_TEST" {
		writeJSON(w, http.StatusOK, models.DeleteResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be deleted"})
		return
	}

	cleanRemote := strings.TrimSpace(req.Remote)
	if cleanRemote == "" {
		cleanRemote = "local"
	}
	canonicalTarget := cleanRemote + ":" + cleanPath
	expectedParams := map[string]string{
		"is_dir": strconv.FormatBool(req.IsDir),
	}

	if req.ConfirmationToken == "" {
		itemType := "file"
		if req.IsDir {
			itemType = "directory"
		}
		ticket := s.getTicketManager().CreateTicket("browse:delete", canonicalTarget, expectedParams)
		writeJSON(w, http.StatusOK, models.DeleteResponse{
			Status:     "confirmation_required",
			Msg:        fmt.Sprintf("Deleting %s %q on %s requires confirmation.", itemType, req.Path, cleanRemote),
			Remote:     cleanRemote,
			Path:       req.Path,
			TicketID:   ticket.ID,
			Token:      ticket.ID,
			ExpiresAt:  ticket.ExpiresAt.Format(time.RFC3339),
			TTLSeconds: int(time.Until(ticket.ExpiresAt).Seconds()),
		})
		return
	}

	if _, err := s.getTicketManager().ConsumeTicket(req.ConfirmationToken, "browse:delete", canonicalTarget, expectedParams); err != nil {
		writeJSON(w, http.StatusOK, models.DeleteResponse{
			Status: "error",
			Error:  "invalid or expired confirmation token: " + err.Error(),
		})
		return
	}

	localBase := s.resolveLocalPath(req.ProfileID)
	if err := s.checkExplorerLocalPathPolicy(cleanRemote, req.Path, localBase); err != nil {
		writeJSON(w, http.StatusOK, models.DeleteResponse{Status: "error", Error: err.Error()})
		return
	}
	res, err := s.ExplorerService.DeleteItem(r.Context(), req.Remote, req.Path, req.IsDir, localBase)
	if err != nil {
		writeJSON(w, http.StatusOK, models.DeleteResponse{Status: "error", Error: err.Error()})
		return
	}
	if res.Status == "success" && s.AuditService != nil {
		_, _ = s.AuditService.RecordEvent(req.ProfileID, audit.ActionWorkspaceItemDeleted, s.resolveActor(r), map[string]any{
			"remote": req.Remote,
			"path":   req.Path,
			"is_dir": req.IsDir,
			"source": "WORKSPACE_STAGING",
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExplorerUpload(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusOK, models.UploadResponse{Status: "error", Error: "Explorer service not initialized"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	// #nosec G120 - request body is bounded to 64MB via http.MaxBytesReader
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, models.UploadResponse{Status: "error", Error: "Failed to parse multipart form: " + err.Error()})
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, models.UploadResponse{Status: "error", Error: "File is required"})
		return
	}
	defer file.Close()

	remote := strings.TrimSpace(r.FormValue("remote"))
	if remote == "" {
		remote = "local"
	}
	targetPath := strings.TrimSpace(r.FormValue("path"))
	profileID := strings.TrimSpace(r.FormValue("profile_id"))

	if hasPathTraversal(targetPath) || hasPathTraversal(header.Filename) || strings.ContainsAny(header.Filename, "/\\") {
		writeJSON(w, http.StatusOK, models.UploadResponse{Status: "error", Error: "Path traversal forbidden"})
		return
	}

	if header.Filename == "RCLONE_TEST" {
		writeJSON(w, http.StatusOK, models.UploadResponse{Status: "error", Error: "Canary test file (RCLONE_TEST) cannot be uploaded or overwritten"})
		return
	}

	localBase := s.resolveLocalPath(profileID)
	if err := s.checkExplorerLocalPathPolicy(remote, targetPath, localBase); err != nil {
		writeJSON(w, http.StatusOK, models.UploadResponse{Status: "error", Error: err.Error()})
		return
	}
	res, err := s.ExplorerService.UploadFile(r.Context(), remote, targetPath, header.Filename, file, header.Size, localBase)
	if err != nil {
		writeJSON(w, http.StatusOK, models.UploadResponse{Status: "error", Error: err.Error()})
		return
	}
	if res.Status == "success" && s.AuditService != nil {
		itemPath := header.Filename
		if targetPath != "" {
			itemPath = path.Join(targetPath, header.Filename)
		}
		_, _ = s.AuditService.RecordEvent(profileID, audit.ActionWorkspaceFileUploaded, s.resolveActor(r), map[string]any{
			"remote":    remote,
			"path":      targetPath,
			"filename":  header.Filename,
			"item_path": itemPath,
			"size":      header.Size,
			"source":    "WORKSPACE_STAGING",
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBrowseCompare(w http.ResponseWriter, r *http.Request) {
	if s.ExplorerService == nil {
		writeJSON(w, http.StatusInternalServerError, models.FileCompareResponse{
			Status: "error",
			Error:  "explorer service not configured",
		})
		return
	}
	var req struct {
		Items     []models.CompareItemRequest `json:"items"`
		ProfileID string                      `json:"profile_id,omitempty"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, models.FileCompareResponse{
			Status: "error",
			Error:  "Invalid request body: " + err.Error(),
		})
		return
	}
	if len(req.Items) < 2 {
		writeJSON(w, http.StatusOK, models.FileCompareResponse{
			Status: "error",
			Error:  "At least two items are required for comparison",
		})
		return
	}
	const maxCompareItems = 50
	if len(req.Items) > maxCompareItems {
		writeJSON(w, http.StatusBadRequest, models.FileCompareResponse{
			Status: "error",
			Error:  "Too many items for comparison (maximum is 50)",
		})
		return
	}
	localBase := s.resolveLocalPath(resolveCompareProfileID(req.ProfileID, req.Items))
	for _, item := range req.Items {
		if err := s.checkExplorerLocalPathPolicy(item.Remote, item.Path, localBase); err != nil {
			writeJSON(w, http.StatusOK, models.FileCompareResponse{
				Status: "error",
				Error:  err.Error(),
			})
			return
		}
	}
	res, err := s.ExplorerService.CompareItems(r.Context(), req.Items, localBase)
	if err != nil {
		writeJSON(w, http.StatusOK, models.FileCompareResponse{
			Status: "error",
			Error:  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, res)
}
