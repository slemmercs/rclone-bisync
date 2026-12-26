package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/models"
	"github.com/slemmercs/rclone-bisync/internal/transfer"
)

type stubTransferRC struct{}

func (s *stubTransferRC) StartAsync(_ context.Context, _ models.TransferOperation, _ models.TransferRequest, _ string, _ bool) (transfer.RCStartResult, error) {
	return transfer.RCStartResult{JobID: 1, ExecuteID: "exec-http"}, nil
}

func (s *stubTransferRC) GetJobStatus(_ context.Context, _ int) (transfer.RCJobStatus, error) {
	return transfer.RCJobStatus{ID: 1, ExecuteID: "exec-http", Finished: true, Success: true}, nil
}

func (s *stubTransferRC) ListJobs(_ context.Context) (transfer.RCJobList, error) {
	return transfer.RCJobList{ExecuteID: "exec-http", JobIDs: []int{1}}, nil
}

func (s *stubTransferRC) StopJob(_ context.Context, _ int) error { return nil }

func (s *stubTransferRC) GetGroupStats(_ context.Context, _ string) (models.TransferJobStats, error) {
	return models.TransferJobStats{Bytes: 100, TotalBytes: 100, Transfers: 1, TotalTransfers: 1, Deletes: 2}, nil
}

func TestTransferHandlers_EndToEnd(t *testing.T) {
	store, err := transfer.OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(&config.Config{}, nil, nil)
	srv.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
		Store:        store,
		RC:           &stubTransferRC{},
		PollInterval: 5 * time.Millisecond,
	})

	// 1. Sync without dry-run token -> 428 Precondition Required.
	body, _ := json.Marshal(models.TransferRequest{Operation: models.TransferOpSync, SrcFs: "a:", DstFs: "b:"})
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/transfers", bytes.NewReader(body)))
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 without token, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Dry-run preview -> 200 with token.
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/transfers/dry-run", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("dry-run expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var preview models.TransferDryRunPreview
	if err := json.NewDecoder(rec.Body).Decode(&preview); err != nil || preview.Token == "" {
		t.Fatalf("invalid preview response: %+v err=%v", preview, err)
	}

	// 3. Submit sync with valid token -> 202 Accepted.
	body, _ = json.Marshal(models.TransferRequest{Operation: models.TransferOpSync, SrcFs: "a:", DstFs: "b:", ConfirmToken: preview.Token})
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/transfers", bytes.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create transfer expected 202, got %d (%s)", rec.Code, rec.Body.String())
	}
	var created models.TransferJob
	_ = json.NewDecoder(rec.Body).Decode(&created)

	// 4. List & Get & Cancel.
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transfers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list expected 200, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transfers/"+created.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get expected 200, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/transfers/"+created.ID+"/cancel", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel expected 200, got %d", rec.Code)
	}

	// 5. Unknown job -> 404.
	rec = httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transfers/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestTransferHandlers_LimitQueryValidation(t *testing.T) {
	store, err := transfer.OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(&config.Config{}, nil, nil)
	srv.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
		Store:        store,
		RC:           &stubTransferRC{},
		PollInterval: 5 * time.Millisecond,
	})

	for _, bad := range []string{"abc", "0", "-5"} {
		rec := httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transfers?limit="+bad, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s expected 400 Bad Request, got %d (%s)", bad, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transfers?limit=999", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("limit=999 expected 200 OK (clamped to 500), got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestTransferHandlers_OverridesUntrustedActor(t *testing.T) {
	store, err := transfer.OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(&config.Config{}, nil, nil)
	srv.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
		Store:        store,
		RC:           &stubTransferRC{},
		PollInterval: 5 * time.Millisecond,
	})

	body, _ := json.Marshal(models.TransferRequest{
		Operation: models.TransferOpCopy,
		SrcFs:     "a:",
		DstFs:     "b:",
		Actor:     "spoofed-admin",
	})
	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/transfers", bytes.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d (%s)", rec.Code, rec.Body.String())
	}
	var job models.TransferJob
	if err := json.NewDecoder(rec.Body).Decode(&job); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if job.Actor != "dashboard-api" {
		t.Fatalf("expected server-derived actor 'dashboard-api', got %q", job.Actor)
	}
}

func TestTransferHandlers_RejectUnknownFieldsAndTrailingTokens(t *testing.T) {
	store, err := transfer.OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(&config.Config{}, nil, nil)
	srv.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
		Store:        store,
		RC:           &stubTransferRC{},
		PollInterval: 5 * time.Millisecond,
	})

	cases := []string{
		`{"operation":"copy","src_fs":"a:","dst_fs":"b:","confirm_token":"oops"}`,
		`{"operation":"copy","src_fs":"a:","dst_fs":"b:"} {"extra":true}`,
	}
	for _, endpoint := range []string{"/api/transfers/dry-run", "/api/transfers"} {
		for _, payload := range cases {
			rec := httptest.NewRecorder()
			srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, endpoint, bytes.NewBufferString(payload)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("POST %s with %s: expected 400, got %d (%s)", endpoint, payload, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestTransferHandlers_UnavailableAndNotFound(t *testing.T) {
	// 503 when TransferOrchestrator is nil
	srvNil := NewServer(&config.Config{}, nil, nil)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/transfers/missing"},
		{http.MethodPost, "/api/transfers/missing/cancel"},
	} {
		rec := httptest.NewRecorder()
		srvNil.Mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s with nil orchestrator: expected 503, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// 404 when job does not exist
	store, err := transfer.OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(&config.Config{}, nil, nil)
	srv.TransferOrchestrator = transfer.NewOrchestrator(transfer.Config{
		Store:        store,
		RC:           &stubTransferRC{},
		PollInterval: 5 * time.Millisecond,
	})
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/transfers/does-not-exist"},
		{http.MethodPost, "/api/transfers/does-not-exist/cancel"},
	} {
		rec := httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s for missing job: expected 404, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}
