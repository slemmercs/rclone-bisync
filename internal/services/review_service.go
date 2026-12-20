package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/state"
	"github.com/slemmercs/rclone-bisync/internal/engine/heuristics"
	"github.com/slemmercs/rclone-bisync/internal/engine/review"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

// ReviewService orchestrates interactive sync review sessions, candidate staging, and execution.
type ReviewService struct {
	Config           *config.Config
	Client           *client.RcloneClient
	Profiles         *profiles.Service
	HeuristicsEngine *heuristics.Engine
	Audit            *AuditService
	mu               sync.Mutex
	session          *models.ReviewSession
}

// NewReviewService constructs a new review service and loads any existing persisted active session.
func NewReviewService(cfg *config.Config, rcClient *client.RcloneClient) *ReviewService {
	svc := &ReviewService{
		Config:           cfg,
		Client:           rcClient,
		HeuristicsEngine: heuristics.NewEngine(),
	}

	sessionFile := svc.sessionFilePath()
	if sessionFile != "" {
		if sess, err := review.LoadActiveSession(sessionFile); err == nil && sess != nil {
			walFile := svc.walFilePath()
			if walFile != "" {
				if entries, err := review.ReadWAL(walFile); err == nil && len(entries) > 0 {
					sess = review.ReconcileSessionWithWAL(sess, entries)
				}
			}
			svc.session = sess
		}
	}

	return svc
}

func (s *ReviewService) sessionFilePath() string {
	if s.Config == nil {
		return ""
	}
	if s.Config.ActiveReviewFile != "" {
		return s.Config.ActiveReviewFile
	}
	if s.Config.BaseDir != "" {
		return filepath.Join(s.Config.BaseDir, "active_review_session.json")
	}
	return ""
}

func (s *ReviewService) walFilePath() string {
	if s.Config == nil {
		return ""
	}
	if s.Config.ReviewDir != "" {
		return filepath.Join(s.Config.ReviewDir, "review.wal")
	}
	if s.Config.BaseDir != "" {
		return filepath.Join(s.Config.BaseDir, "review.wal")
	}
	return ""
}

func (s *ReviewService) backupsDirPath() string {
	if s.Config == nil {
		return ""
	}
	if s.Config.ReviewBackupsDir != "" {
		return s.Config.ReviewBackupsDir
	}
	if s.Config.BaseDir != "" {
		return filepath.Join(s.Config.BaseDir, "review_backups")
	}
	return ""
}

func (s *ReviewService) reviewDirPath() string {
	if s.Config == nil {
		return ""
	}
	if s.Config.ReviewDir != "" {
		return s.Config.ReviewDir
	}
	if s.Config.BaseDir != "" {
		return filepath.Join(s.Config.BaseDir, "review_sessions")
	}
	return ""
}

// HasBlockingReview returns true if an unresolved review session exists.
// If profileID is provided and non-empty, it only checks if an unresolved review session exists for that specific profile.
func (s *ReviewService) HasBlockingReview(profileID ...string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureSessionLoadedLocked()

	if s.session == nil {
		return false
	}

	if len(profileID) > 0 && profileID[0] != "" {
		target := profileID[0]
		if !reviewSessionMatchesProfile(s.session.ProfileID, target) {
			return false
		}
	}

	switch s.session.Status {
	case models.ReviewStatusCreated, models.ReviewStatusReviewing, models.ReviewStatusApplying, models.ReviewStatusFailed:
		return true
	default:
		return false
	}
}

func reviewSessionMatchesProfile(sessionProfileID, targetProfileID string) bool {
	if targetProfileID == "" {
		return true
	}
	if sessionProfileID == "" {
		return targetProfileID == "default"
	}
	return sessionProfileID == targetProfileID
}

// GetActiveSession returns the active session, attempting auto-discovery from pending deletions if none exists.
// If profileID is provided and non-empty, it returns the session only if it matches that profile (or is untagged for "default").
func (s *ReviewService) GetActiveSession(ctx context.Context, profileID ...string) (*models.ReviewSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureSessionLoadedLocked()
	if s.session != nil {
		if len(profileID) > 0 && profileID[0] != "" && !reviewSessionMatchesProfile(s.session.ProfileID, profileID[0]) {
			return nil, nil
		}
		s.session.Conflicts = s.enrichConflictRecommendationsLocked(ctx, s.session.Conflicts)
		s.session.Deletions = s.enrichDeletionRecommendationsLocked(ctx, s.session.Deletions)
		return s.session, nil
	}

	sessionFile := s.sessionFilePath()

	// If pending deletions file exists and indicates pending changes, auto-discover
	if s.Config != nil && s.Config.PendingDeletionsFile != "" {
		if _, err := os.Stat(s.Config.PendingDeletionsFile); err == nil {
			sess, err := s.discoverCandidatesLocked(ctx, "TOO_MANY_DELETES", "Safety abort: pending deletions require review")
			if err == nil && sess != nil {
				if len(sess.Deletions) == 0 && len(sess.Conflicts) == 0 {
					// Clean up empty pending deletions file and empty session so user is not stuck
					_ = os.Remove(s.Config.PendingDeletionsFile)
					if sessionFile != "" {
						_ = os.Remove(sessionFile)
					}
					s.session = nil
					return nil, nil
				}
				if len(profileID) > 0 && profileID[0] != "" && sess.ProfileID != "" && sess.ProfileID != profileID[0] {
					return nil, nil
				}
				return sess, nil
			}
		}
	}

	return nil, nil
}

