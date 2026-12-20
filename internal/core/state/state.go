package state

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// maxStateFileBytes limits JSON state file reads to 16 MiB to prevent memory exhaustion.
const maxStateFileBytes = 16 * 1024 * 1024

// WriteJSONAtomic writes data serialized as JSON atomically using a unique temp file and rename.
func WriteJSONAtomic(filename string, data interface{}) error {
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	bytes, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	// Create unique temporary file in the same directory to avoid PID-collision races
	tmpFile, err := os.CreateTemp(dir, filepath.Base(filename)+".tmp.*")
	if err != nil {
		return fmt.Errorf("failed to create tmp file: %w", err)
	}
	tmpName := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to chmod tmp file: %w", err)
	}

	if _, err := tmpFile.Write(bytes); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to write tmp file: %w", err)
	}

	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to sync tmp file: %w", err)
	}

	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close tmp file: %w", err)
	}

	if err := os.Rename(tmpName, filename); err != nil {
		return fmt.Errorf("failed to atomic rename state file: %w", err)
	}

	cleanup = false
	return nil
}

// ReadJSONFile reads and parses a JSON file into target interface, capped at maxStateFileBytes.
func ReadJSONFile(filename string, target interface{}) error {
	// #nosec G304 - reading configured state json file
	f, err := os.Open(filepath.Clean(filename))
	if err != nil {
		return err
	}
	defer f.Close()

	limited := io.LimitReader(f, maxStateFileBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return err
	}
	if len(data) > maxStateFileBytes {
		return fmt.Errorf("state file %s exceeds maximum size of %d bytes", filename, maxStateFileBytes)
	}
	return json.Unmarshal(data, target)
}

// PendingDeletionsData represents structured pending deletion events.
type PendingDeletionsData struct {
	Condition         string   `json:"condition,omitempty"` // "TOO_MANY_DELETES" | "CONFLICT" | "RESYNC_BASELINE"
	ErrorType         string   `json:"error_type,omitempty"`
	AbortedAt         float64  `json:"aborted_at,omitempty"`
	Timestamp         float64  `json:"timestamp,omitempty"`
	HasDeletions      bool     `json:"has_deletions"`
	TotalCount        int      `json:"total_count"`
	Source            string   `json:"source,omitempty"`
	TargetAction      string   `json:"target_action,omitempty"`
	Error             string   `json:"error,omitempty"`
	Message           string   `json:"message"`
	Files             []string `json:"files"`
	ProfileID         string   `json:"profile_id,omitempty"`
	ZeroDelta         *bool    `json:"zero_delta,omitempty"`
	TicketID          string   `json:"ticket_id,omitempty"`
	ConfirmationToken string   `json:"confirmation_token,omitempty"`
	ExpiresAt         string   `json:"expires_at,omitempty"`
}

// ReadPendingDeletions reads pending deletions state if file exists.
func ReadPendingDeletions(path string) (*PendingDeletionsData, error) {
	if path == "" {
		return nil, nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}

	var data PendingDeletionsData
	if err := ReadJSONFile(path, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// RecordPendingDeletions writes pending deletions state atomically.
func RecordPendingDeletions(path string, data PendingDeletionsData) error {
	return WriteJSONAtomic(path, data)
}

// WritePendingDeletions is an alias for RecordPendingDeletions.
func WritePendingDeletions(path string, data PendingDeletionsData) error {
	return RecordPendingDeletions(path, data)
}

// ClearPendingDeletions removes the pending deletions state file.
func ClearPendingDeletions(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return os.Remove(path) == nil
	}
	return false
}

// ClearRateLimitBackoff removes the rate limit backoff flag file.
func ClearRateLimitBackoff(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return os.Remove(path) == nil
	}
	return false
}

// NotificationState tracks recent notification history.
type NotificationState struct {
	LastSuccessTimestamp float64 `json:"last_success_timestamp"`
	LastErrorType        string  `json:"last_error_type"`
	LastErrorTimestamp   float64 `json:"last_error_timestamp"`
}

// LoadNotificationState loads notification state or returns default empty state.
func LoadNotificationState(path string) NotificationState {
	var s NotificationState
	if path == "" {
		return s
	}
	_ = ReadJSONFile(path, &s)
	return s
}

// WriteNotificationState atomically saves notification state.
func WriteNotificationState(path string, s NotificationState) error {
	if path == "" {
		return nil
	}
	return WriteJSONAtomic(path, s)
}

// RateLimitData represents the structured content of a rate limit backoff state file.
type RateLimitData struct {
	Active    bool   `json:"active"`
	Timestamp int64  `json:"timestamp"`
	PID       int    `json:"pid"`
	TTL       int    `json:"ttl"`
	ExpiresAt string `json:"expires_at"`
}

// IsRateLimitActive checks if rate limit backoff is currently active, unlinking stale flag files if expired.
func IsRateLimitActive(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); os.IsNotExist(err) || err != nil {
		return false
	}

	var data RateLimitData
	if err := ReadJSONFile(path, &data); err != nil {
		// If unreadable or corrupted, do not consider active
		_ = os.Remove(path)
		return false
	}

	now := time.Now()
	if data.ExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339Nano, data.ExpiresAt)
		if err != nil {
			exp, err = time.Parse(time.RFC3339, data.ExpiresAt)
		}
		if err == nil {
			if !now.Before(exp) {
				_ = os.Remove(path)
				return false
			}
			return true
		}
	}

	// Fallback to timestamp + ttl calculation if expires_at missing/unparseable
	if data.TTL > 0 && data.Timestamp > 0 {
		exp := time.Unix(data.Timestamp, 0).Add(time.Duration(data.TTL) * time.Second)
		if !now.Before(exp) {
			_ = os.Remove(path)
			return false
		}
		return true
	}

	// Legacy flag files with {"active": true} and no expiration
	if data.Active && data.ExpiresAt == "" && data.TTL == 0 {
		return true
	}

	// If no valid expiration info, consider expired and clean up
	_ = os.Remove(path)
	return false
}

// SetRateLimitBackoff creates the rate limit backoff flag file with real timestamp and expiration.
func SetRateLimitBackoff(path string, ttlSeconds int) error {
	if path == "" {
		return nil
	}
	now := time.Now()
	data := RateLimitData{
		Timestamp: now.Unix(),
		PID:       os.Getpid(),
		TTL:       ttlSeconds,
		ExpiresAt: now.Add(time.Duration(ttlSeconds) * time.Second).Format(time.RFC3339Nano),
	}
	return WriteJSONAtomic(path, data)
}

// MetricsEntry represents a logged sync operation metric.
type MetricsEntry struct {
	Timestamp       float64 `json:"timestamp"`
	Datetime        string  `json:"datetime"`
	RunID           string  `json:"run_id"`
	JobID           int     `json:"job_id"`
	Origin          string  `json:"origin"`
	Success         bool    `json:"success"`
	DurationSeconds float64 `json:"duration_seconds"`
	ErrorType       string  `json:"error_type,omitempty"`
	FilesSynced     int     `json:"files_synced"`
}

// AppendMetricsEntry appends a single metric line to the jsonl file.
func AppendMetricsEntry(path string, entry MetricsEntry) error {
	if path == "" {
		return nil
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	// #nosec G304 - appending to configured state log file
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}
