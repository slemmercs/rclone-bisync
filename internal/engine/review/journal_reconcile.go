package review

import (
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// ReconcileSessionWithWAL reconciles an interrupted session using its WAL entries.
func ReconcileSessionWithWAL(session *models.ReviewSession, walEntries []models.WALEntry) *models.ReviewSession {
	if session == nil {
		return nil
	}
	if len(walEntries) == 0 {
		return session
	}

	latestStep := make(map[string]models.WALEntry)
	for _, entry := range walEntries {
		if entry.ActionID != "" {
			latestStep[entry.ActionID] = entry
		}
	}

	hasFailed := false
	allCompleted := true

	for i := range session.Actions {
		action := &session.Actions[i]
		if entry, exists := latestStep[action.ID]; exists {
			if entry.BackupPath != "" && action.BackupPath == "" {
				action.BackupPath = entry.BackupPath
			}
			if entry.TargetSide != "" && action.TargetSide == "" {
				action.TargetSide = entry.TargetSide
			}
			if entry.IsDir && !action.IsDir {
				action.IsDir = true
			}
			switch entry.Step {
			case "MUTATION_COMPLETED":
				action.Status = "completed"
			case "ROLLBACK_COMPLETED":
				action.Status = "rolled_back"
			case "MUTATION_STARTED":
				action.Status = "interrupted"
				hasFailed = true
				allCompleted = false
			default:
				if entry.Error != "" {
					action.Status = "failed"
					action.Error = entry.Error
					hasFailed = true
					allCompleted = false
				}
			}
		} else if action.Status == "pending" {
			allCompleted = false
		}
	}

	knownActionIDs := make(map[string]bool, len(session.Actions))
	knownPaths := make(map[string]bool, len(session.Actions))
	for _, a := range session.Actions {
		knownActionIDs[a.ID] = true
		if a.ItemPath != "" {
			knownPaths[a.ItemPath] = true
		}
	}
	for _, entry := range walEntries {
		if entry.Step == "MUTATION_COMPLETED" && entry.ItemPath != "" && !knownActionIDs[entry.ActionID] && !knownPaths[entry.ItemPath] {
			knownActionIDs[entry.ActionID] = true
			knownPaths[entry.ItemPath] = true
			session.Actions = append(session.Actions, models.ResolutionAction{
				ID:         entry.ActionID,
				Type:       entry.Type,
				ItemPath:   entry.ItemPath,
				TargetSide: entry.TargetSide,
				BackupPath: entry.BackupPath,
				IsDir:      entry.IsDir,
				Status:     "completed",
			})
		}
	}

	if session.Status == models.ReviewStatusApplying {
		if hasFailed {
			session.Status = models.ReviewStatusFailed
		} else if allCompleted && len(session.Actions) > 0 {
			session.Status = models.ReviewStatusReady
		}
	}

	return session
}

// RecoverInterruptedActions reconstructs executed or in-flight actions from a session's WAL entries.
func RecoverInterruptedActions(walEntries []models.WALEntry) []models.ResolutionAction {
	type actionState struct {
		entry  models.WALEntry
		status string
	}
	latestByAction := make(map[string]*actionState)
	var order []string

	for _, entry := range walEntries {
		if entry.ActionID == "" || entry.ItemPath == "" {
			continue
		}
		st, exists := latestByAction[entry.ActionID]
		if !exists {
			st = &actionState{entry: entry}
			latestByAction[entry.ActionID] = st
			order = append(order, entry.ActionID)
		} else {
			if entry.BackupPath != "" {
				st.entry.BackupPath = entry.BackupPath
			}
			if entry.TargetSide != "" {
				st.entry.TargetSide = entry.TargetSide
			}
			if entry.Type != "" {
				st.entry.Type = entry.Type
			}
			st.entry.IsDir = st.entry.IsDir || entry.IsDir
		}

		switch entry.Step {
		case "MUTATION_COMPLETED":
			st.status = "completed"
		case "MUTATION_STARTED":
			if st.status != "completed" {
				st.status = "interrupted"
			}
		case "MUTATION_FAILED":
			st.status = "failed"
		case "ROLLBACK_COMPLETED":
			st.status = "rolled_back"
		}
	}

	var actions []models.ResolutionAction
	for _, id := range order {
		st := latestByAction[id]
		if st.status == "completed" || st.status == "interrupted" {
			actions = append(actions, models.ResolutionAction{
				ID:         st.entry.ActionID,
				Type:       st.entry.Type,
				ItemPath:   st.entry.ItemPath,
				TargetSide: st.entry.TargetSide,
				BackupPath: st.entry.BackupPath,
				IsDir:      st.entry.IsDir,
				Status:     st.status,
			})
		}
	}
	return actions
}
