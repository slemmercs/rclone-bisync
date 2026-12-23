package transfer

import (
	"database/sql"
	"encoding/json"
	"fmt"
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
	job.CreatedAt = createdAt
	job.UpdatedAt = updatedAt
	job.StartedAt = parseNullableTime(startedStr)
	job.CompletedAt = parseNullableTime(doneStr)
	job.DeferralDeadline = parseNullableTime(deferStr)
	return &job, nil
}

func formatNullableTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339Nano), Valid: true}
}

func parseNullableTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, ns.String)
	if err != nil {
		return nil
	}
	return &t
}
