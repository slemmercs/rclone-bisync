package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (e *ResolutionExecutor) executeConflict(ctx context.Context, session *models.ReviewSession, cand models.ConflictCandidate) (err error) {
	actionID := nextActionID(session, "act-conf", cand.Path)
	action := models.ResolutionAction{
		ID:       actionID,
		Type:     cand.Decision,
		ItemPath: cand.Path,
		Status:   "pending",
	}

	defer func() {
		if err != nil && ClassifyError(err) != ErrorClassIdempotent {
			action.Status = "failed"
			action.Error = err.Error()
			recordAction(session, action)
		} else {
			action.Status = "completed"
			action.Error = ""
			recordAction(session, action)
		}
	}()

	fullLocal, rErr := ResolveSafePath(e.LocalRoot, cand.Path)
	if rErr != nil {
		return rErr
	}

	baseName := filepath.Base(fullLocal)

	switch cand.Decision {
	case models.DecisionKeepLocal:
		action.TargetSide = models.SideRemote
		if e.Client != nil {
			backupPath, bErr := RemoteBackup(ctx, e.Client, e.RemoteName, cand.Path, session.ID)
			if bErr != nil && ClassifyError(bErr) != ErrorClassIdempotent {
				errMsg := fmt.Sprintf("remote backup failed before overwrite: %v", bErr)
				e.logWAL(session.ID, actionID, "BACKUP_FAILED", cand.Path, cand.Decision, "", false, errMsg, action.TargetSide)
				return errors.New(errMsg)
			}
			if bErr == nil {
				action.BackupPath = backupPath
				e.logWAL(session.ID, actionID, "BACKUP_COMPLETED", cand.Path, cand.Decision, backupPath, false, "", action.TargetSide)
			}
			e.logWAL(session.ID, actionID, "MUTATION_STARTED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
			if ok, err := e.Client.CopyFile(ctx, e.LocalRoot, cand.Path, e.RemoteFs(), cand.Path); err != nil || !ok {
				errMsg := fmt.Sprintf("copy local to remote failed: %v", err)
				e.logWAL(session.ID, actionID, "MUTATION_FAILED", cand.Path, cand.Decision, action.BackupPath, false, errMsg, action.TargetSide)
				return errors.New(errMsg)
			}
			e.logWAL(session.ID, actionID, "MUTATION_COMPLETED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
		}

	case models.DecisionKeepRemote:
		action.TargetSide = models.SideLocal
		if _, statErr := os.Stat(fullLocal); statErr == nil {
			backupPath, bErr := LocalBackup(fullLocal, e.BackupDir, session.ID, cand.Path)
			if bErr != nil {
				return bErr
			}
			action.BackupPath = backupPath
			e.logWAL(session.ID, actionID, "BACKUP_COMPLETED", cand.Path, cand.Decision, backupPath, false, "", action.TargetSide)
		}
		if e.Client != nil {
			e.logWAL(session.ID, actionID, "MUTATION_STARTED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
			if ok, err := e.Client.CopyFile(ctx, e.RemoteFs(), cand.Path, e.LocalRoot, cand.Path); err != nil || !ok {
				errMsg := fmt.Sprintf("copy remote to local failed: %v", err)
				e.logWAL(session.ID, actionID, "MUTATION_FAILED", cand.Path, cand.Decision, action.BackupPath, false, errMsg, action.TargetSide)
				return errors.New(errMsg)
			}
			e.logWAL(session.ID, actionID, "MUTATION_COMPLETED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
		}

	case models.DecisionKeepBoth:
		action.TargetSide = models.SideRemote
		ext := filepath.Ext(cand.Path)
		baseWithoutExt := strings.TrimSuffix(baseName, ext)
		altName := fmt.Sprintf("%s.remote-conflict%s", baseWithoutExt, ext)
		altRemotePath := filepath.Join(filepath.Dir(cand.Path), altName)

		if e.Client != nil {
			backupPath, bErr := RemoteBackup(ctx, e.Client, e.RemoteName, cand.Path, session.ID)
			if bErr != nil {
				if ClassifyError(bErr) != ErrorClassIdempotent {
					errMsg := fmt.Sprintf("remote backup failed before keep-both: %v", bErr)
					e.logWAL(session.ID, actionID, "BACKUP_FAILED", cand.Path, cand.Decision, "", false, errMsg, action.TargetSide)
					return errors.New(errMsg)
				}
			} else {
				action.BackupPath = backupPath
				e.logWAL(session.ID, actionID, "BACKUP_COMPLETED", cand.Path, cand.Decision, backupPath, false, "", action.TargetSide)
			}

			e.logWAL(session.ID, actionID, "MUTATION_STARTED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
			if ok, err := e.Client.CopyFile(ctx, e.RemoteFs(), cand.Path, e.RemoteFs(), altRemotePath); err != nil || !ok {
				errMsg := fmt.Sprintf("preserve both on remote failed: %v", err)
				e.logWAL(session.ID, actionID, "MUTATION_FAILED", cand.Path, cand.Decision, action.BackupPath, false, errMsg, action.TargetSide)
				return errors.New(errMsg)
			}
			if ok, err := e.Client.CopyFile(ctx, e.LocalRoot, cand.Path, e.RemoteFs(), cand.Path); err != nil || !ok {
				errMsg := fmt.Sprintf("overwrite primary remote with local failed: %v", err)
				e.logWAL(session.ID, actionID, "MUTATION_FAILED", cand.Path, cand.Decision, action.BackupPath, false, errMsg, action.TargetSide)
				return errors.New(errMsg)
			}
			e.logWAL(session.ID, actionID, "MUTATION_COMPLETED", cand.Path, cand.Decision, action.BackupPath, false, "", action.TargetSide)
		}
	}

	return nil
}
