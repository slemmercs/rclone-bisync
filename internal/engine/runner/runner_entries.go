package runner

import (
	"fmt"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) profileIdentity() (id, name string) {
	if r.Config == nil {
		return "default", ""
	}
	id = strings.TrimSpace(r.Config.ProfileID)
	if id == "" {
		id = "default"
	}
	name = strings.TrimSpace(r.Config.ProfileName)
	return id, name
}

func actionLabel(dryRun, resync bool) string {
	if dryRun {
		return "Dry run"
	}
	if resync {
		return "Resync"
	}
	return "Sync"
}

// profileLabel returns the friendly ProfileName if available, else ProfileID if not "default", else "".
func (r *SyncRunner) profileLabel() string {
	if r.Config == nil {
		return ""
	}
	name := strings.TrimSpace(r.Config.ProfileName)
	if name != "" && !strings.EqualFold(name, "default") {
		return name
	}
	id := strings.TrimSpace(r.Config.ProfileID)
	if id != "" && !strings.EqualFold(id, "default") {
		return id
	}
	return ""
}

// formatLogMsg prepends [<ProfileLabel>] to msg if a profile label is available.
func (r *SyncRunner) formatLogMsg(msg string) string {
	label := r.profileLabel()
	if label != "" {
		return fmt.Sprintf("[%s] %s", label, msg)
	}
	return msg
}

// notificationTitle prefixes the notification title with [<ProfileName>] if available.
func (r *SyncRunner) notificationTitle(base string) string {
	label := r.profileLabel()
	if label != "" {
		return fmt.Sprintf("[%s] %s", label, base)
	}
	return base
}

func (r *SyncRunner) recordAbort(
	runID, origin, msg, errType string,
	level string,
	startTime time.Time,
) {
	if r.Logger == nil {
		return
	}
	profID, profName := r.profileIdentity()
	nowStr := time.Now().Format(time.RFC3339)
	action := "SYNC_ABORTED"
	status := "ABORTED"
	if level == "error" {
		action = "SYNC_FAILED"
		status = "FAULT"
	}
	_ = r.Logger.RecordSyncRun(models.BisyncLogEntry{
		Time:        nowStr,
		Level:       level,
		Type:        "sync",
		ProfileID:   profID,
		ProfileName: profName,
		Msg:         r.formatLogMsg(msg),
		RunID:       runID,
		Origin:      origin,
		Status:      status,
		Action:      action,
		ErrorType:   errType,
		DurationSec: time.Since(startTime).Seconds(),
		StartTime:   startTime.Format(time.RFC3339),
		EndTime:     nowStr,
	})
}
