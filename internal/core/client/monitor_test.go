package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMonitorJobSuccess(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/status" {
			c := atomic.AddInt32(&calls, 1)
			if c < 2 {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"finished": false,
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"finished": true,
					"success":  true,
					"output": map[string]interface{}{
						"transfers": 3,
					},
				})
			}
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 123, 10*time.Millisecond, 20*time.Millisecond, 1.5, 3, 5*time.Second)
	if !res.Success {
		t.Fatalf("expected job success, got error: %s", res.ErrorMessage)
	}
	if res.FilesSynced != 3 {
		t.Fatalf("expected 3 files synced, got %d", res.FilesSynced)
	}
}

func TestMonitorJobFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/status" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished": true,
				"success":  false,
				"error":    "too many deletes",
			})
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 123, 10*time.Millisecond, 20*time.Millisecond, 1.5, 3, 5*time.Second)
	if res.Success {
		t.Fatal("expected job failure")
	}
	if res.ErrorMessage != "too many deletes" {
		t.Fatalf("expected 'too many deletes' error message, got %s", res.ErrorMessage)
	}
}

func TestMonitorJobConsecutiveErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 123, 5*time.Millisecond, 10*time.Millisecond, 1.5, 2, 2*time.Second)
	if res.Success {
		t.Fatal("expected failure on consecutive errors")
	}
	if res.ErrorType != "MONITOR_ERROR" {
		t.Fatalf("expected MONITOR_ERROR, got: %s", res.ErrorType)
	}
}

func TestMonitorJob_GroupStatsTransfers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished": true,
				"success":  true,
				"group":    "bisync-group-123",
				"output": map[string]interface{}{
					"workDir": "/tmp/work",
				},
			})
		case "/core/stats":
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["group"] == "bisync-group-123" {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"transfers": 2,
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"transfers": 0,
				})
			}
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 123, 5*time.Millisecond, 10*time.Millisecond, 1.5, 3, 2*time.Second)
	if !res.Success {
		t.Fatalf("expected job success, got error: %s", res.ErrorMessage)
	}
	if res.FilesSynced != 2 {
		t.Fatalf("expected 2 files synced from /core/stats group, got %d", res.FilesSynced)
	}
}

func TestMonitorJob_OutputTextFallbackTransfers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished": true,
				"success":  true,
				"output": map[string]interface{}{
					"output": `{"level":"info","msg":"Copied (new)","object":"file1.txt"}
{"level":"info","msg":"Copied (replaced)","object":"file2.txt"}
Copied (new) file3.txt
Bisync successful`,
				},
			})
		case "/core/stats":
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 123, 5*time.Millisecond, 10*time.Millisecond, 1.5, 3, 2*time.Second)
	if !res.Success {
		t.Fatalf("expected job success, got error: %s", res.ErrorMessage)
	}
	if res.FilesSynced != 3 {
		t.Fatalf("expected 3 files synced from output text fallback, got %d", res.FilesSynced)
	}
}

func TestExtractTransferredFiles_JSONAndText(t *testing.T) {
	rawOutput := `{"level":"info","msg":"Copied (new)","object":"subfolder/nested.txt","time":"2026-11-13T10:00:00Z"}
{"level":"info","msg":"Copied (replaced)","object":"notes.txt"}
{"level":"notice","msg":"Deleted","object":"old.txt"}
2026/11/13 10:00:01 INFO  : drive{abc}:remote_file.pdf: Copied (new)
2026/11/13 10:00:02 NOTICE: - old_backup.tar.gz: File was deleted
INFO  : moved_file.txt: Moved
Invalid line without file ops
{"level":"info","msg":"Duplicate ignored: duplicate.txt"}`

	ops := ExtractTransferredFiles(rawOutput, 50)
	if len(ops) != 6 {
		t.Fatalf("expected 6 file operations, got %d: %+v", len(ops), ops)
	}

	expected := []struct {
		path   string
		action string
	}{
		{"subfolder/nested.txt", "COPIED"},
		{"notes.txt", "REPLACED"},
		{"old.txt", "DELETED"},
		{"remote_file.pdf", "COPIED"},
		{"old_backup.tar.gz", "DELETED"},
		{"moved_file.txt", "MOVED"},
	}

	for i, exp := range expected {
		if ops[i].Path != exp.path {
			t.Errorf("[%d] expected path %q, got %q", i, exp.path, ops[i].Path)
		}
		if ops[i].Action != exp.action {
			t.Errorf("[%d] expected action %q, got %q", i, exp.action, ops[i].Action)
		}
	}
}

