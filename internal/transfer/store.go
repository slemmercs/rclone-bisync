// Package transfer implements the unified asynchronous transfer engine,
// dry-run confirmation barrier, SQLite job store (transfers.db), and RC
// lifecycle orchestration for copy, copyfile, and dry-run-gated sync/move jobs.
package transfer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
	_ "modernc.org/sqlite"
)

const DefaultJobRetention = 30 * 24 * time.Hour

var (
	ErrJobNotFound           = errors.New("transfer job not found")
	ErrTokenInvalidOrExpired = errors.New("dry-run confirmation token is invalid, expired, or already used")
)

type DryRunTokenRecord struct {
	TokenHash    string
	Fingerprint  string
	Operation    models.TransferOperation
	SrcFs        string
	DstFs        string
	ExcludeRules []string
	Counts       models.TransferPreviewCounts
	ExpiresAt    time.Time
	UsedAt       *time.Time
	CreatedAt    time.Time
}

type Store struct {
	db *sql.DB
}

func OpenStore(dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, fmt.Errorf("transfer db path must not be empty")
	}
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create transfer db dir %s: %w", dir, err)
	}
	if _, err := os.Stat(dbPath); err == nil {
		_ = os.Chmod(dbPath, 0o600)
	} else if os.IsNotExist(err) {
		if f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			_ = f.Close()
		}
	}
	dsn, err := buildSQLiteDSN(dbPath)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open transfers db: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping transfers db: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate transfers db: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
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

func (s *Store) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS transfer_jobs (
	id TEXT PRIMARY KEY,
	operation TEXT NOT NULL,
	status TEXT NOT NULL,
	src_fs TEXT NOT NULL,
	dst_fs TEXT NOT NULL,
	src_remote TEXT NOT NULL DEFAULT '',
	dst_remote TEXT NOT NULL DEFAULT '',
	exclude_rules_json TEXT NOT NULL DEFAULT '[]',
	rc_job_id INTEGER NOT NULL DEFAULT 0,
	rc_execute_id TEXT NOT NULL DEFAULT '',
	rc_group TEXT NOT NULL,
	blocking_profile_id TEXT NOT NULL DEFAULT '',
	preview_json TEXT NOT NULL DEFAULT '',
	stats_json TEXT NOT NULL DEFAULT '{}',
	error_code TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	started_at TEXT,
	completed_at TEXT,
	deferral_deadline TEXT
);
CREATE INDEX IF NOT EXISTS idx_transfer_jobs_status ON transfer_jobs(status);
CREATE INDEX IF NOT EXISTS idx_transfer_jobs_created_at ON transfer_jobs(created_at DESC);
CREATE TABLE IF NOT EXISTS transfer_dry_run_tokens (
	token_hash TEXT PRIMARY KEY,
	fingerprint TEXT NOT NULL,
	operation TEXT NOT NULL,
	src_fs TEXT NOT NULL,
	dst_fs TEXT NOT NULL,
	exclude_rules_json TEXT NOT NULL DEFAULT '[]',
	counts_json TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	used_at TEXT,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_transfer_tokens_expires ON transfer_dry_run_tokens(expires_at);
`
	_, err := s.db.ExecContext(ctx, ddl)
	return err
}

func (s *Store) CreateJob(ctx context.Context, job *models.TransferJob) error {
	excludesJSON, _ := json.Marshal(job.ExcludeRules)
	if job.ExcludeRules == nil {
		excludesJSON = []byte("[]")
	}
	previewJSON := ""
	if job.Preview != nil {
		b, _ := json.Marshal(job.Preview)
		previewJSON = string(b)
	}
	statsJSON, _ := json.Marshal(job.Stats)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO transfer_jobs (
			id, operation, status, src_fs, dst_fs, src_remote, dst_remote,
			exclude_rules_json, rc_job_id, rc_execute_id, rc_group,
			blocking_profile_id, preview_json, stats_json,
			error_code, error_message, actor,
			created_at, updated_at, started_at, completed_at, deferral_deadline
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		job.ID, string(job.Operation), string(job.Status), job.SrcFs, job.DstFs, job.SrcRemote, job.DstRemote,
		string(excludesJSON), job.RCJobID, job.RCExecuteID, job.RCGroup,
		job.BlockingProfileID, previewJSON, string(statsJSON),
		job.ErrorCode, job.ErrorMessage, job.Actor,
		job.CreatedAt.UTC().Format(time.RFC3339Nano),
		job.UpdatedAt.UTC().Format(time.RFC3339Nano),
		formatNullableTime(job.StartedAt),
		formatNullableTime(job.CompletedAt),
		formatNullableTime(job.DeferralDeadline),
	)
	return err
}

func (s *Store) UpdateJob(ctx context.Context, job *models.TransferJob) error {
	statsJSON, _ := json.Marshal(job.Stats)
	res, err := s.db.ExecContext(ctx, `
		UPDATE transfer_jobs SET
			status = ?, rc_job_id = ?, rc_execute_id = ?, blocking_profile_id = ?,
			stats_json = ?, error_code = ?, error_message = ?,
			updated_at = ?, started_at = ?, completed_at = ?, deferral_deadline = ?
		WHERE id = ?`,
		string(job.Status), job.RCJobID, job.RCExecuteID, job.BlockingProfileID,
		string(statsJSON), job.ErrorCode, job.ErrorMessage,
		job.UpdatedAt.UTC().Format(time.RFC3339Nano),
		formatNullableTime(job.StartedAt),
		formatNullableTime(job.CompletedAt),
		formatNullableTime(job.DeferralDeadline),
		job.ID,
	)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return ErrJobNotFound
	}
	return nil
}

func (s *Store) GetJob(ctx context.Context, id string) (*models.TransferJob, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, operation, status, src_fs, dst_fs, src_remote, dst_remote,
		       exclude_rules_json, rc_job_id, rc_execute_id, rc_group,
		       blocking_profile_id, preview_json, stats_json,
		       error_code, error_message, actor,
		       created_at, updated_at, started_at, completed_at, deferral_deadline
		FROM transfer_jobs WHERE id = ?`, id)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrJobNotFound
	}
	return job, err
}

