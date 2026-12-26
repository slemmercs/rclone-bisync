package services

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/logger"
)

func TestAuditService_NilDBGuards(t *testing.T) {
	svc := NewAuditService(nil, nil)
	if _, err := svc.RecordEvent("p1", audit.ActionSyncExecuted, "tester", nil); err == nil {
		t.Fatal("expected error on RecordEvent with nil DB")
	}
	if _, _, err := svc.Query(audit.Filter{}); err == nil {
		t.Fatal("expected error on Query with nil DB")
	}
	res, err := svc.Verify()
	if err != nil || res.Valid || res.Error == "" {
		t.Fatalf("expected invalid Verify result on nil DB, got res=%+v err=%v", res, err)
	}
	if _, _, _, err := svc.Export("jsonl", audit.Filter{}); err == nil {
		t.Fatal("expected error on Export with nil DB")
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("expected nil Close on nil DB, got %v", err)
	}
}

func TestAuditService_RecordExportVerifyReset(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "audit.db")
	db, err := audit.OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "bisync.log")
	l, err := logger.New(logFile, false)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewAuditService(db, l)
	svc.DBPath = dbPath

	// Record event with logger mirroring (item_path, path, object, file branches).
	for _, k := range []string{"item_path", "path", "object", "file"} {
		if _, err := svc.RecordEvent("p1", audit.ActionSyncExecuted, "alice", map[string]any{k: "doc.txt"}); err != nil {
			t.Fatalf("RecordEvent(%s) failed: %v", k, err)
		}
	}

	// Query + Verify valid chain.
	recs, total, err := svc.Query(audit.Filter{Limit: 10})
	if err != nil || total < 4 || len(recs) < 4 {
		t.Fatalf("unexpected query result total=%d len=%d err=%v", total, len(recs), err)
	}
	vRes, err := svc.Verify()
	if err != nil || !vRes.Valid || vRes.TotalRecords < 4 {
		t.Fatalf("expected valid ledger, got %+v err=%v", vRes, err)
	}

	// Export CSV & JSONL.
	csvData, csvMime, csvName, err := svc.Export("csv", audit.Filter{})
	if err != nil || !strings.Contains(csvMime, "text/csv") || csvName != "audit-ledger.csv" || !strings.Contains(string(csvData), "seq_id") {
		t.Fatalf("unexpected CSV export: mime=%q name=%q err=%v", csvMime, csvName, err)
	}
	jsonlData, jsonlMime, jsonlName, err := svc.Export("jsonl", audit.Filter{})
	if err != nil || !strings.Contains(jsonlMime, "ndjson") || jsonlName != "audit-ledger.jsonl" || len(jsonlData) == 0 {
		t.Fatalf("unexpected JSONL export: mime=%q name=%q err=%v", jsonlMime, jsonlName, err)
	}

	// Reset rotates DB and records Genesis checkpoint.
	bakName, err := svc.Reset("admin")
	if err != nil || !strings.HasPrefix(bakName, "audit.db.bak.") {
		t.Fatalf("unexpected Reset result bak=%q err=%v", bakName, err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}
