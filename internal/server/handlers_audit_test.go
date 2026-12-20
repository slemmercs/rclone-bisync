package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
	"github.com/slemmercs/rclone-bisync/internal/services"
)

func setupTestServerWithAudit(t *testing.T) (*Server, *services.AuditService) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_audit.db")

	db, err := audit.OpenDB(dbPath)
	if err != nil {
		t.Fatalf("failed to open audit db: %v", err)
	}

	auditSvc := services.NewAuditService(db, nil)
	auditSvc.DBPath = dbPath
	cfg := &config.Config{
		BaseDir:     tmpDir,
		AuditDBPath: dbPath,
	}

	s := NewServer(cfg, nil, nil)
	s.AuditService = auditSvc
	return s, auditSvc
}

func TestAuditEndpoints(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	// 1. Initial GET /api/audit/records (empty)
	req := httptest.NewRequest(http.MethodGet, "/api/audit/records", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var emptyResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &emptyResp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if emptyResp["status"] != "success" || emptyResp["total"].(float64) != 0 {
		t.Fatalf("unexpected empty response: %+v", emptyResp)
	}

	// 2. Append records
	_, _ = auditSvc.RecordEvent("gdrive", audit.ActionSyncExecuted, "SYSTEM", map[string]any{"ok": true})
	_, _ = auditSvc.RecordEvent("gdrive", audit.ActionConflictResolved, "USER", map[string]any{"file": "test.txt"})

	// 3. GET /api/audit/records (with data)
	req = httptest.NewRequest(http.MethodGet, "/api/audit/records?limit=10&page=1", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if resp["total"].(float64) != 2 {
		t.Fatalf("expected total 2, got %v", resp["total"])
	}

	// 4. GET /api/audit/verify
	req = httptest.NewRequest(http.MethodGet, "/api/audit/verify", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var verifyResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &verifyResp); err != nil {
		t.Fatalf("failed to parse verify response: %v", err)
	}
	if verifyResp["valid"] != true || verifyResp["total_records"].(float64) != 2 {
		t.Fatalf("expected valid=true and total=2, got: %+v", verifyResp)
	}
	if verifyResp["head_hash"] == "" || verifyResp["head_hash"] == audit.GenesisHash {
		t.Fatalf("expected non-genesis head hash, got %v", verifyResp["head_hash"])
	}

	// 5. GET /api/audit/export?format=jsonl
	req = httptest.NewRequest(http.MethodGet, "/api/audit/export?format=jsonl", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "ndjson") {
		t.Fatalf("expected ndjson content-type, got %s", w.Header().Get("Content-Type"))
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 exported lines, got %d", len(lines))
	}

	// 6. GET /api/audit/export?format=csv
	req = httptest.NewRequest(http.MethodGet, "/api/audit/export?format=csv", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "csv") {
		t.Fatalf("expected csv content-type, got %s", w.Header().Get("Content-Type"))
	}
	csvLines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if len(csvLines) != 3 { // Header + 2 rows
		t.Fatalf("expected 3 csv lines, got %d", len(csvLines))
	}
}

func TestAuditEndpoints_NilService(t *testing.T) {
	srv := NewServer(&config.Config{}, nil, nil)
	srv.AuditService = nil

	// GET /api/audit/records
	req := httptest.NewRequest(http.MethodGet, "/api/audit/records", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on nil service, got %d", w.Code)
	}

	// GET /api/audit/verify
	req = httptest.NewRequest(http.MethodGet, "/api/audit/verify", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on nil service, got %d", w.Code)
	}

	// GET /api/audit/export
	req = httptest.NewRequest(http.MethodGet, "/api/audit/export", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on nil service export, got %d", w.Code)
	}
}

func TestAuditRecords_ProfileNameResolution(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	// Setup profile store & service
	tmpDir := t.TempDir()
	pStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create profile store: %v", err)
	}
	_ = pStore.Save(&profiles.Profile{
		ID:        "prof_abc123",
		Name:      "OneDrive (Personal)",
		Remote:    "onedrive:",
		LocalPath: filepath.Join(tmpDir, "onedrive"),
	}, "test setup")

	pService := profiles.NewService(pStore, nil, nil)
	srv.ProfileService = pService

	// Record audit events
	_, _ = auditSvc.RecordEvent("prof_abc123", audit.ActionSyncExecuted, "SYSTEM", map[string]any{"files": 5})
	_, _ = auditSvc.RecordEvent("default", audit.ActionSyncExecuted, "SYSTEM", map[string]any{"files": 1})

	// 1. GET /api/audit/records without filter -> should enrich profile_name
	req := httptest.NewRequest(http.MethodGet, "/api/audit/records", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp struct {
		Records []struct {
			ProfileID   string `json:"profile_id"`
			ProfileName string `json:"profile_name"`
		} `json:"records"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if resp.Total != 2 {
		t.Fatalf("expected total 2, got %d", resp.Total)
	}
	if resp.Records[0].ProfileName != "Default" && resp.Records[0].ProfileName != "OneDrive (Personal)" {
		t.Fatalf("expected friendly name, got %s", resp.Records[0].ProfileName)
	}

	// 2. Filter by human friendly profile name "OneDrive (Personal)"
	req = httptest.NewRequest(http.MethodGet, "/api/audit/records?profile_id=OneDrive+(Personal)", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	var filteredResp struct {
		Records []struct {
			ProfileID   string `json:"profile_id"`
			ProfileName string `json:"profile_name"`
		} `json:"records"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &filteredResp); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if filteredResp.Total != 1 {
		t.Fatalf("expected 1 record when filtered by friendly name, got %d", filteredResp.Total)
	}
	if filteredResp.Records[0].ProfileID != "prof_abc123" || filteredResp.Records[0].ProfileName != "OneDrive (Personal)" {
		t.Fatalf("unexpected record details: %+v", filteredResp.Records[0])
	}
}

func TestHandleRemoteDedupe_AuditLogging(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	payload, _ := json.Marshal(map[string]any{
		"remote":  "gdrive",
		"path":    "documents",
		"mode":    "oldest",
		"by_hash": false,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payload)))
	req.Header.Set("X-Dashboard-Request", "1")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d", w.Code)
	}

	var initResp models.DedupeResponse
	_ = json.Unmarshal(w.Body.Bytes(), &initResp)
	if initResp.Status != "confirmation_required" || initResp.TicketID == "" {
		t.Fatalf("expected confirmation_required with ticket_id, got: %+v", initResp)
	}

	// Step 2: Confirm dedupe with issued ticket
	payloadConfirm, _ := json.Marshal(map[string]any{
		"remote":             "gdrive",
		"path":               "documents",
		"mode":               "oldest",
		"by_hash":            false,
		"confirmation_token": initResp.TicketID,
	})
	reqConfirm := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payloadConfirm)))
	reqConfirm.Header.Set("X-Dashboard-Request", "1")
	wConfirm := httptest.NewRecorder()
	srv.ServeHTTP(wConfirm, reqConfirm)

	if wConfirm.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d", wConfirm.Code)
	}

	records, total, err := auditSvc.Query(audit.Filter{Action: audit.ActionDedupeExecuted})
	if err != nil {
		t.Fatalf("failed to query audit records: %v", err)
	}
	if total != 1 || len(records) != 1 {
		t.Fatalf("expected 1 DEDUPE_EXECUTED record, got %d", total)
	}
	if records[0].Action != audit.ActionDedupeExecuted {
		t.Errorf("expected action %s, got %s", audit.ActionDedupeExecuted, records[0].Action)
	}
	if !strings.Contains(string(records[0].Details), `"remote":"gdrive"`) {
		t.Errorf("expected remote gdrive in details, got %s", string(records[0].Details))
	}
	if !strings.Contains(string(records[0].Details), `"run_id":"dedupe-`) {
		t.Errorf("expected run_id in details, got %s", string(records[0].Details))
	}
	if strings.Contains(string(records[0].Details), `"output"`) {
		t.Errorf("expected output to NOT be stored in audit ledger details, got %s", string(records[0].Details))
	}

	var resp models.DedupeResponse
	if err := json.Unmarshal(wConfirm.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !strings.HasPrefix(resp.RunID, "dedupe-") {
		t.Errorf("expected response RunID to start with dedupe-, got %s", resp.RunID)
	}
}

