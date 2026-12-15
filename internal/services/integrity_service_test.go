package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func setupIntegrityTest(t *testing.T, checkOutput map[string]interface{}, remoteType string) (*services.IntegrityService, *services.AuditService, *httptest.Server) {
	t.Helper()
	var checkCalls int32
	var statusCalls int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/config/get":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"type": remoteType,
			})
		case "/operations/check":
			atomic.AddInt32(&checkCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jobid": 777,
			})
		case "/job/status":
			atomic.AddInt32(&statusCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished": true,
				"success":  true,
				"output":   checkOutput,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	rcClient := client.NewRcloneClient(srv.URL, "", "")
	tmpDir := t.TempDir()
	logFile := filepath.Join(tmpDir, "bisync.log")
	testLogger, _ := logger.New(logFile, false)

	db, err := audit.OpenDB(filepath.Join(tmpDir, "audit.db"))
	if err != nil {
		t.Fatalf("failed to open audit db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	auditSvc := services.NewAuditService(db, testLogger)

	pStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	if err != nil {
		t.Fatalf("failed to create profile store: %v", err)
	}
	profSvc := profiles.NewService(pStore, nil, nil)

	_, _ = profSvc.Create(context.Background(), &profiles.Profile{
		ID:        "prof-integrity",
		Name:      "Parity Test",
		Remote:    "myremote",
		LocalPath: tmpDir,
		Safety: profiles.SafetySettings{
			DeepVerifyAfterSync: true,
		},
	})

	cfg := &config.Config{BaseDir: tmpDir}
	svc := services.NewIntegrityService(cfg, rcClient, testLogger, profSvc, auditSvc)
	svc.SetPollSleep(10 * time.Millisecond)

	return svc, auditSvc, srv
}

func TestIntegrityService_VerifiedSuccess(t *testing.T) {
	output := map[string]interface{}{
		"checks":       25,
		"differences":  0,
		"errors":       0,
		"missingOnOne": 0,
		"missingOn2":   0,
	}

	svc, auditSvc, srv := setupIntegrityTest(t, output, "drive")
	defer srv.Close()

	res, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{
		ProfileID: "prof-integrity",
	}, "operator")
	if err != nil {
		t.Fatalf("expected successful start, got %v", err)
	}
	if res.JobID != 777 || res.Status != "running" {
		t.Fatalf("expected running job #777, got %+v", res)
	}

	// Poll until completed
	var latest *models.IntegrityCheckResult
	for i := 0; i < 50; i++ {
		time.Sleep(20 * time.Millisecond)
		latest, err = svc.GetIntegrityStatus("prof-integrity")
		if err == nil && latest.Status == "completed" {
			break
		}
	}

	if latest == nil || latest.Status != "completed" {
		t.Fatalf("expected completed status, got %+v", latest)
	}
	if latest.Checks != 25 || latest.Differences != 0 {
		t.Fatalf("unexpected result metrics: %+v", latest)
	}

	// Verify Audit Record
	records, _, err := auditSvc.Query(audit.Filter{ProfileID: "prof-integrity"})
	if err != nil || len(records) == 0 {
		t.Fatalf("expected audit record, err=%v len=%d", err, len(records))
	}
	if records[0].Action != audit.ActionIntegrityVerified {
		t.Fatalf("expected INTEGRITY_VERIFIED action, got %s", records[0].Action)
	}
}

func TestIntegrityService_DriftDetected(t *testing.T) {
	output := map[string]interface{}{
		"checks":       20,
		"differences":  3,
		"errors":       0,
		"missingOnOne": 1,
		"missingOn2":   2,
		"diffFiles":    []interface{}{"doc1.txt", "doc2.txt"},
	}

	svc, auditSvc, srv := setupIntegrityTest(t, output, "s3")
	defer srv.Close()

	_, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{
		ProfileID: "prof-integrity",
	}, "operator")
	if err != nil {
		t.Fatalf("failed to start check: %v", err)
	}

	var latest *models.IntegrityCheckResult
	for i := 0; i < 50; i++ {
		time.Sleep(20 * time.Millisecond)
		latest, err = svc.GetIntegrityStatus("prof-integrity")
		if err == nil && latest.Status == "completed" {
			break
		}
	}

	if latest == nil || latest.Differences != 3 {
		t.Fatalf("expected 3 differences, got %+v", latest)
	}
	if len(latest.DiffFiles) != 2 {
		t.Fatalf("expected 2 diffFiles, got %+v", latest.DiffFiles)
	}

	records, _, err := auditSvc.Query(audit.Filter{ProfileID: "prof-integrity"})
	if err != nil || len(records) == 0 {
		t.Fatalf("expected audit record, err=%v", err)
	}
	if records[0].Action != audit.ActionIntegrityDriftDetected {
		t.Fatalf("expected INTEGRITY_DRIFT_DETECTED action, got %s", records[0].Action)
	}
}

