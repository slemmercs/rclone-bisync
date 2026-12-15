package profiles_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/profiles"
)

func TestResyncGate_DryRunNotGated(t *testing.T) {
	svc := profiles.NewService(nil, nil, nil)
	opts := profiles.SyncOptions{
		Resync: true,
		DryRun: true,
	}

	resp, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if err != nil {
		t.Fatalf("expected nil error for dry-run resync, got %v", err)
	}
	if resp != nil {
		t.Fatalf("expected nil gate response for dry-run resync, got %+v", resp)
	}
	if !opts.DryRun {
		t.Fatal("expected opts.DryRun to remain true")
	}
}

func TestResyncGate_ConfirmResyncBypasses(t *testing.T) {
	svc := profiles.NewService(nil, nil, nil)
	opts := profiles.SyncOptions{
		Resync:        true,
		ConfirmResync: true,
		DryRun:        false,
	}

	resp, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if err != nil {
		t.Fatalf("expected nil error for ConfirmResync, got %v", err)
	}
	if resp != nil {
		t.Fatalf("expected nil response for ConfirmResync, got %+v", resp)
	}
	if opts.DryRun {
		t.Fatal("expected opts.DryRun to remain false when confirmed")
	}
}

func TestResyncGateError_Error(t *testing.T) {
	err := &profiles.ResyncGateError{
		Response: profiles.ResyncGateError{}.Response,
	}
	err.Response.Msg = "resync preview required"
	if err.Error() != "resync preview required" {
		t.Fatalf("unexpected error message: %s", err.Error())
	}
}

func TestResyncGate_UnconfirmedDowngradesToDryRun(t *testing.T) {
	svc := profiles.NewService(nil, nil, nil)
	opts := profiles.SyncOptions{
		Resync: true,
		DryRun: false,
	}

	resp, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if err == nil {
		t.Fatal("expected gate error for unconfirmed live resync")
	}
	var gateErr *profiles.ResyncGateError
	if !errors.As(err, &gateErr) {
		t.Fatalf("expected ResyncGateError, got %T (%v)", err, err)
	}
	if !opts.DryRun {
		t.Fatal("expected opts.DryRun to be downgraded to true")
	}
	if resp == nil || resp.Status != "resync_preview_required" {
		t.Fatalf("expected resync_preview_required response, got %+v", resp)
	}
}

func TestResyncGate_ValidConfirmationToken(t *testing.T) {
	tm := security.NewTicketManager(15 * time.Minute)
	svc := profiles.NewService(nil, nil, nil)
	svc.SetTicketManager(tm)

	ticket, err := svc.IssueResyncToken("test-profile", true)
	if err != nil {
		t.Fatalf("failed to issue resync token: %v", err)
	}

	opts := profiles.SyncOptions{
		Resync:            true,
		DryRun:            false,
		ConfirmationToken: ticket.ID,
	}

	resp, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if err != nil {
		t.Fatalf("expected token validation success, got %v", err)
	}
	if resp != nil {
		t.Fatalf("expected nil response on valid confirmation, got %+v", resp)
	}
	if opts.DryRun {
		t.Fatal("expected opts.DryRun to remain false with valid token")
	}

	// Token was consumed atomically; reuse must fail
	opts2 := profiles.SyncOptions{
		Resync:            true,
		DryRun:            false,
		ConfirmationToken: ticket.ID,
	}
	_, err2 := svc.CheckResyncGate(context.Background(), "test-profile", &opts2)
	if !errors.Is(err2, profiles.ErrInvalidConfirmationToken) {
		t.Fatalf("expected ErrInvalidConfirmationToken on reuse, got %v", err2)
	}
}

func TestResyncGate_InvalidToken(t *testing.T) {
	tm := security.NewTicketManager(15 * time.Minute)
	svc := profiles.NewService(nil, nil, nil)
	svc.SetTicketManager(tm)

	opts := profiles.SyncOptions{
		Resync:            true,
		DryRun:            false,
		ConfirmationToken: "invalid-token-xyz",
	}

	_, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if !errors.Is(err, profiles.ErrInvalidConfirmationToken) {
		t.Fatalf("expected ErrInvalidConfirmationToken, got %v", err)
	}
}

func TestResyncGate_NilTicketAuthorityFailsClosed(t *testing.T) {
	// Service initialized without TicketManager (tickets == nil)
	tmpDir := t.TempDir()
	store, _ := profiles.NewStore(filepath.Join(tmpDir, "p.json"), filepath.Join(tmpDir, "h.json"))
	sched := profiles.NewScheduler(store, nil)
	_ = sched.Start(context.Background())
	defer sched.Stop()

	svc := profiles.NewService(store, nil, sched)

	opts := profiles.SyncOptions{
		Resync:            true,
		DryRun:            false,
		ConfirmationToken: "some-token",
	}

	_, err := svc.CheckResyncGate(context.Background(), "test-profile", &opts)
	if err == nil {
		t.Fatal("expected error when ticket authority is not configured")
	}
	if !errors.Is(err, profiles.ErrInvalidConfirmationToken) {
		t.Fatalf("expected ErrInvalidConfirmationToken wrapped error, got: %v", err)
	}

	// TriggerSyncWithOptions should fail closed and return error directly
	err = svc.TriggerSyncWithOptions(context.Background(), "test-profile", opts)
	if err == nil {
		t.Fatal("expected TriggerSyncWithOptions to fail closed on missing ticket authority")
	}
	if !errors.Is(err, profiles.ErrInvalidConfirmationToken) {
		t.Fatalf("expected ErrInvalidConfirmationToken from TriggerSyncWithOptions, got: %v", err)
	}
}