func TestRemoteDedupe_ListModeLogs(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	payload, _ := json.Marshal(map[string]any{
		"remote":  "gdrive",
		"path":    "documents",
		"mode":    "list",
		"by_hash": true,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payload)))
	req.Header.Set("X-Dashboard-Request", "1")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d", w.Code)
	}

	var resp models.DedupeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !strings.HasPrefix(resp.RunID, "dedupe-") {
		t.Errorf("expected response RunID to start with dedupe-, got %s", resp.RunID)
	}

	// Verify no ActionDedupeExecuted audit record for list preview mode
	records, total, err := auditSvc.Query(audit.Filter{Action: audit.ActionDedupeExecuted})
	if err != nil {
		t.Fatalf("failed to query audit records: %v", err)
	}
	if total != 0 || len(records) != 0 {
		t.Fatalf("expected 0 DEDUPE_EXECUTED records for list mode, got %d", total)
	}
}
func TestRemoteDedupe_ZeroDeletedNoAudit(t *testing.T) {
	mockRC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": "No duplicate files found\n",
		})
	}))
	defer mockRC.Close()

	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	rcClient := client.NewRcloneClient(mockRC.URL, "", "")
	srv.SyncService = &services.SyncService{
		Client: rcClient,
	}

	payload, _ := json.Marshal(map[string]any{
		"remote":  "gdrive",
		"path":    "documents",
		"mode":    "oldest",
		"by_hash": false,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payload)))
	req.Header.Set("X-Dashboard-Request", "1")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d", w.Code)
	}

	// Verify no ActionDedupeExecuted audit record when deletedCount == 0
	records, total, err := auditSvc.Query(audit.Filter{Action: audit.ActionDedupeExecuted})
	if err != nil {
		t.Fatalf("failed to query audit records: %v", err)
	}
	if total != 0 || len(records) != 0 {
		t.Fatalf("expected 0 DEDUPE_EXECUTED records when 0 files deleted, got %d", total)
	}
}