func TestExtractTransferredFiles_CapAndDedupe(t *testing.T) {
	rawOutput := `{"level":"info","msg":"Copied (new)","object":"file1.txt"}
{"level":"info","msg":"Copied (new)","object":"file1.txt"}
{"level":"info","msg":"Copied (new)","object":"file2.txt"}
{"level":"info","msg":"Copied (new)","object":"file3.txt"}`

	// Test dedupe
	ops := ExtractTransferredFiles(rawOutput, 50)
	if len(ops) != 3 {
		t.Fatalf("expected 3 deduplicated operations, got %d", len(ops))
	}

	// Test cap at 2
	capped := ExtractTransferredFiles(rawOutput, 2)
	if len(capped) != 2 {
		t.Fatalf("expected 2 capped operations, got %d", len(capped))
	}
	if capped[0].Path != "file1.txt" || capped[1].Path != "file2.txt" {
		t.Errorf("unexpected capped items: %+v", capped)
	}
}

func TestMonitorJob_PopulatesTransferredFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/job/status" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished": true,
				"success":  true,
				"output": map[string]interface{}{
					"output": `{"level":"info","msg":"Copied (new)","object":"synced/item.txt"}`,
				},
			})
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")
	res := c.MonitorJob(context.Background(), 999, 5*time.Millisecond, 10*time.Millisecond, 1.5, 3, 2*time.Second)
	if !res.Success {
		t.Fatalf("expected job success, got error: %s", res.ErrorMessage)
	}
	if len(res.TransferredFiles) != 1 {
		t.Fatalf("expected 1 transferred file, got %d", len(res.TransferredFiles))
	}
	if res.TransferredFiles[0].Path != "synced/item.txt" || res.TransferredFiles[0].Action != "COPIED" {
		t.Errorf("unexpected transferred file: %+v", res.TransferredFiles[0])
	}
}

func TestMonitorJob_PropagatesAttributionMetadata(t *testing.T) {
	// Arrange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/job/status":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"finished":  true,
				"success":   false,
				"executeId": "exec-attr-42",
				"error":     "Bisync aborted. Must run --resync (token=mysecretvalue123)",
			})
		case "/core/version":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"version": "v1.69.2",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewRcloneClient(srv.URL, "", "")

	// Act
	res := c.MonitorJob(context.Background(), 42, 5*time.Millisecond, 10*time.Millisecond, 1.5, 3, 2*time.Second)

	// Assert
	if res.Success {
		t.Fatal("expected failure")
	}
	if res.RCExecuteID != "exec-attr-42" {
		t.Errorf("expected RCExecuteID exec-attr-42, got %q", res.RCExecuteID)
	}
	if res.ErrorSource != "rclone" {
		t.Errorf("expected ErrorSource rclone, got %q", res.ErrorSource)
	}
	if res.RcloneVersion != "v1.69.2" {
		t.Errorf("expected RcloneVersion v1.69.2, got %q", res.RcloneVersion)
	}
	if res.ErrorRaw == "" || strings.Contains(res.ErrorRaw, "mysecretvalue123") {
		t.Errorf("expected non-empty redacted ErrorRaw, got %q", res.ErrorRaw)
	}
}

func TestQueryGroupTransfers(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&req)
		group, _ := req["group"].(string)
		w.Header().Set("Content-Type", "application/json")
		switch group {
		case "group-transfers":
			_, _ = w.Write([]byte(`{"transfers": 15}`))
		case "group-total":
			_, _ = w.Write([]byte(`{"totalTransfers": 22}`))
		case "group-empty":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.Error(w, "error", http.StatusBadRequest)
		}
	}))
	defer ts.Close()

	c := NewRcloneClient(ts.URL, "", "")
	ctx := context.Background()

	if n := c.queryGroupTransfers(ctx, "group-transfers"); n != 15 {
		t.Errorf("expected 15, got %d", n)
	}
	if n := c.queryGroupTransfers(ctx, "group-total"); n != 22 {
		t.Errorf("expected 22, got %d", n)
	}
	if n := c.queryGroupTransfers(ctx, "group-empty"); n != 0 {
		t.Errorf("expected 0, got %d", n)
	}
	if n := c.queryGroupTransfers(ctx, "group-error"); n != 0 {
		t.Errorf("expected 0 on error, got %d", n)
	}
}
