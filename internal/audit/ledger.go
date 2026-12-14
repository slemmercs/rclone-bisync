package audit

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

// ErrLedgerTampered is returned when an audit record's hash chain or cryptographic digest is invalidated.
var ErrLedgerTampered = errors.New("audit ledger integrity compromised: tampering detected")

// GenesisHash is the 64-character hex zero-string used as the prev_hash for the first record.
var GenesisHash = strings.Repeat("0", 64)

// CurrentHashVersion specifies the default cryptographic hash version for new records.
const CurrentHashVersion = 1

// AuditRecord represents a single immutable, cryptographically chained audit log entry.
type AuditRecord struct {
	SeqID       int64           `json:"seq_id"`
	Timestamp   string          `json:"timestamp"`
	ProfileID   string          `json:"profile_id"`
	ProfileName string          `json:"profile_name,omitempty"`
	Action      Action          `json:"action"`
	Actor       string          `json:"actor"`
	Details     json.RawMessage `json:"details"`
	PrevHash    string          `json:"prev_hash"`
	Hash        string          `json:"hash"`
	HashVersion int             `json:"hash_version"`
}

// Filter specifies query criteria for fetching audit records.
type Filter struct {
	ProfileID string
	Action    Action
	Actor     string
	Limit     int
	Offset    int
}

