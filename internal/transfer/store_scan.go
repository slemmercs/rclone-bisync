package transfer

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

type rowScanner interface{ Scan(dest ...any) error }

func scanJob(row rowScanner) (*models.TransferJob, error) {
	var (
		job                                                 models.TransferJob
		opStr, statusStr, excludesRaw, previewRaw, statsRaw string
		createdStr, updatedStr                              string
		startedStr, doneStr, deferStr                       sql.NullString
	)
	err := row.Scan(
		&job.ID, &opStr, &statusStr, &job.SrcFs, &job.DstFs, &job.SrcRemote, &job.DstRemote,
		&excludesRaw, &job.RCJobID, &job.RCExecuteID, &job.RCGroup,
		&job.BlockingProfileID, &previewRaw, &statsRaw,
		&job.ErrorCode, &job.ErrorMessage, &job.Actor,
		&createdStr, &updatedStr, &startedStr, &doneStr, &deferStr,
	)
	if err != nil {
		return nil, err
	}
	job.Operation = models.TransferOperation(opStr)
	job.Status = models.TransferStatus(statusStr)
	if excludesRaw != "" {
		if err := json.Unmarshal([]byte(excludesRaw), &job.ExcludeRules); err != nil {
			return nil, fmt.Errorf("decode exclude_rules for job %s: %w", job.ID, err)
		}
	}
	if previewRaw != "" {
		var p models.TransferPreviewCounts
		if err := json.Unmarshal([]byte(previewRaw), &p); err != nil {
			return nil, fmt.Errorf("decode preview for job %s: %w", job.ID, err)
		}
		job.Preview = &p
	}
	if statsRaw != "" {
		if err := json.Unmarshal([]byte(statsRaw), &job.Stats); err != nil {
			return nil, fmt.Errorf("decode stats for job %s: %w", job.ID, err)
		}
	}
	createdAt, err := time.Parse(time.RFC3339Nano, createdStr)
	if err != nil {
		return nil, fmt.Errorf("parse created_at for job %s: %w", job.ID, err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, updatedStr)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at for job %s: %w", job.ID, err)
	}
	startedAt, err := parseNullableTime(startedStr)
	if err != nil {
		return nil, fmt.Errorf("parse started_at for job %s: %w", job.ID, err)
	}
	completedAt, err := parseNullableTime(doneStr)
	if err != nil {
		return nil, fmt.Errorf("parse completed_at for job %s: %w", job.ID, err)
	}
	deferralDeadline, err := parseNullableTime(deferStr)
	if err != nil {
		return nil, fmt.Errorf("parse deferral_deadline for job %s: %w", job.ID, err)
	}
	job.CreatedAt = createdAt
	job.UpdatedAt = updatedAt
	job.StartedAt = startedAt
	job.CompletedAt = completedAt
	job.DeferralDeadline = deferralDeadline
	return &job, nil
}

func prepareDBFile(cleanPath string) error {
	if _, err := os.Stat(cleanPath); err == nil {
		if err := os.Chmod(cleanPath, 0o600); err != nil {
			return fmt.Errorf("chmod transfer db %s: %w", cleanPath, err)
		}
		return nil
	} else if os.IsNotExist(err) {
		f, err := os.OpenFile(cleanPath, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- cleanPath is operator-configured transfer SQLite database path
		if err != nil {
			return fmt.Errorf("create transfer db %s: %w", cleanPath, err)
		}
		_ = f.Close()
	}
	return nil
}

func buildSQLiteDSN(dbPath string) (string, error) {
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return "", fmt.Errorf("abs path %q: %w", dbPath, err)
	}
	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_txlock", "immediate")
	return (&url.URL{Scheme: "file", Path: slashPath, RawQuery: q.Encode()}).String(), nil
}

func formatNullableTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339Nano), Valid: true}
}

func parseNullableTime(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
