package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

// IntegrityService coordinates deep parity and cryptcheck verification between local and remote storage.
type IntegrityService struct {
	Config    *config.Config
	Client    *client.RcloneClient
	Logger    *logger.Logger
	Profiles  *profiles.Service
	Audit     *AuditService
	mu        sync.RWMutex
	results   map[string]*models.IntegrityCheckResult
	pollSleep time.Duration
}

// NewIntegrityService constructs an IntegrityService instance.
func NewIntegrityService(
	cfg *config.Config,
	c *client.RcloneClient,
	log *logger.Logger,
	profs *profiles.Service,
	auditSvc *AuditService,
) *IntegrityService {
	return &IntegrityService{
		Config:    cfg,
		Client:    c,
		Logger:    log,
		Profiles:  profs,
		Audit:     auditSvc,
		results:   make(map[string]*models.IntegrityCheckResult),
		pollSleep: 500 * time.Millisecond,
	}
}

// SetPollSleep overrides the polling sleep interval (useful for fast unit tests).
func (s *IntegrityService) SetPollSleep(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pollSleep = d
}

// StartIntegrityCheck triggers an asynchronous operations/check job and returns initial tracking state.
func (s *IntegrityService) StartIntegrityCheck(ctx context.Context, req models.IntegrityCheckRequest, actor string) (*models.IntegrityCheckResult, error) {
	if s.Client == nil {
		return nil, fmt.Errorf("rclone client not configured")
	}
	if s.Profiles == nil {
		return nil, fmt.Errorf("profiles service not configured")
	}

	p, err := s.Profiles.Get(req.ProfileID)
	if err != nil || p == nil {
		return nil, fmt.Errorf("profile %q not found", req.ProfileID)
	}

	if actor == "SYSTEM" && !p.Safety.DeepVerifyAfterSync {
		return nil, nil
	}

	isCrypt := false
	if p.Remote != "" {
		if cfg := s.Client.GetRemoteConfig(ctx, p.Remote); cfg != nil {
			if rtype, ok := cfg["type"].(string); ok && strings.EqualFold(rtype, "crypt") {
				isCrypt = true
			}
		}
	}

	s.mu.Lock()
	if existing, ok := s.results[p.ID]; ok && existing != nil && existing.Status == "running" && !req.Force {
		s.mu.Unlock()
		return nil, fmt.Errorf("integrity check already running for profile %q (job #%d)", p.ID, existing.JobID)
	}
	s.mu.Unlock()

	jobID, err := s.Client.TriggerCheck(ctx, p.LocalPath, p.FullRemoteTarget(), req.Download, req.OneWay)
	if err != nil {
		return nil, err
	}

	startTime := time.Now().UTC()
	result := &models.IntegrityCheckResult{
		Status:    "running",
		ProfileID: p.ID,
		JobID:     jobID,
		IsCrypt:   isCrypt,
		StartedAt: startTime.Format(time.RFC3339),
	}

	s.mu.Lock()
	s.results[p.ID] = result
	s.mu.Unlock()

	if s.Logger != nil {
		s.Logger.Info(fmt.Sprintf("[%s] Triggered integrity check job #%d (crypt=%t)", p.ID, jobID, isCrypt))
	}

	// #nosec G118 - detached background polling job independent of request lifecycle
	go s.pollJob(p.ID, jobID, actor, isCrypt, startTime)

	return result.Clone(), nil
}

// GetIntegrityStatus retrieves the latest verification status for a profile.
func (s *IntegrityService) GetIntegrityStatus(profileID string) (*models.IntegrityCheckResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res, ok := s.results[profileID]
	if !ok {
		return nil, fmt.Errorf("no integrity check records found for profile %q", profileID)
	}
	return res.Clone(), nil
}

func (s *IntegrityService) pollJob(profileID string, jobID int, actor string, isCrypt bool, startTime time.Time) {
	timeout := 10 * time.Minute
	deadline := time.Now().Add(timeout)

	s.mu.RLock()
	sleepDur := s.pollSleep
	s.mu.RUnlock()

	for time.Now().Before(deadline) {
		time.Sleep(sleepDur)

		status, err := s.Client.GetJobStatus(context.Background(), jobID)
		if err != nil {
			continue
		}

		finished, _ := status["finished"].(bool)
		if !finished {
			continue
		}

		s.handleJobFinished(profileID, jobID, actor, isCrypt, startTime, status)
		return
	}

	// Job timed out
	s.mu.Lock()
	if res, ok := s.results[profileID]; ok && res.JobID == jobID {
		resCopy := res.Clone()
		resCopy.Status = "failed"
		resCopy.Error = "verification job timed out"
		resCopy.DurationSec = time.Since(startTime).Seconds()
		resCopy.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		s.results[profileID] = resCopy
	}
	s.mu.Unlock()
}

func (s *IntegrityService) handleJobFinished(
	profileID string,
	jobID int,
	actor string,
	isCrypt bool,
	startTime time.Time,
	status map[string]interface{},
) {
	duration := time.Since(startTime).Seconds()
	completedAt := time.Now().UTC().Format(time.RFC3339)
	jobErr, _ := status["error"].(string)

	output, _ := status["output"].(map[string]interface{})
	checks := getInt(output, "checks")
	differences := getInt(output, "differences")
	errCount := getInt(output, "errors")
	missingOnSrc := getInt(output, "missingOnOne")
	missingOnDst := getInt(output, "missingOn2")

	var diffFiles []string
	if rawDiffs, ok := output["diffFiles"].([]interface{}); ok {
		for _, d := range rawDiffs {
			if str, ok := d.(string); ok && str != "" {
				diffFiles = append(diffFiles, str)
			}
		}
	}

	resStatus := "completed"
	if jobErr != "" {
		resStatus = "failed"
	}

	var seqID int64
	if s.Audit != nil {
		action := audit.ActionIntegrityVerified
		if differences > 0 || errCount > 0 || jobErr != "" {
			action = audit.ActionIntegrityDriftDetected
		}
		if actor == "" {
			actor = "SYSTEM"
		}
		details := map[string]any{
			"job_id":         jobID,
			"is_crypt":       isCrypt,
			"checks":         checks,
			"differences":    differences,
			"errors":         errCount,
			"missing_on_src": missingOnSrc,
			"missing_on_dst": missingOnDst,
			"duration_sec":   duration,
		}
		if jobErr != "" {
			details["error"] = jobErr
		}
		if rec, err := s.Audit.RecordEvent(profileID, action, actor, details); err == nil && rec != nil {
			seqID = rec.SeqID
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	res := &models.IntegrityCheckResult{
		Status:       resStatus,
		ProfileID:    profileID,
		JobID:        jobID,
		IsCrypt:      isCrypt,
		Checks:       checks,
		Differences:  differences,
		Errors:       errCount,
		MissingOnSrc: missingOnSrc,
		MissingOnDst: missingOnDst,
		DiffFiles:    diffFiles,
		DurationSec:  duration,
		StartedAt:    startTime.Format(time.RFC3339),
		CompletedAt:  completedAt,
		AuditSeqID:   seqID,
		Error:        jobErr,
	}
	s.results[profileID] = res

	if s.Logger != nil {
		s.Logger.Info(fmt.Sprintf(
			"[%s] Integrity check completed in %.1fs: %d checks, %d diffs, %d errors",
			profileID, duration, checks, differences, errCount,
		))
	}
}

func getInt(m map[string]interface{}, key string) int {
	if m == nil {
		return 0
	}
	val, ok := m[key]
	if !ok {
		return 0
	}
	switch v := val.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return 0
	}
}
