package audit

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// buildDSN constructs an RFC 3986 compliant SQLite DSN supporting WAL, busy timeouts, and synchronous modes.
func buildDSN(dbPath string, readOnly bool) (string, error) {
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path for %q: %w", dbPath, err)
	}

	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}

	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	if readOnly {
		q.Add("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "synchronous(FULL)")
		q.Add("_txlock", "immediate")
	}

	u := &url.URL{
		Scheme:   "file",
		Path:     slashPath,
		RawQuery: q.Encode(),
	}
	return u.String(), nil
}

// OpenDB opens a connection to the SQLite audit database at dbPath,
// configures WAL mode, ensures 0600 file / 0700 dir permissions, and runs schema migrations.
func OpenDB(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		resolved, err := ResolveDBPath("")
		if err != nil {
			return nil, fmt.Errorf("failed to resolve default audit DB path: %w", err)
		}
		dbPath = resolved
	}

	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create audit directory %s: %w", dir, err)
	}

	// Ensure database file permissions are 0600 if it exists, or pre-create with 0600
	if _, err := os.Stat(dbPath); err == nil {
		_ = os.Chmod(dbPath, 0600)
	} else if os.IsNotExist(err) {
		// #nosec G304 - pre-creating database file with secure permissions
		f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0600)
		if err == nil {
			_ = f.Close()
		}
	}

	dsn, err := buildDSN(dbPath, false)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database at %s: %w", dbPath, err)
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to ping sqlite database: %w", err)
	}

	if err := RunMigrations(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to apply migrations: %w", err)
	}

	return db, nil
}

// OpenReadOnly opens a read-only handle to the SQLite audit database without running migrations.
func OpenReadOnly(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		resolved, err := ResolveDBPath("")
		if err != nil {
			return nil, fmt.Errorf("failed to resolve default audit DB path: %w", err)
		}
		dbPath = resolved
	}

	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("audit database does not exist at %s: %w", dbPath, err)
	}

	dsn, err := buildDSN(dbPath, true)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open read-only sqlite database at %s: %w", dbPath, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to ping read-only sqlite database: %w", err)
	}

	return db, nil
}