func TestHandleAuditReset(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	// 1. Method not allowed for GET
	reqGet := httptest.NewRequest(http.MethodGet, "/api/audit/reset", nil)
	wGet := httptest.NewRecorder()
	srv.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", wGet.Code)
	}

	// 2. Nil service returns error in body
	nilSrv := NewServer(&config.Config{}, nil, nil)
	reqNil := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	reqNil.Header.Set("X-Dashboard-Request", "1")
	wNil := httptest.NewRecorder()
	nilSrv.ServeHTTP(wNil, reqNil)
	if !strings.Contains(wNil.Body.String(), "Audit service is not available") {
		t.Fatalf("expected error message on nil service, got: %s", wNil.Body.String())
	}

	// 3. Successful reset via two-step confirmation
	_, _ = auditSvc.RecordEvent("p1", audit.ActionSyncExecuted, "SYSTEM", nil)
	reqPost := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	reqPost.Header.Set("X-Dashboard-Request", "1")
	wPost := httptest.NewRecorder()
	srv.ServeHTTP(wPost, reqPost)
	if wPost.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset initiation, got %d", wPost.Code)
	}
	var res map[string]any
	_ = json.Unmarshal(wPost.Body.Bytes(), &res)
	if res["status"] != "confirmation_required" || res["ticket_id"] == nil {
		t.Fatalf("expected status confirmation_required with ticket_id, got: %+v", res)
	}

	ticketID := res["ticket_id"].(string)
	confirmPayload, _ := json.Marshal(map[string]any{
		"confirmation_token": ticketID,
	})
	reqConfirm := httptest.NewRequest(http.MethodPost, "/api/audit/reset", bytes.NewReader(confirmPayload))
	reqConfirm.Header.Set("Content-Type", "application/json")
	reqConfirm.Header.Set("X-Dashboard-Request", "1")
	wConfirm := httptest.NewRecorder()
	srv.ServeHTTP(wConfirm, reqConfirm)
	if wConfirm.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset confirm, got %d", wConfirm.Code)
	}
	var resConfirm map[string]any
	_ = json.Unmarshal(wConfirm.Body.Bytes(), &resConfirm)
	if resConfirm["status"] != "success" {
		t.Fatalf("expected status success, got: %+v", resConfirm)
	}
}

