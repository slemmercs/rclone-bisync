package transfer

import (
	"database/sql"
	"encoding/json"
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
	_ = json.Unmarshal([]byte(excludesRaw), &job.ExcludeRules)
	if previewRaw != "" {
		var p models.TransferPreviewCounts
		if json.Unmarshal([]byte(previewRaw), &p) == nil {
			job.Preview = &p
		}
	}
	if statsRaw != "" {
		_ = json.Unmarshal([]byte(statsRaw), &job.Stats)
	}
	job.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	job.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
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
