package transfer

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestValidateRequest_RejectsEmptyAndControlExcludeRules(t *testing.T) {
	cases := []struct {
		name string
		rule string
	}{
		{"empty", ""},
		{"whitespace", "   "},
		{"newline", "*.tmp\n"},
		{"carriage_return", "a\rb"},
		{"nul", "a\x00b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := models.TransferRequest{
				Operation:    models.TransferOpCopy,
				SrcFs:        "src:",
				DstFs:        "dst:",
				ExcludeRules: []string{tc.rule},
			}
			if err := ValidateRequest(req); err == nil {
				t.Fatalf("expected ValidateRequest to reject rule %q, got nil", tc.rule)
			}
		})
	}
}

func TestRequestFingerprint_NormalizesRemotePathsAndExcludes(t *testing.T) {
	r1 := models.TransferRequest{
		Operation:    models.TransferOpMoveFile,
		SrcFs:        "gdrive:in",
		DstFs:        "gdrive:out",
		SrcRemote:    "  file.txt  ",
		DstRemote:    "dest.txt",
		ExcludeRules: []string{"*.tmp", " *.log "},
	}
	r2 := models.TransferRequest{
		Operation:    models.TransferOpMoveFile,
		SrcFs:        "gdrive:in",
		DstFs:        "gdrive:out",
		SrcRemote:    "file.txt",
		DstRemote:    "  dest.txt",
		ExcludeRules: []string{"*.log", "*.tmp"},
	}
	r3 := r2
	r3.DstRemote = "other.txt"

	if RequestFingerprint(r1) != RequestFingerprint(r2) {
		t.Fatal("expected identical fingerprints after trimming remote paths and sorting excludes")
	}
	if RequestFingerprint(r1) == RequestFingerprint(r3) {
		t.Fatal("expected distinct fingerprints for different dst_remote values")
	}
}

func TestIsJobNotFoundBody_ExactJSONMatch(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"404 exact", http.StatusNotFound, `{"error":"job not found"}`, true},
		{"500 case-insensitive", http.StatusInternalServerError, `{"error":"  Job Not Found  "}`, true},
		{"404 substring mismatch", http.StatusNotFound, `{"error":"job not found in cache"}`, false},
		{"404 plain html", http.StatusNotFound, `<html>404 not found</html>`, false},
		{"500 unrelated error", http.StatusInternalServerError, `{"error":"internal failure"}`, false},
		{"400 wrong status", http.StatusBadRequest, `{"error":"job not found"}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isJobNotFoundBody(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("isJobNotFoundBody(%d, %q) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
		})
	}
}

type orphanDryRunRC struct {
	stopped atomic.Int32
}

func (o *orphanDryRunRC) StartAsync(_ context.Context, _ models.TransferOperation, _ models.TransferRequest, _ string, _ bool) (RCStartResult, error) {
	return RCStartResult{JobID: 77, ExecuteID: "exec-orphan"}, nil
}

func (o *orphanDryRunRC) GetJobStatus(_ context.Context, _ int) (RCJobStatus, error) {
	return RCJobStatus{ID: 77, ExecuteID: "exec-orphan", Finished: false}, nil
}

func (o *orphanDryRunRC) ListJobs(_ context.Context) (RCJobList, error) {
	return RCJobList{ExecuteID: "exec-orphan", JobIDs: []int{77}}, nil
}

func (o *orphanDryRunRC) StopJob(_ context.Context, jobID int) error {
	if jobID == 77 {
		o.stopped.Add(1)
	}
	return nil
}

func (o *orphanDryRunRC) GetGroupStats(_ context.Context, _ string) (models.TransferJobStats, error) {
	return models.TransferJobStats{}, nil
}

func TestOrchestrator_DryRunStopsOrphanRCJobOnContextCancel(t *testing.T) {
	store := openTestStore(t)
	rc := &orphanDryRunRC{}
	orch := NewOrchestrator(Config{
		Store:        store,
		RC:           rc,
		PollInterval: 5 * time.Millisecond,
	})
	t.Cleanup(func() { orch.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_, err := orch.DryRun(ctx, models.TransferRequest{
		Operation: models.TransferOpSync,
		SrcFs:     "a:",
		DstFs:     "b:",
	})
	if err == nil {
		t.Fatal("expected DryRun error on context cancellation, got nil")
	}
	if rc.stopped.Load() == 0 {
		t.Fatal("expected orphaned RC job 77 to be stopped after DryRun context cancellation")
	}
}