func TestAuditReset(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	// 1. Populate some records
	_, _ = auditSvc.RecordEvent("gdrive", audit.ActionSyncExecuted, "SYSTEM", map[string]any{"ok": true})
	_, _ = auditSvc.RecordEvent("gdrive", audit.ActionConflictResolved, "USER", map[string]any{"file": "test.txt"})

	// Verify count is 2
	_, totalBefore, err := auditSvc.Query(audit.Filter{})
	if err != nil || totalBefore != 2 {
		t.Fatalf("expected 2 records before reset, got %d (err: %v)", totalBefore, err)
	}

	// 2. Call POST /api/audit/reset (Step 1: requires confirmation)
	req := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	req.Header.Set("X-Dashboard-Request", "1")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d (%s)", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse json response: %v", err)
	}
	if resp["status"] != "confirmation_required" || resp["ticket_id"] == nil {
		t.Fatalf("expected confirmation_required with ticket_id, got: %+v", resp)
	}

	// Step 2: Confirm with ticket
	ticketID := resp["ticket_id"].(string)
	confirmPayload, _ := json.Marshal(map[string]any{
		"confirmation_token": ticketID,
	})
	reqConfirm := httptest.NewRequest(http.MethodPost, "/api/audit/reset", bytes.NewReader(confirmPayload))
	reqConfirm.Header.Set("Content-Type", "application/json")
	reqConfirm.Header.Set("X-Dashboard-Request", "1")
	wConfirm := httptest.NewRecorder()
	srv.ServeHTTP(wConfirm, reqConfirm)

	if wConfirm.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset confirm, got %d (%s)", wConfirm.Code, wConfirm.Body.String())
	}

	var respConfirm map[string]any
	if err := json.Unmarshal(wConfirm.Body.Bytes(), &respConfirm); err != nil {
		t.Fatalf("failed to parse json response: %v", err)
	}
	if respConfirm["status"] != "success" {
		t.Fatalf("expected success, got: %+v", respConfirm)
	}
	backupName, ok := respConfirm["backup"].(string)
	if !ok || backupName == "" {
		t.Fatalf("expected non-empty backup filename, got: %v", respConfirm["backup"])
	}

	// Verify backup file exists
	backupPath := filepath.Join(filepath.Dir(auditSvc.DBPath), backupName)
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("expected backup file to exist at %s: %v", backupPath, err)
	}

	// Verify reset DB has 1 Genesis checkpoint event
	records, totalAfter, err := auditSvc.Query(audit.Filter{})
	if err != nil || totalAfter != 1 {
		t.Fatalf("expected 1 record after reset, got %d (err: %v)", totalAfter, err)
	}
	if records[0].Action != audit.ActionGenesisCheckpoint {
		t.Fatalf("expected GENESIS_CHECKPOINT record, got: %s", records[0].Action)
	}

	// Verify cryptographic continuity of fresh ledger
	ver, err := auditSvc.Verify()
	if err != nil || !ver.Valid {
		t.Fatalf("expected valid ledger after reset, valid: %v, err: %v", ver.Valid, err)
	}

	// 3. Test reset when audit service is nil
	srv.AuditService = nil
	reqNil := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	reqNil.Header.Set("X-Dashboard-Request", "1")
	wNil := httptest.NewRecorder()
	srv.ServeHTTP(wNil, reqNil)
	if wNil.Code != http.StatusOK {
		t.Fatalf("expected 200 for missing audit service, got: %d", wNil.Code)
	}
	var nilResp map[string]any
	_ = json.Unmarshal(wNil.Body.Bytes(), &nilResp)
	if nilResp["status"] != "error" {
		t.Fatalf("expected error status, got: %+v", nilResp)
	}
}

