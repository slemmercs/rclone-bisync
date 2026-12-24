package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestHTTPTransferRC_ListJobs_AndErrors(t *testing.T) {
	var lastAuth string
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		switch mode {
		case "ok":
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(RCJobList{
				ExecuteID:   "exec-42",
				JobIDs:      []int{1, 2},
				RunningIDs:  []int{2},
				FinishedIDs: []int{1},
			})
		case "http_err_json":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"daemon overloaded"}`))
		case "http_err_text":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream down"))
		case "http_err_empty":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "bad_json":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{not-json"))
		}
	}))
	defer srv.Close()

	rc := NewHTTPTransferRC(client.NewRcloneClient(srv.URL, "u", "p"))
	ctx := context.Background()

	list, err := rc.ListJobs(ctx)
	if err != nil {
		t.Fatalf("ListJobs ok: %v", err)
	}
	if list.ExecuteID != "exec-42" || len(list.JobIDs) != 2 || len(list.RunningIDs) != 1 || len(list.FinishedIDs) != 1 {
		t.Fatalf("unexpected ListJobs result: %+v", list)
	}
	if !strings.HasPrefix(lastAuth, "Basic ") {
		t.Fatalf("expected Basic auth header, got %q", lastAuth)
	}

	mode = "http_err_json"
	if _, err := rc.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "HTTP 500: daemon overloaded") {
		t.Fatalf("expected JSON error message, got %v", err)
	}
	mode = "http_err_text"
	if _, err := rc.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "HTTP 502: upstream down") {
		t.Fatalf("expected plain text error message, got %v", err)
	}
	mode = "http_err_empty"
	if _, err := rc.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("expected status-only error message, got %v", err)
	}
	mode = "bad_json"
	if _, err := rc.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "decode job/list response") {
		t.Fatalf("expected decode error, got %v", err)
	}
}

func TestExtractRCErrorMessage(t *testing.T) {
	if got := extractRCErrorMessage(500, []byte(`{"error":"boom"}`)); got != "HTTP 500: boom" {
		t.Fatalf("unexpected JSON message: %q", got)
	}
	if got := extractRCErrorMessage(502, []byte("  gateway error \n")); got != "HTTP 502: gateway error" {
		t.Fatalf("unexpected text message: %q", got)
	}
	if got := extractRCErrorMessage(503, []byte("   ")); got != "HTTP 503" {
		t.Fatalf("unexpected empty message: %q", got)
	}
}

func TestHTTPTransferRC_ErrorBranchesAndAuth(t *testing.T) {
	ctx := context.Background()

	unconfigured := NewHTTPTransferRC(nil)
	if _, err := unconfigured.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("expected not configured error, got %v", err)
	}
	if _, err := unconfigured.StartAsync(ctx, models.TransferOperation("bogus"), models.TransferRequest{}, "g", false); err == nil {
		t.Fatal("expected unsupported transfer operation error")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sync/copy":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"copy boom"}`))
		case "/sync/sync":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{bad"))
		case "/job/status":
			var body map[string]int
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body["jobid"] {
			case 404:
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"job not found"}`))
			case 500:
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"internal boom"}`))
			default:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("{bad"))
			}
		case "/job/stop":
			var body map[string]int
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["jobid"] == 404 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"job not found"}`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"stop boom"}`))
		case "/core/stats":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["group"] == "err" {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"stats boom"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{bad"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rc := NewHTTPTransferRC(client.NewRcloneClient(srv.URL, "", ""))

	if _, err := rc.StartAsync(ctx, models.TransferOpCopy, models.TransferRequest{SrcFs: "a:", DstFs: "b:"}, "g", false); err == nil || !strings.Contains(err.Error(), "copy boom") {
		t.Fatalf("expected StartAsync HTTP error, got %v", err)
	}
	if _, err := rc.StartAsync(ctx, models.TransferOpSync, models.TransferRequest{SrcFs: "a:", DstFs: "b:"}, "g", true); err == nil || !strings.Contains(err.Error(), "decode sync/sync response") {
		t.Fatalf("expected StartAsync decode error, got %v", err)
	}

	if _, err := rc.GetJobStatus(ctx, 404); !errors.Is(err, ErrRCJobNotFound) {
		t.Fatalf("expected ErrRCJobNotFound, got %v", err)
	}
	if _, err := rc.GetJobStatus(ctx, 500); err == nil || !strings.Contains(err.Error(), "internal boom") {
		t.Fatalf("expected GetJobStatus HTTP error, got %v", err)
	}
	if _, err := rc.GetJobStatus(ctx, 999); err == nil || !strings.Contains(err.Error(), "decode job/status response") {
		t.Fatalf("expected GetJobStatus decode error, got %v", err)
	}

	if err := rc.StopJob(ctx, 404); err != nil {
		t.Fatalf("expected StopJob job-not-found to be ignored, got %v", err)
	}
	if err := rc.StopJob(ctx, 500); err == nil || !strings.Contains(err.Error(), "stop boom") {
		t.Fatalf("expected StopJob HTTP error, got %v", err)
	}

	if _, err := rc.GetGroupStats(ctx, "err"); err == nil || !strings.Contains(err.Error(), "stats boom") {
		t.Fatalf("expected GetGroupStats HTTP error, got %v", err)
	}
	if _, err := rc.GetGroupStats(ctx, "bad"); err == nil || !strings.Contains(err.Error(), "decode core/stats response") {
		t.Fatalf("expected GetGroupStats decode error, got %v", err)
	}
}

func TestOrchestrator_PruneTerminal(t *testing.T) {
	rc := newFakeRC("exec-prune")
	orch, store, _ := setupOrchestrator(t, rc, nil)
	ctx := context.Background()

	oldTime := time.Now().UTC().Add(-48 * time.Hour)
	oldJob := &models.TransferJob{
		ID: "tx-old-done", Operation: models.TransferOpCopy, SrcFs: "a:", DstFs: "b:",
		Status: models.TransferStatusSucceeded, CreatedAt: oldTime, UpdatedAt: oldTime, CompletedAt: &oldTime,
	}
	recentTime := time.Now().UTC()
	recentJob := &models.TransferJob{
		ID: "tx-recent-done", Operation: models.TransferOpCopy, SrcFs: "a:", DstFs: "b:",
		Status: models.TransferStatusSucceeded, CreatedAt: recentTime, UpdatedAt: recentTime, CompletedAt: &recentTime,
	}
	if err := store.CreateJob(ctx, oldJob); err != nil {
		t.Fatalf("CreateJob old: %v", err)
	}
	if err := store.CreateJob(ctx, recentJob); err != nil {
		t.Fatalf("CreateJob recent: %v", err)
	}

	orch.jobRetention = 24 * time.Hour
	pruned, err := orch.PruneTerminal(ctx)
	if err != nil {
		t.Fatalf("PruneTerminal: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned job, got %d", pruned)
	}
	if _, err := orch.GetJob(ctx, oldJob.ID); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected old job pruned, got %v", err)
	}
	if _, err := orch.GetJob(ctx, recentJob.ID); err != nil {
		t.Fatalf("expected recent job retained, got %v", err)
	}
}
