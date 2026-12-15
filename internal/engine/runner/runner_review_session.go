package runner

import (
	"os"
	"path/filepath"
	"syscall"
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
	if r == nil || r.Config == nil {
		return
	}
	profID, _ := r.profileIdentity()
	var fileList []string
	for _, d := range deletions {
		fileList = append(fileList, d.Path)
	}

	_ = state.WritePendingDeletions(r.Config.PendingDeletionsFile, state.PendingDeletionsData{
		AbortedAt:    float64(time.Now().Unix()),
		HasDeletions: errType == "TOO_MANY_DELETES" && len(fileList) > 0,
		Error:        errMsg,
		Message:      errMsg,
		ErrorType:    errType,
		Files:        fileList,
		TotalCount:   len(fileList),
		ProfileID:    profID,
	})

	if r.Config.ActiveReviewFile != "" && (len(deletions) > 0 || len(conflicts) > 0) {
		lockPath := filepath.Clean(r.Config.ActiveReviewFile) + ".lock"
		_ = os.MkdirAll(filepath.Dir(lockPath), 0750)
		// #nosec G304 - lock file adjacent to clean active review file path
		if lockFile, lErr := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600); lErr == nil {
			defer lockFile.Close()
			if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err == nil {
				defer func() {
					_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
				}()
			}
		}

		// Do not overwrite an ongoing resolution session if it is in APPLYING, READY, or RUNNING_BISYNC state
		if existing, err := review.LoadActiveSession(r.Config.ActiveReviewFile); err == nil && existing != nil {
			if existing.Status == models.ReviewStatusApplying || existing.Status == models.ReviewStatusReady || existing.Status == models.ReviewStatusRunningBisync {
				return
			}
			sess := review.NewSession(errType, errMsg, deletions, conflicts)
			sess.ProfileID = profID
			for i := range sess.Deletions {
				sess.Deletions[i].ProfileID = profID
			}
			for i := range sess.Conflicts {
				sess.Conflicts[i].ProfileID = profID
			}
			_ = review.Transition(sess, models.ReviewStatusReviewing)
			mergeExistingSession(sess, existing)
			_ = review.SaveActiveSession(r.Config.ActiveReviewFile, sess)
			return
		}

		sess := review.NewSession(errType, errMsg, deletions, conflicts)
		sess.ProfileID = profID
		for i := range sess.Deletions {
			sess.Deletions[i].ProfileID = profID
		}
		for i := range sess.Conflicts {
			sess.Conflicts[i].ProfileID = profID
		}
		_ = review.Transition(sess, models.ReviewStatusReviewing)
		_ = review.SaveActiveSession(r.Config.ActiveReviewFile, sess)
	}
}

func mergeExistingSession(sess, existing *models.ReviewSession) {
	if existing == nil || sess == nil {
		return
	}
	if existing.ProfileID != "" && sess.ProfileID != "" && existing.ProfileID != sess.ProfileID {
		return
	}
	if existing.Status != models.ReviewStatusReviewing && existing.Status != models.ReviewStatusFailed {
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