func TestHandleRemoteDedupe_PairedDedupeAndDryRunNoiseSuppression(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "docs")
	_ = os.MkdirAll(subDir, 0755)

	pStore, err := profiles.NewStore(filepath.Join(tmpDir, "profiles.json"), filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	_ = pStore.Save(&profiles.Profile{
		ID:        "prof_paired",
		Name:      "Paired Profile",
		Remote:    "gdrive",
		LocalPath: tmpDir,
	}, "init paired profile")
	srv.ProfileService = profiles.NewService(pStore, nil, nil)

	// 1. Dry run with dedupe_both
	payloadDry, _ := json.Marshal(models.DedupeRequest{
		Remote:     "gdrive",
		Path:       "docs",
		Mode:       "list",
		ByHash:     true,
		DedupeBoth: true,
		ProfileID:  "prof_paired",
	})
	reqDry := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payloadDry)))
	reqDry.Header.Set("X-Dashboard-Request", "1")
	wDry := httptest.NewRecorder()
	srv.ServeHTTP(wDry, reqDry)

	if wDry.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d (%s)", wDry.Code, wDry.Body.String())
	}
	var respDry models.DedupeResponse
	if err := json.Unmarshal(wDry.Body.Bytes(), &respDry); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}
	if respDry.Status != "success" || respDry.LocalPath != subDir || respDry.LocalOutput == "" {
		t.Fatalf("expected paired dedupe response, got: %+v", respDry)
	}

	records, total, err := auditSvc.Query(audit.Filter{Action: audit.ActionDedupeExecuted})
	if err != nil || total != 0 || len(records) != 0 {
		t.Fatalf("expected 0 DEDUPE_EXECUTED records for dry-run, got total=%d", total)
	}

	// 2. Simulated mutation with dedupe_both via two-step confirmation
	payloadMut, _ := json.Marshal(models.DedupeRequest{
		Remote:     "gdrive",
		Path:       "docs",
		Mode:       "oldest",
		ByHash:     true,
		DedupeBoth: true,
		ProfileID:  "prof_paired",
	})
	reqMut := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payloadMut)))
	reqMut.Header.Set("X-Dashboard-Request", "1")
	wMut := httptest.NewRecorder()
	srv.ServeHTTP(wMut, reqMut)

	if wMut.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d (%s)", wMut.Code, wMut.Body.String())
	}
	var respInit models.DedupeResponse
	if err := json.Unmarshal(wMut.Body.Bytes(), &respInit); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}
	if respInit.Status != "confirmation_required" || respInit.TicketID == "" {
		t.Fatalf("expected confirmation_required with ticket_id, got: %+v", respInit)
	}

	payloadMutConfirm, _ := json.Marshal(models.DedupeRequest{
		Remote:            "gdrive",
		Path:              "docs",
		Mode:              "oldest",
		ByHash:            true,
		DedupeBoth:        true,
		ProfileID:         "prof_paired",
		ConfirmationToken: respInit.TicketID,
	})
	reqMutConfirm := httptest.NewRequest(http.MethodPost, "/api/remotes/dedupe", strings.NewReader(string(payloadMutConfirm)))
	reqMutConfirm.Header.Set("X-Dashboard-Request", "1")
	wMutConfirm := httptest.NewRecorder()
	srv.ServeHTTP(wMutConfirm, reqMutConfirm)

	if wMutConfirm.Code != http.StatusOK {
		t.Fatalf("expected 200, got: %d (%s)", wMutConfirm.Code, wMutConfirm.Body.String())
	}
	var respMut models.DedupeResponse
	if err := json.Unmarshal(wMutConfirm.Body.Bytes(), &respMut); err != nil {
		t.Fatalf("failed to parse json: %v", err)
	}
	if respMut.Status != "success" || respMut.Deleted < 2 {
		t.Fatalf("expected successful mutation response with deletions, got: %+v", respMut)
	}

	recordsMut, totalMut, err := auditSvc.Query(audit.Filter{Action: audit.ActionDedupeExecuted})
	if err != nil || totalMut != 1 || len(recordsMut) != 1 {
		t.Fatalf("expected 1 DEDUPE_EXECUTED record, got %d", totalMut)
	}
	if !strings.Contains(string(recordsMut[0].Details), `"dedupe_both":true`) {
		t.Errorf("expected dedupe_both in audit details, got: %s", string(recordsMut[0].Details))
	}
}