// ClearSession resets the in-memory active session cache and removes any active session file on disk.
func (s *ReviewService) ClearSession() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.session = nil
	if sessionFile := s.sessionFilePath(); sessionFile != "" {
		_ = review.DismissActiveSessionFile(sessionFile)
	}
}

// DiscoverSession forces a candidate discovery pass and creates an active review session.
func (s *ReviewService) DiscoverSession(ctx context.Context, errType, errMessage string) (*models.ReviewSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.discoverCandidatesLocked(ctx, errType, errMessage)
}

func (s *ReviewService) discoverCandidatesLocked(ctx context.Context, errType, errMessage string) (*models.ReviewSession, error) {
	if s.Config == nil {
		return nil, fmt.Errorf("review service config is nil")
	}

	var logLines []string
	if s.Config.BaseDir != "" {
		daemonLog := filepath.Join(s.Config.BaseDir, "rclone-daemon.log")
		// #nosec G304 - reading configured daemon log
		if data, err := os.ReadFile(filepath.Clean(daemonLog)); err == nil {
			logLines = append(logLines, strings.Split(string(data), "\n")...)
		}
	}
	if s.Config.LogFile != "" {
		// #nosec G304 - reading configured log file
		if data, err := os.ReadFile(filepath.Clean(s.Config.LogFile)); err == nil {
			logLines = append(logLines, strings.Split(string(data), "\n")...)
		}
	}

	deletions, conflicts, _ := review.DiscoverCandidates(
		logLines,
		s.Config.PendingDeletionsFile,
		s.Config.LocalPath,
	)

	conflicts = s.enrichConflictRecommendationsLocked(ctx, conflicts)
	deletions = s.enrichDeletionRecommendationsLocked(ctx, deletions)

	sess := review.NewSession(errType, errMessage, deletions, conflicts)
	if s.Config != nil && s.Config.ProfileID != "" {
		sess.ProfileID = s.Config.ProfileID
	}
	if sess.ProfileID == "" && s.Config != nil && s.Config.PendingDeletionsFile != "" {
		if structured, err := state.ReadPendingDeletions(s.Config.PendingDeletionsFile); err == nil && structured != nil && structured.ProfileID != "" {
			sess.ProfileID = structured.ProfileID
		}
	}
	for i := range sess.Deletions {
		sess.Deletions[i].ProfileID = sess.ProfileID
	}
	for i := range sess.Conflicts {
		sess.Conflicts[i].ProfileID = sess.ProfileID
	}

	_ = review.Transition(sess, models.ReviewStatusReviewing)

	sessionFile := s.sessionFilePath()
	if sessionFile != "" {
		if err := review.SaveActiveSession(sessionFile, sess); err != nil {
			return nil, fmt.Errorf("failed to persist active session: %w", err)
		}
	}

	s.session = sess
	return s.session, nil
}

func (s *ReviewService) resolveSessionPaths(session *models.ReviewSession) (localPath, remotePath string) {
	if session != nil && session.ProfileID != "" && s.Profiles != nil {
		if p, err := s.Profiles.Get(session.ProfileID); err == nil && p != nil {
			return p.LocalPath, p.FullRemoteTarget()
		}
	}
	if s.Config != nil {
		return s.Config.LocalPath, s.Config.RemotePath
	}
	return "", ""
}

// PruneBackups removes review backups older than configured TTL from local storage and remote targets.
func (s *ReviewService) PruneBackups() (int, error) {
	if s.Config == nil {
		return 0, nil
	}

	ttlHours := s.Config.ReviewBackupTTLHours
	if ttlHours <= 0 {
		ttlHours = 48.0
	}
	ttl := time.Duration(ttlHours * float64(time.Hour))

	prunedLocal := 0
	backupsDir := s.backupsDirPath()
	if backupsDir != "" {
		n, err := review.PruneExpiredBackups(backupsDir, ttl)
		if err != nil {
			return 0, err
		}
		prunedLocal = n
	}

	prunedRemote := 0
	if s.Client != nil && s.Config.RemotePath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		n, err := review.PruneExpiredRemoteBackups(ctx, s.Client, s.Config.RemotePath, ttl)
		if err == nil {
			prunedRemote = n
		}
	}

	return prunedLocal + prunedRemote, nil
}
