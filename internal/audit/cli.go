package audit

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// RunCLI executes an audit CLI action ("seed" or "verify") against the specified database.
func RunCLI(action string, dbPath string, localPath string) error {
	return RunCLIWithOutput(os.Stdout, action, dbPath, localPath, false)
}

// RunCLIWithOutput executes an audit CLI action with custom output writer and force flag.
func RunCLIWithOutput(out io.Writer, action string, dbPath string, localPath string, force bool) error {
	cleanAction := strings.ToLower(strings.TrimSpace(action))
	if cleanAction != "seed" && cleanAction != "verify" {
		return fmt.Errorf("unknown audit action %q. Valid actions: 'verify', 'seed'", action)
	}

	if dbPath == "" {
		resolved, err := ResolveDBPath("")
		if err != nil {
			return fmt.Errorf("failed to resolve default audit DB path: %w", err)
		}
		dbPath = resolved
	}

	switch cleanAction {
	case "verify":
		// Must not create nonexistent database files on verify
		if _, err := os.Stat(dbPath); err != nil {
			return fmt.Errorf("audit database does not exist at %s: %w", dbPath, err)
		}

		db, err := OpenReadOnly(dbPath)
		if err != nil {
			return fmt.Errorf("failed to open audit ledger read-only (%s): %w", dbPath, err)
		}
		defer func() { _ = db.Close() }()

		valid, count, err := VerifyLedger(db)
		if err != nil {
			return fmt.Errorf("audit ledger verification error: %w", err)
		}
		if !valid {
			return fmt.Errorf("audit ledger verification FAILED! Integrity compromised at block %d", count)
		}
		if count == 0 {
			fmt.Fprintf(out, "⚠ Audit ledger at %s is empty (0 records).\n", dbPath)
			return nil
		}
		fmt.Fprintf(out, "✔ Audit ledger integrity verified: %d records intact.\n", count)
		return nil

	case "seed":
		// Require explicit --force or empty DB for seed
		if _, err := os.Stat(dbPath); err == nil && !force {
			// Check if already seeded / has records
			chkDB, chkErr := OpenReadOnly(dbPath)
			if chkErr == nil {
				var count int
				_ = chkDB.QueryRow("SELECT COUNT(*) FROM audit_logs").Scan(&count)
				_ = chkDB.Close()
				if count > 0 {
					return fmt.Errorf("audit database at %s already contains %d records. Use --force to seed additional records", dbPath, count)
				}
			}
		}

		db, err := OpenDB(dbPath)
		if err != nil {
			return fmt.Errorf("failed to open audit ledger (%s): %w", dbPath, err)
		}
		defer func() { _ = db.Close() }()

		seedEntries := []struct {
			profileID string
			action    Action
			actor     string
			details   map[string]any
		}{
			{
				profileID: "prof_sandbox",
				action:    ActionProfileCreated,
				actor:     "admin",
				details: map[string]any{
					"name":        "Sandbox Test Remote",
					"remote":      "testremote:",
					"local_path":  localPath,
					"compare":     "size,modtime",
					"review_mode": "all",
				},
			},
			{
				profileID: "prof_sandbox",
				action:    ActionSyncExecuted,
				actor:     "timer",
				details: map[string]any{
					"dry_run":           true,
					"origin":            "scheduler",
					"status":            "completed",
					"transferred_files": 2,
				},
			},
			{
				profileID: "prof_backup",
				action:    ActionSyncExecuted,
				actor:     "scheduler",
				details: map[string]any{
					"dry_run":           false,
					"origin":            "scheduler",
					"status":            "completed",
					"transferred_files": 5,
					"duration_sec":      3.4,
				},
			},
			{
				profileID: "prof_backup",
				action:    ActionConfigUpdated,
				actor:     "admin",
				details: map[string]any{
					"remote": "backup_remote",
					"type":   "alias",
				},
			},
			{
				profileID: "prof_sandbox",
				action:    ActionProfileUpdated,
				actor:     "admin",
				details: map[string]any{
					"version_before": 1,
					"version_after":  2,
					"max_delete":     15,
				},
			},
			{
				profileID: "prof_sandbox",
				action:    ActionDedupeExecuted,
				actor:     "mcp_agent",
				details: map[string]any{
					"mode":          "oldest",
					"by_hash":       true,
					"removed_count": 1,
				},
			},
		}

		for _, e := range seedEntries {
			rec, err := Append(db, e.profileID, e.action, e.actor, e.details)
			if err != nil {
				return fmt.Errorf("failed to seed audit entry: %w", err)
			}
			fmt.Fprintf(out, "Seeded audit block #%d [%s] %s (%s...)\n", rec.SeqID, rec.Action, rec.Actor, rec.Hash[:10])
		}

		valid, count, err := VerifyLedger(db)
		if err != nil || !valid {
			return fmt.Errorf("cryptographic verification failed after seeding: %w", err)
		}
		fmt.Fprintf(out, "✔ Successfully seeded and verified %d audit ledger blocks in %s\n", count, dbPath)
		return nil

	default:
		return fmt.Errorf("unknown audit action %q", action)
	}
}
