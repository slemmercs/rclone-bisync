package server

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/portability"
)

type backupExportRequest struct {
	Passphrase string `json:"passphrase"`
}

type backupRestoreRequest struct {
	Passphrase string `json:"passphrase"`
	ArchiveB64 string `json:"archive_b64"`
}

func (s *Server) backupOptions(cfg *config.Config) portability.BackupOptions {
	files := map[string]string{}
	if cfg != nil {
		if cfg.ProfilesFile != "" {
			files["profiles.json"] = cfg.ProfilesFile
		}
		if cfg.EnvFilePath != "" {
			files["bisync.env"] = cfg.EnvFilePath
		}
		if cfg.SecretsFile != "" {
			files["rc-secrets.env"] = cfg.SecretsFile
		}
		if cfg.AuditDBPath != "" {
			files["audit.db"] = cfg.AuditDBPath
		}
		return portability.BackupOptions{
			BaseDir: cfg.BaseDir,
			Files:   files,
		}
	}
	return portability.BackupOptions{}
}

// handleBackupExport streams a single encrypted .bhub backup archive containing config, secrets, and audit ledger.
func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	if cfg == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "server configuration unavailable")
		return
	}
	if !s.backupBusy.CompareAndSwap(false, true) {
		writeJSONError(w, http.StatusTooManyRequests, "another backup operation is already in progress")
		return
	}
	defer s.backupBusy.Store(false)

	var req backupExportRequest
	if err := decodeJSONBodyWithLimit(w, r, 4096, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	archive, manifest, err := portability.Export(s.backupOptions(cfg), req.Passphrase)
	if err != nil {
		safeErr := logger.RedactString(err.Error())
		s.recordBackupAudit(r.Context(), audit.ActionBackupExported, map[string]any{"result": "error", "error": safeErr})
		writeJSONError(w, http.StatusBadRequest, safeErr)
		return
	}

	fileNames := make([]string, 0, len(manifest.Files))
	for _, f := range manifest.Files {
		fileNames = append(fileNames, f.Name)
	}
	s.recordBackupAudit(r.Context(), audit.ActionBackupExported, map[string]any{
		"result":     "success",
		"file_count": len(fileNames),
		"files":      fileNames,
		"bytes":      len(archive),
	})

	filename := fmt.Sprintf("bisync-backup-%s.bhub", time.Now().UTC().Format("20060102T150405Z"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(archive)
}

// handleBackupRestore decrypts, verifies, snapshots existing files (0600), and atomically restores an archive.
func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	if cfg == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "server configuration unavailable")
		return
	}
	if !s.backupBusy.CompareAndSwap(false, true) {
		writeJSONError(w, http.StatusTooManyRequests, "another backup operation is already in progress")
		return
	}
	defer s.backupBusy.Store(false)

	var req backupRestoreRequest
	// Cap JSON body slightly above MaxArchiveBytes base64 overhead.
	if err := decodeJSONBodyWithLimit(w, r, int64(portability.MaxArchiveBytes)*4/3+4096, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid or oversized restore payload")
		return
	}
	if req.ArchiveB64 == "" {
		writeJSONError(w, http.StatusBadRequest, "archive_b64 is required")
		return
	}
	archiveBytes, err := base64.StdEncoding.DecodeString(req.ArchiveB64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid base64 archive payload")
		return
	}

	res, err := portability.Restore(archiveBytes, req.Passphrase, s.backupOptions(cfg))
	if err != nil {
		safeErr := logger.RedactString(err.Error())
		s.recordBackupAudit(r.Context(), audit.ActionBackupRestored, map[string]any{"result": "error", "error": safeErr})
		writeJSONError(w, http.StatusBadRequest, safeErr)
		return
	}

	s.recordBackupAudit(r.Context(), audit.ActionBackupRestored, map[string]any{
		"result":         "success",
		"restored_files": res.RestoredFiles,
		"snapshot_dir":   res.SnapshotDir,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) recordBackupAudit(ctx context.Context, action audit.Action, details map[string]any) {
	if s.AuditService == nil {
		return
	}
	actor := security.ActorFromContext(ctx, "dashboard")
	_, _ = s.AuditService.RecordEvent("system:backup", action, actor, details)
}