func TestIntegrityService_CryptRemote(t *testing.T) {
	output := map[string]interface{}{
		"checks":      10,
		"differences": 0,
	}

	svc, _, srv := setupIntegrityTest(t, output, "crypt")
	defer srv.Close()

	res, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{
		ProfileID: "prof-integrity",
	}, "operator")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	if !res.IsCrypt {
		t.Fatal("expected IsCrypt to be true for crypt remote")
	}
}

func TestIntegrityService_SystemTriggerRespectsFlag(t *testing.T) {
	output := map[string]interface{}{"checks": 5, "differences": 0}
	svc, _, srv := setupIntegrityTest(t, output, "drive")
	defer srv.Close()

	// Update profile to have DeepVerifyAfterSync: false
	p, _ := svc.Profiles.Get("prof-integrity")
	p.Safety.DeepVerifyAfterSync = false
	_, _ = svc.Profiles.Update(context.Background(), p, "disable deep verify")

	res, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{
		ProfileID: "prof-integrity",
	}, "SYSTEM")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if res != nil {
		t.Fatalf("expected nil result when SYSTEM trigger has DeepVerifyAfterSync=false, got %+v", res)
	}
}

func TestIntegrityService_DuplicateGuardAndCloning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/config/get":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"type": "drive"})
		case "/operations/check":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"jobid": 999})
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"finished": false})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rcClient := client.NewRcloneClient(srv.URL, "", "")
	tmpDir := t.TempDir()
	store, _ := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), "")
	profSvc := profiles.NewService(store, rcClient, nil)
	_, _ = profSvc.Create(context.Background(), &profiles.Profile{
		ID:        "p-dup",
		Name:      "Dup Test",
		LocalPath: filepath.Join(tmpDir, "local"),
		Remote:    "drive",
	})

	svc := services.NewIntegrityService(&config.Config{}, rcClient, nil, profSvc, nil)

	res1, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{ProfileID: "p-dup"}, "user")
	if err != nil {
		t.Fatalf("first start failed: %v", err)
	}
	if res1.Status != "running" {
		t.Fatalf("expected running status, got: %s", res1.Status)
	}

	// Second start without Force should fail
	_, err = svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{ProfileID: "p-dup"}, "user")
	if err == nil {
		t.Fatal("expected error on duplicate start without force")
	}

	// Second start WITH Force should succeed
	resForced, err := svc.StartIntegrityCheck(context.Background(), models.IntegrityCheckRequest{ProfileID: "p-dup", Force: true}, "user")
	if err != nil {
		t.Fatalf("forced start failed: %v", err)
	}
	if resForced == nil {
		t.Fatal("expected non-nil forced result")
	}

	// Verify deep cloning from GetIntegrityStatus
	status, err := svc.GetIntegrityStatus("p-dup")
	if err != nil {
		t.Fatalf("get status failed: %v", err)
	}
	status.Status = "tampered"
	status2, _ := svc.GetIntegrityStatus("p-dup")
	if status2.Status == "tampered" {
		t.Fatal("mutating status pointer mutated internal service state; cloning missing")
	}
}