func TestAuditHandlers_PageOverflowAndResetActor(t *testing.T) {
	srv, auditSvc := setupTestServerWithAudit(t)
	defer auditSvc.Close()

	// 1. Extreme page value should be capped without overflow or panic
	req := httptest.NewRequest(http.MethodGet, "/api/audit/records?page=9223372036854775807&limit=100", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for capped page, got %d", rec.Code)
	}

	var resp struct {
		Page  int `json:"page"`
		Limit int `json:"limit"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Page > 1_000_000 {
		t.Fatalf("expected page to be capped to <= 1000000, got %d", resp.Page)
	}

	// 2. Extreme offset should be capped without overflow
	reqOffset := httptest.NewRequest(http.MethodGet, "/api/audit/records?offset=9223372036854775807&limit=50", nil)
	recOffset := httptest.NewRecorder()
	srv.ServeHTTP(recOffset, reqOffset)
	if recOffset.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for capped offset, got %d", recOffset.Code)
	}

	// 3. POST /api/audit/reset from a trusted proxy with X-Forwarded-User records real actor (Step 1: requires confirmation)
	srv.Config.TrustedProxies = []string{"192.0.2.1"}
	resetReq := httptest.NewRequest(http.MethodPost, "/api/audit/reset", nil)
	resetReq.RemoteAddr = "192.0.2.1:12345"
	resetReq.Header.Set("X-Dashboard-Request", "1")
	resetReq.Header.Set("X-Forwarded-User", "ops-lead@enterprise.com")
	resetRec := httptest.NewRecorder()
	srv.ServeHTTP(resetRec, resetReq)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for reset init, got %d: %s", resetRec.Code, resetRec.Body.String())
	}

	var resetInit map[string]any
	if err := json.Unmarshal(resetRec.Body.Bytes(), &resetInit); err != nil {
		t.Fatalf("failed to decode reset init response: %v", err)
	}
	if resetInit["status"] != "confirmation_required" || resetInit["ticket_id"] == nil {
		t.Fatalf("expected confirmation_required with ticket_id, got: %+v", resetInit)
	}

	// Step 2: Confirm reset with ticket
	ticketID := resetInit["ticket_id"].(string)
	confirmPayload, _ := json.Marshal(map[string]any{
		"confirmation_token": ticketID,
	})
	resetConfirmReq := httptest.NewRequest(http.MethodPost, "/api/audit/reset", bytes.NewReader(confirmPayload))
	resetConfirmReq.RemoteAddr = "192.0.2.1:12345"
	resetConfirmReq.Header.Set("Content-Type", "application/json")
	resetConfirmReq.Header.Set("X-Dashboard-Request", "1")
	resetConfirmReq.Header.Set("X-Forwarded-User", "ops-lead@enterprise.com")
	resetConfirmRec := httptest.NewRecorder()
	srv.ServeHTTP(resetConfirmRec, resetConfirmReq)
	if resetConfirmRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for reset confirm, got %d: %s", resetConfirmRec.Code, resetConfirmRec.Body.String())
	}

	// Verify the Genesis checkpoint in the fresh audit DB recorded the actor
	records, _, err := srv.AuditService.Query(audit.Filter{Action: audit.ActionGenesisCheckpoint})
	if err != nil {
		t.Fatalf("failed to query genesis checkpoint: %v", err)
	}
	if len(records) == 0 {
		t.Fatal("expected at least 1 genesis checkpoint record")
	}
	if records[0].Actor != "ops-lead@enterprise.com" {
		t.Fatalf("expected Genesis actor 'ops-lead@enterprise.com', got %q", records[0].Actor)
	}
}
