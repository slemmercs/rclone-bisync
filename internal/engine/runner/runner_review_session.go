package runner

import (
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine/review"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func (r *SyncRunner) buildAndSaveReviewSession(
	errType, errMsg string,
	deletions []models.DeletionCandidate,
	conflicts []models.ConflictCandidate,
) {
	var fileList []string
	for _, d := range deletions {
		fileList = append(fileList, d.Path)
	}

	_ = state.WriteJSONAtomic(r.Config.PendingDeletionsFile, map[string]interface{}{
		"aborted_at":    float64(time.Now().Unix()),
		"has_deletions": errType == "TOO_MANY_DELETES" && len(fileList) > 0,
		"error":         errMsg,
		"message":       errMsg,
		"error_type":    errType,
		"files":         fileList,
		"total_count":   len(fileList),
		"profile_id":    r.Config.ProfileID,
	})

	if r.Config.ActiveReviewFile != "" && (len(deletions) > 0 || len(conflicts) > 0) {
		sess := review.NewSession(errType, errMsg, deletions, conflicts)
		sess.ProfileID = r.Config.ProfileID
		for i := range sess.Deletions {
			sess.Deletions[i].ProfileID = r.Config.ProfileID
		}
		for i := range sess.Conflicts {
			sess.Conflicts[i].ProfileID = r.Config.ProfileID
		}
		_ = review.Transition(sess, models.ReviewStatusReviewing)
		if existing, err := review.LoadActiveSession(r.Config.ActiveReviewFile); err == nil && existing != nil {
			mergeExistingSession(sess, existing)
		}
		_ = review.SaveActiveSession(r.Config.ActiveReviewFile, sess)
	}
}

func mergeExistingSession(sess, existing *models.ReviewSession) {
	if existing.Status != models.ReviewStatusReviewing && existing.Status != models.ReviewStatusFailed && existing.Status != models.ReviewStatusApplying {
		return
	}
	sess.ID = existing.ID
	sess.CreatedAt = existing.CreatedAt
	sess.Actions = existing.Actions
	existingDel := make(map[string]models.DeletionCandidate, len(existing.Deletions))
	for _, d := range existing.Deletions {
		existingDel[d.Path] = d
	}
	for i := range sess.Deletions {
		if prev, ok := existingDel[sess.Deletions[i].Path]; ok && prev.Resolved {
			sess.Deletions[i].Decision = prev.Decision
			sess.Deletions[i].Resolved = prev.Resolved
		}
	}
	existingConf := make(map[string]models.ConflictCandidate, len(existing.Conflicts))
	for _, c := range existing.Conflicts {
		existingConf[c.Path] = c
	}
	for i := range sess.Conflicts {
		if prev, ok := existingConf[sess.Conflicts[i].Path]; ok && prev.Resolved {
			sess.Conflicts[i].Decision = prev.Decision
			sess.Conflicts[i].Resolved = prev.Resolved
		}
	}
}
