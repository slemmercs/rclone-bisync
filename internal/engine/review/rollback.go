package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

// RollbackSession performs Saga compensation in reverse order for all actions executed in the session.
func RollbackSession(ctx context.Context, session *models.ReviewSession, executor *ResolutionExecutor) error {
	if session == nil {
		return fmt.Errorf("session is nil")
	}
	if executor == nil {
		return fmt.Errorf("executor is nil")
	}

	if err := Transition(session, models.ReviewStatusRollback); err != nil {
		return err
	}

	// Detach from parent cancellation so compensation steps safely run to completion
	rbCtx := context.WithoutCancel(ctx)

	var rollbackErr error

	// Revert actions in reverse chronological order
	for i := len(session.Actions) - 1; i >= 0; i-- {
		action := &session.Actions[i]
		if action.Status != "completed" && action.Status != "interrupted" {
			continue
		}

		fullLocal, _ := ResolveSafePath(executor.LocalRoot, action.ItemPath)
		var itemErr error

		// 1. Restore from backup if backup was captured
		if action.BackupPath != "" {
			if strings.HasPrefix(action.BackupPath, ".review_backups") && executor.Client != nil {
				// Remote server-side backup
				if err := RestoreRemoteBackup(rbCtx, executor.Client, executor.RemoteName, action.BackupPath, action.ItemPath, action.IsDir); err != nil {
					itemErr = fmt.Errorf("failed restoring remote backup %s: %w", action.BackupPath, err)
				}
			} else {
				// Local file backup
				if fullLocal == "" {
					itemErr = fmt.Errorf("cannot restore local backup: unsafe or invalid item path %q", action.ItemPath)
				} else if _, err := os.Stat(action.BackupPath); err != nil {
					itemErr = fmt.Errorf("local backup file missing: %s: %w", action.BackupPath, err)
				} else {
					if err := RestoreLocalBackup(action.BackupPath, fullLocal); err != nil {
						itemErr = fmt.Errorf("failed restoring local backup %s: %w", action.BackupPath, err)
					}
				}
			}
		} else if action.Type == models.DecisionRestoreItem {
			// Restore created a new file where none existed; remove the newly created copy ONLY.
			// NEVER delete the source file on the surviving side!
			targetSide := action.TargetSide
			if targetSide == "" {
				if action.BackupSide == models.SideLocal {
					targetSide = models.SideLocal
				} else if action.BackupSide == models.SideRemote {
					targetSide = models.SideRemote
				}
			}
			if targetSide == "" {
				for _, del := range session.Deletions {
					if del.Path == action.ItemPath {
						if del.Source == models.SideRemote {
							targetSide = models.SideRemote
						} else {
							targetSide = models.SideLocal
						}
						break
					}
				}
			}
			if targetSide == "" {
				localExists := false
				if fullLocal != "" {
					if _, err := os.Stat(fullLocal); err == nil {
						localExists = true
					}
				}
				if localExists && executor.Client == nil {
					targetSide = models.SideLocal
				} else if !localExists && executor.Client != nil {
					targetSide = models.SideRemote
				}
			}

			if targetSide == models.SideLocal {
				// Original deletion was on Local; restore copied Remote -> Local.
				// Rollback must remove the restored local copy only!
				if fullLocal == "" {
					itemErr = fmt.Errorf("cannot safely rollback restore-item: unsafe local path %q", action.ItemPath)
				} else if action.IsDir {
					_ = os.RemoveAll(fullLocal)
				} else {
					_ = os.Remove(fullLocal)
				}
			} else if targetSide == models.SideRemote {
				// Original deletion was on Remote; restore copied Local -> Remote.
				// Rollback must remove the restored remote copy only!
				if executor.Client != nil {
					if action.IsDir {
						_, _ = executor.Client.PurgeDir(rbCtx, executor.RemoteFs(), action.ItemPath)
					} else {
						_, _ = executor.Client.DeleteFile(rbCtx, executor.RemoteFs(), action.ItemPath)
					}
				}
			} else {
				itemErr = fmt.Errorf("cannot safely rollback restore-item: target side ambiguous for %s", action.ItemPath)
			}
		}

		// If keep-both created a conflict duplicate on remote, clean up that duplicate
		if action.Type == models.DecisionKeepBoth && executor.Client != nil {
			ext := filepath.Ext(action.ItemPath)
			baseName := filepath.Base(action.ItemPath)
			baseWithoutExt := strings.TrimSuffix(baseName, ext)
			altName := fmt.Sprintf("%s.remote-conflict%s", baseWithoutExt, ext)
			altRemotePath := filepath.Join(filepath.Dir(action.ItemPath), altName)
			if ok, err := executor.Client.DeleteFile(rbCtx, executor.RemoteFs(), altRemotePath); err != nil || !ok {
				if ClassifyError(err) != ErrorClassIdempotent && itemErr == nil {
					itemErr = fmt.Errorf("failed deleting conflict copy on remote %s: %w", altRemotePath, err)
				}
			}
		}

		if itemErr != nil {
			if rollbackErr == nil {
				rollbackErr = itemErr
			}
			continue
		}

		if executor.WALPath != "" {
			_ = AppendWAL(executor.WALPath, models.WALEntry{
				SessionID:  session.ID,
				ActionID:   action.ID,
				Step:       "ROLLBACK_COMPLETED",
				ItemPath:   action.ItemPath,
				Type:       action.Type,
				TargetSide: action.TargetSide,
				Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
			})
		}
		action.Status = "rolled_back"
	}

	// Session transitions back to REVIEWING for user inspection and adjustments
	_ = Transition(session, models.ReviewStatusReviewing)
	return rollbackErr
}
