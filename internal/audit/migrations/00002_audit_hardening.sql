-- +goose NO TRANSACTION
-- +goose Up
ALTER TABLE audit_logs ADD COLUMN hash_version INTEGER NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_prev_hash ON audit_logs(prev_hash);

-- +goose Down
DROP INDEX IF EXISTS idx_audit_prev_hash;