func (s *Store) ListJobs(ctx context.Context, statuses []models.TransferStatus, limit int) ([]models.TransferJob, error) {
	if limit <= 0 {
		limit = 100
	}
	var (
		args  []any
		query strings.Builder
	)
	query.WriteString(`
		SELECT id, operation, status, src_fs, dst_fs, src_remote, dst_remote,
		       exclude_rules_json, rc_job_id, rc_execute_id, rc_group,
		       blocking_profile_id, preview_json, stats_json,
		       error_code, error_message, actor,
		       created_at, updated_at, started_at, completed_at, deferral_deadline
		FROM transfer_jobs`)
	if len(statuses) > 0 {
		placeholders := make([]string, len(statuses))
		for i, st := range statuses {
			placeholders[i] = "?"
			args = append(args, string(st))
		}
		query.WriteString(" WHERE status IN (" + strings.Join(placeholders, ",") + ")")
	}
	query.WriteString(" ORDER BY created_at DESC LIMIT ?")
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]models.TransferJob, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, *job)
	}
	return jobs, rows.Err()
}

func (s *Store) SaveDryRunToken(ctx context.Context, rec DryRunTokenRecord) error {
	excludesJSON, _ := json.Marshal(rec.ExcludeRules)
	if rec.ExcludeRules == nil {
		excludesJSON = []byte("[]")
	}
	countsJSON, _ := json.Marshal(rec.Counts)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO transfer_dry_run_tokens (
			token_hash, fingerprint, operation, src_fs, dst_fs,
			exclude_rules_json, counts_json, expires_at, used_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.TokenHash, rec.Fingerprint, string(rec.Operation), rec.SrcFs, rec.DstFs,
		string(excludesJSON), string(countsJSON),
		rec.ExpiresAt.UTC().Format(time.RFC3339Nano),
		formatNullableTime(rec.UsedAt),
		rec.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) ConsumeDryRunToken(ctx context.Context, tokenHash, fingerprint string, now time.Time) (*models.TransferPreviewCounts, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var (
		storedFP, countsJSON, expiresStr string
		usedAt                           sql.NullString
	)
	err = tx.QueryRowContext(ctx, `
		SELECT fingerprint, counts_json, expires_at, used_at
		FROM transfer_dry_run_tokens WHERE token_hash = ?`, tokenHash).
		Scan(&storedFP, &countsJSON, &expiresStr, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenInvalidOrExpired
	}
	if err != nil {
		return nil, err
	}
	if usedAt.Valid && usedAt.String != "" {
		return nil, ErrTokenInvalidOrExpired
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, expiresStr)
	if err != nil || now.UTC().After(expiresAt) || storedFP != fingerprint {
		return nil, ErrTokenInvalidOrExpired
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE transfer_dry_run_tokens SET used_at = ?
		WHERE token_hash = ? AND (used_at IS NULL OR used_at = '')`,
		now.UTC().Format(time.RFC3339Nano), tokenHash)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrTokenInvalidOrExpired
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	var counts models.TransferPreviewCounts
	if err := json.Unmarshal([]byte(countsJSON), &counts); err != nil {
		return nil, err
	}
	return &counts, nil
}

func (s *Store) PruneTerminal(ctx context.Context, olderThan time.Duration, now time.Time) (int64, error) {
	if olderThan <= 0 {
		olderThan = DefaultJobRetention
	}
	cutoff := now.UTC().Add(-olderThan).Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM transfer_jobs
		WHERE status IN (?, ?, ?) AND updated_at < ?`,
		string(models.TransferStatusSucceeded),
		string(models.TransferStatusFailed),
		string(models.TransferStatusCancelled),
		cutoff,
	)
	if err != nil {
		return 0, err
	}
	deleted, _ := res.RowsAffected()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM transfer_dry_run_tokens WHERE expires_at < ?`, now.UTC().Format(time.RFC3339Nano))
	return deleted, nil
}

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