// ComputeHash computes a deterministic digest for legacy v0 records (pipe-separated string).
func ComputeHash(seqID int64, ts, profileID string, action Action, actor string, details []byte, prevHash string) string {
	h := sha256.New()
	payload := fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s", seqID, ts, profileID, action, actor, string(details), prevHash)
	h.Write([]byte(payload))
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeHashV1 computes a collision-free deterministic SHA-256 digest using versioned canonical JSON serialization.
func ComputeHashV1(seqID int64, ts, profileID string, action Action, actor string, details []byte, prevHash string) string {
	payload, _ := json.Marshal([]any{
		1, // version
		seqID,
		ts,
		profileID,
		string(action),
		actor,
		json.RawMessage(details),
		prevHash,
	})
	h := sha256.Sum256(payload)
	return hex.EncodeToString(h[:])
}

// Append logs a new audit event within a safe immediate database transaction.
// All keys within rawDetails undergo recursive secret sanitization prior to hashing and persistence.
func Append(db *sql.DB, profileID string, action Action, actor string, rawDetails map[string]any) (*AuditRecord, error) {
	if db == nil {
		return nil, fmt.Errorf("audit database is not initialized")
	}

	if rawDetails == nil {
		rawDetails = make(map[string]any)
	}

	// 1. Redact sensitive credentials prior to hashing or disk persistence
	sanitizedDetails := security.RedactSecrets(rawDetails)
	detailsBytes, err := json.Marshal(sanitizedDetails)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal sanitized audit details: %w", err)
	}

	// Retry loop for SQLite busy / concurrent append contention
	var record *AuditRecord
	var lastErr error

	for attempt := 0; attempt < 5; attempt++ {
		tx, err := db.Begin()
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(10*(1<<attempt)) * time.Millisecond)
			continue
		}

		// 2. Fetch latest sequence and hash
		var lastSeq int64
		var prevHash string
		err = tx.QueryRow("SELECT seq_id, hash FROM audit_logs ORDER BY seq_id DESC LIMIT 1").Scan(&lastSeq, &prevHash)
		if errors.Is(err, sql.ErrNoRows) {
			lastSeq = 0
			prevHash = GenesisHash
		} else if err != nil {
			_ = tx.Rollback()
			lastErr = err
			time.Sleep(time.Duration(10*(1<<attempt)) * time.Millisecond)
			continue
		}

		nextSeq := lastSeq + 1
		now := time.Now().UTC().Format(time.RFC3339Nano)
		currHash := ComputeHashV1(nextSeq, now, profileID, action, actor, detailsBytes, prevHash)

		_, err = tx.Exec(
			`INSERT INTO audit_logs (seq_id, timestamp, profile_id, action, actor, details, prev_hash, hash, hash_version) 
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nextSeq, now, profileID, string(action), actor, string(detailsBytes), prevHash, currHash, CurrentHashVersion,
		)
		if err != nil {
			_ = tx.Rollback()
			lastErr = err
			time.Sleep(time.Duration(10*(1<<attempt)) * time.Millisecond)
			continue
		}

		if err := tx.Commit(); err != nil {
			_ = tx.Rollback()
			lastErr = err
			time.Sleep(time.Duration(10*(1<<attempt)) * time.Millisecond)
			continue
		}

		record = &AuditRecord{
			SeqID:       nextSeq,
			Timestamp:   now,
			ProfileID:   profileID,
			Action:      action,
			Actor:       actor,
			Details:     detailsBytes,
			PrevHash:    prevHash,
			Hash:        currHash,
			HashVersion: CurrentHashVersion,
		}
		break
	}

	if record == nil {
		return nil, fmt.Errorf("failed to append audit record after retries: %w", lastErr)
	}

	return record, nil
}

// QueryRecords retrieves paginated audit records matching the specified filter,
// along with the total count of matching records.
func QueryRecords(db *sql.DB, filter Filter) ([]AuditRecord, int64, error) {
	if db == nil {
		return nil, 0, fmt.Errorf("audit database is not initialized")
	}

	var whereClauses []string
	var args []any

	if filter.ProfileID != "" {
		whereClauses = append(whereClauses, "profile_id = ?")
		args = append(args, filter.ProfileID)
	}
	if filter.Action != "" {
		whereClauses = append(whereClauses, "action = ?")
		args = append(args, string(filter.Action))
	}
	if filter.Actor != "" {
		whereClauses = append(whereClauses, "actor = ?")
		args = append(args, filter.Actor)
	}

	whereSQL := ""
	if len(whereClauses) > 0 {
		whereSQL = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	// 1. Get total count
	var total int64
	countQuery := "SELECT COUNT(*) FROM audit_logs" + whereSQL
	if err := db.QueryRow(countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count audit records: %w", err)
	}

	// 2. Query paginated records
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	selectSQL := fmt.Sprintf(
		"SELECT seq_id, timestamp, profile_id, action, actor, details, prev_hash, hash, COALESCE(hash_version, 0) FROM audit_logs%s ORDER BY seq_id DESC LIMIT ? OFFSET ?",
		whereSQL,
	)
	queryArgs := make([]any, len(args), len(args)+2)
	copy(queryArgs, args)
	queryArgs = append(queryArgs, limit, offset)

	rows, err := db.Query(selectSQL, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query audit records: %w", err)
	}
	defer rows.Close()

	var records []AuditRecord
	for rows.Next() {
		var r AuditRecord
		var detailsStr string
		var actionStr string
		if err := rows.Scan(&r.SeqID, &r.Timestamp, &r.ProfileID, &actionStr, &r.Actor, &detailsStr, &r.PrevHash, &r.Hash, &r.HashVersion); err != nil {
			return nil, 0, fmt.Errorf("failed to scan audit record: %w", err)
		}
		r.Action = Action(actionStr)
		r.Details = json.RawMessage(detailsStr)
		records = append(records, r)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading audit rows: %w", err)
	}

	return records, total, nil
}

// VerifyLedger verifies mathematical continuity and cryptographic digest integrity across all recorded rows.
// On tampering, it returns (false, failedSeqID, ErrLedgerTampered).
func VerifyLedger(db *sql.DB) (bool, int64, error) {
	if db == nil {
		return false, 0, fmt.Errorf("audit database is not initialized")
	}

	rows, err := db.Query("SELECT seq_id, timestamp, profile_id, action, actor, details, prev_hash, hash, COALESCE(hash_version, 0) FROM audit_logs ORDER BY seq_id ASC")
	if err != nil {
		return false, 0, fmt.Errorf("failed to query audit logs for verification: %w", err)
	}
	defer rows.Close()

	expectedPrevHash := GenesisHash
	var expectedSeq int64 = 1

	for rows.Next() {
		var r AuditRecord
		var detailsStr string
		var actionStr string
		if err := rows.Scan(&r.SeqID, &r.Timestamp, &r.ProfileID, &actionStr, &r.Actor, &detailsStr, &r.PrevHash, &r.Hash, &r.HashVersion); err != nil {
			return false, expectedSeq, fmt.Errorf("failed to scan row %d: %w", expectedSeq, err)
		}
		r.Action = Action(actionStr)

		if r.SeqID != expectedSeq {
			return false, r.SeqID, fmt.Errorf("%w: sequence gap at row %d (expected %d)", ErrLedgerTampered, r.SeqID, expectedSeq)
		}

		if r.PrevHash != expectedPrevHash {
			return false, r.SeqID, fmt.Errorf("%w: prev_hash mismatch at row %d (expected %s, got %s)", ErrLedgerTampered, r.SeqID, expectedPrevHash, r.PrevHash)
		}

		var computed string
		if r.HashVersion == 1 {
			computed = ComputeHashV1(r.SeqID, r.Timestamp, r.ProfileID, r.Action, r.Actor, []byte(detailsStr), r.PrevHash)
		} else {
			computed = ComputeHash(r.SeqID, r.Timestamp, r.ProfileID, r.Action, r.Actor, []byte(detailsStr), r.PrevHash)
		}

		if computed != r.Hash {
			return false, r.SeqID, fmt.Errorf("%w: tampered payload at row %d: stored=%s, recomputed=%s", ErrLedgerTampered, r.SeqID, r.Hash, computed)
		}

		expectedPrevHash = r.Hash
		expectedSeq++
	}

	if err := rows.Err(); err != nil {
		return false, expectedSeq - 1, fmt.Errorf("error iterating audit rows: %w", err)
	}

	return true, expectedSeq - 1, nil
}
