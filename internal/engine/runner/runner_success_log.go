package runner

import (
	"fmt"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) logSuccessEntries(
	runID string,
	jobID int,
	origin, profID, profName, action string,
	duration float64,
	startTime time.Time,
	seqID int64,
	actor string,
	monitorRes client.MonitorJobResult,
	fileOps []models.SyncFileOp,
) {
	if r.Logger == nil {
		return
	}

	_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
		Time:        time.Now().Format(time.RFC3339),
		Level:       "info",
		Type:        "sync",
		ProfileID:   profID,
		ProfileName: profName,
		Msg:         r.formatLogMsg(fmt.Sprintf("%s succeeded in %.1fs (%d file(s) transferred)", action, duration, monitorRes.FilesSynced)),
		RunID:       runID,
		JobID:       jobID,
		Origin:      origin,
		Status:      "SUCCESS",
		Action:      "SYNC_EXECUTED",
		DurationSec: duration,
		FilesSynced: monitorRes.FilesSynced,
		StartTime:   startTime.Format(time.RFC3339),
		EndTime:     time.Now().Format(time.RFC3339),
		SeqID:       seqID,
		Actor:       actor,
	})

	maxLogged := 50
	for i, op := range fileOps {
		if i >= maxLogged {
			break
		}
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "info",
			Type:        "sync_file",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(op.Msg),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "SUCCESS",
			Object:      op.Path,
			Action:      op.Action,
		})
	}

	if monitorRes.FilesSynced > len(fileOps) && len(fileOps) > 0 {
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "info",
			Type:        "sync_overflow",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("... and %d more transferred files omitted from dock (capped at %d)", monitorRes.FilesSynced-len(fileOps), len(fileOps))),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "SUCCESS",
		})
	} else if len(fileOps) > maxLogged {
		_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
			Time:        time.Now().Format(time.RFC3339),
			Level:       "info",
			Type:        "sync_overflow",
			ProfileID:   profID,
			ProfileName: profName,
			Msg:         r.formatLogMsg(fmt.Sprintf("... and %d more transferred files omitted from dock (capped at %d)", len(fileOps)-maxLogged, maxLogged)),
			RunID:       runID,
			JobID:       jobID,
			Origin:      origin,
			Status:      "SUCCESS",
		})
	}
}
