package transfer

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "transfers.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestStore_UpdateJob_RejectsTerminalOverwrite(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Now().UTC()

	for _, terminal := range []models.TransferStatus{
		models.TransferStatusSucceeded,
		models.TransferStatusFailed,
		models.TransferStatusCancelled,
	} {
		t.Run(string(terminal), func(t *testing.T) {
			job := &models.TransferJob{
				ID:        "xfer-" + string(terminal),
				Operation: models.TransferOpCopy,
				Status:    terminal,
				SrcFs:     "src:",
				DstFs:     "dst:",
				RCGroup:   "grp-" + string(terminal),
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := store.CreateJob(ctx, job); err != nil {
				t.Fatalf("CreateJob: %v", err)
			}

			job.Status = models.TransferStatusRunning
			job.UpdatedAt = now.Add(time.Second)
			err := store.UpdateJob(ctx, job)
			if !errors.Is(err, ErrJobNotFound) {
				t.Fatalf("UpdateJob on %s expected ErrJobNotFound, got %v", terminal, err)
			}

			got, err := store.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatalf("GetJob: %v", err)
			}
			if got.Status != terminal {
				t.Fatalf("status mutated from %s to %s", terminal, got.Status)
			}
		})
	}
}

func TestStore_ClaimJobForLaunch_RejectsDoubleClaim(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Now().UTC()

	job := &models.TransferJob{
		ID:        "xfer-cas",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusPending,
		SrcFs:     "src:",
		DstFs:     "dst:",
		RCGroup:   "grp-cas",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	claimed, err := store.ClaimJobForLaunch(ctx, job.ID, models.TransferStatusPending, now)
	if err != nil || !claimed {
		t.Fatalf("first ClaimJobForLaunch expected (true, nil), got (%v, %v)", claimed, err)
	}

	claimedAgain, err := store.ClaimJobForLaunch(ctx, job.ID, models.TransferStatusPending, now.Add(time.Second))
	if err != nil || claimedAgain {
		t.Fatalf("second ClaimJobForLaunch expected (false, nil), got (%v, %v)", claimedAgain, err)
	}

	got, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != models.TransferStatusRunning {
		t.Fatalf("expected status running, got %s", got.Status)
	}
}

func TestStoreScan_PropagatesCorruptJSONAndTimestampErrors(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Now().UTC()

	badJSONJob := &models.TransferJob{
		ID:        "xfer-bad-json",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusPending,
		SrcFs:     "src:",
		DstFs:     "dst:",
		RCGroup:   "grp-bad-json",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateJob(ctx, badJSONJob); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE transfer_jobs SET stats_json = ? WHERE id = ?`, "{not-json", badJSONJob.ID); err != nil {
		t.Fatalf("corrupt stats_json: %v", err)
	}
	if _, err := store.GetJob(ctx, badJSONJob.ID); err == nil {
		t.Fatal("expected error decoding corrupt stats_json, got nil")
	}

	badTimeJob := &models.TransferJob{
		ID:        "xfer-bad-time",
		Operation: models.TransferOpCopy,
		Status:    models.TransferStatusPending,
		SrcFs:     "src:",
		DstFs:     "dst:",
		RCGroup:   "grp-bad-time",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateJob(ctx, badTimeJob); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE transfer_jobs SET created_at = ? WHERE id = ?`, "not-a-timestamp", badTimeJob.ID); err != nil {
		t.Fatalf("corrupt created_at: %v", err)
	}
	if _, err := store.GetJob(ctx, badTimeJob.ID); err == nil {
		t.Fatal("expected error parsing invalid created_at timestamp, got nil")
	}

	if _, err := store.db.ExecContext(ctx, `UPDATE transfer_jobs SET created_at = ?, deferral_deadline = ? WHERE id = ?`, now.Format(time.RFC3339Nano), "bad-deadline", badTimeJob.ID); err != nil {
		t.Fatalf("corrupt deferral_deadline: %v", err)
	}
	if _, err := store.GetJob(ctx, badTimeJob.ID); err == nil {
		t.Fatal("expected error parsing invalid deferral_deadline timestamp, got nil")
	}
}
