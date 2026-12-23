package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

func TestOrchestrator_MoveAndMoveFile_DryRunBarrier(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	rc := newFakeRC("exec-mv")
	orch := NewOrchestrator(Config{
		Store:        store,
		RC:           rc,
		PollInterval: 5 * time.Millisecond,
	})

	for _, tc := range []struct {
		name string
		req  models.TransferRequest
	}{
		{
			name: "move",
			req: models.TransferRequest{
				Operation: models.TransferOpMove,
				SrcFs:     "gdrive:inbox",
				DstFs:     "gdrive:archive",
			},
		},
		{
			name: "movefile",
			req: models.TransferRequest{
				Operation: models.TransferOpMoveFile,
				SrcFs:     "gdrive:inbox",
				DstFs:     "gdrive:archive",
				SrcRemote: "report.pdf",
				DstRemote: "2026/report.pdf",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if _, err := orch.Submit(ctx, tc.req); !errors.Is(err, ErrDryRunRequired) {
				t.Fatalf("expected ErrDryRunRequired without token, got %v", err)
			}

			preview, err := orch.DryRun(ctx, tc.req)
			if err != nil {
				t.Fatalf("DryRun failed: %v", err)
			}
			if preview.Token == "" {
				t.Fatalf("expected non-empty dry-run ticket_id")
			}

			// Mismatched destination must fail without consuming token.
			mismatched := tc.req
			mismatched.DstFs = "gdrive:other"
			mismatched.ConfirmToken = preview.Token
			if _, err := orch.Submit(ctx, mismatched); !errors.Is(err, ErrTokenInvalidOrExpired) {
				t.Fatalf("expected ErrTokenInvalidOrExpired on mismatch, got %v", err)
			}

			// Matching request consumes token and launches move.
			tc.req.ConfirmToken = preview.Token
			job, err := orch.Submit(ctx, tc.req)
			if err != nil {
				t.Fatalf("Submit with valid token failed: %v", err)
			}
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				got, err := orch.GetJob(ctx, job.ID)
				if err == nil && got.Status.IsTerminal() {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}

			// Replaying consumed token must fail.
			if _, err := orch.Submit(ctx, tc.req); !errors.Is(err, ErrTokenInvalidOrExpired) {
				t.Fatalf("expected ErrTokenInvalidOrExpired on replay, got %v", err)
			}
		})
	}
}

func TestHTTPTransferRC_MoveEndpoints(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jobid":9,"executeId":"exec-mv"}`))
	}))
	defer srv.Close()

	rc := NewHTTPTransferRC(&client.RcloneClient{APIURL: srv.URL})

	if _, err := rc.StartAsync(context.Background(), models.TransferOpMove, models.TransferRequest{
		SrcFs: "a:", DstFs: "b:", ExcludeRules: []string{"*.tmp"},
	}, "transfer/mv1", true); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/sync/move" {
		t.Fatalf("expected /sync/move, got %s", gotPath)
	}
	if gotBody["_async"] != true || gotBody["_group"] != "transfer/mv1" {
		t.Fatalf("unexpected async/group payload: %+v", gotBody)
	}
	cfg, _ := gotBody["_config"].(map[string]any)
	if cfg["DryRun"] != true {
		t.Fatalf("expected _config.DryRun=true, got %+v", gotBody)
	}

	if _, err := rc.StartAsync(context.Background(), models.TransferOpMoveFile, models.TransferRequest{
		SrcFs: "a:", DstFs: "b:", SrcRemote: "old.txt", DstRemote: "new.txt",
	}, "transfer/mv2", false); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/operations/movefile" {
		t.Fatalf("expected /operations/movefile, got %s", gotPath)
	}
	if gotBody["srcRemote"] != "old.txt" || gotBody["dstRemote"] != "new.txt" {
		t.Fatalf("expected srcRemote/dstRemote on movefile, got %+v", gotBody)
	}
}
