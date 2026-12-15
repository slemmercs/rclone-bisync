package runner

import (
	"github.com/slemmercs/rclone-bisync/internal/audit"
)

func (r *SyncRunner) recordAuditExecuted(runID string, jobID int, origin string, durationSec float64, filesSynced int, resync, force, dryRun bool) *audit.AuditRecord {
	if r.Audit == nil {
		return nil
	}
	profileID, _ := r.profileIdentity()
	actor := "SYSTEM"
	if origin == "dashboard" || origin == "cli" {
		actor = "USER"
	}
	rec, _ := r.Audit.RecordEvent(profileID, audit.ActionSyncExecuted, actor, map[string]any{
		"run_id":       runID,
		"job_id":       jobID,
		"origin":       origin,
		"duration_sec": durationSec,
		"files_synced": filesSynced,
		"resync":       resync,
		"force":        force,
		"dry_run":      dryRun,
	})
	return rec
}
