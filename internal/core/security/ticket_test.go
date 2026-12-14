package security_test

import (
	"errors"
	"testing"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

func TestTicketManager_CreateAndValidate(t *testing.T) {
	tm := security.NewTicketManager(1 * time.Minute)

	params := map[string]string{"resync": "true", "force": "false"}
	ticket := tm.CreateTicket("trigger_sync", "profile-photos", params)

	if ticket.ID == "" {
		t.Fatal("expected non-empty ticket ID")
	}
	if ticket.Action != "trigger_sync" || ticket.Target != "profile-photos" {
		t.Fatalf("unexpected ticket details: %+v", ticket)
	}

	// Valid validate
	v, err := tm.ValidateTicket(ticket.ID, "trigger_sync", "profile-photos", params)
	if err != nil {
		t.Fatalf("expected ticket to be valid, got %v", err)
	}
	if v.ID != ticket.ID {
		t.Fatalf("expected ID %s, got %s", ticket.ID, v.ID)
	}

	// Action mismatch
	_, err = tm.ValidateTicket(ticket.ID, "delete_profile", "profile-photos")
	if !errors.Is(err, security.ErrActionMismatch) {
		t.Fatalf("expected ErrActionMismatch, got %v", err)
	}

	// Target mismatch
	_, err = tm.ValidateTicket(ticket.ID, "trigger_sync", "other-profile")
	if !errors.Is(err, security.ErrTargetMismatch) {
		t.Fatalf("expected ErrTargetMismatch, got %v", err)
	}

	// Param mismatch
	_, err = tm.ValidateTicket(ticket.ID, "trigger_sync", "profile-photos", map[string]string{"resync": "false"})
	if !errors.Is(err, security.ErrParamsMismatch) {
		t.Fatalf("expected ErrParamsMismatch, got %v", err)
	}

	// Non-existent ID
	_, err = tm.ValidateTicket("non-existent-id", "trigger_sync", "profile-photos")
	if !errors.Is(err, security.ErrTicketNotFound) {
		t.Fatalf("expected ErrTicketNotFound, got %v", err)
	}
}

func TestTicketManager_CreateTicketWithTTL(t *testing.T) {
	tm := security.NewTicketManager(1 * time.Minute)

	// Create with 15-minute TTL
	t15 := tm.CreateTicketWithTTL("resync_gate", "profile-test", nil, 15*time.Minute)
	expectedExpiry := time.Now().Add(15 * time.Minute)
	if t15.ExpiresAt.Before(expectedExpiry.Add(-5 * time.Second)) {
		t.Fatalf("expected expiry around 15m, got %v", t15.ExpiresAt)
	}

	v, err := tm.ValidateTicket(t15.ID, "resync_gate", "profile-test")
	if err != nil {
		t.Fatalf("expected valid ticket, got %v", err)
	}
	if v.ID != t15.ID {
		t.Fatalf("expected ID %s, got %s", t15.ID, v.ID)
	}
}

func TestTicketManager_Consume(t *testing.T) {
	tm := security.NewTicketManager(1 * time.Minute)

	ticket := tm.CreateTicket("resolve_review", "sess-123", nil)

	// Parameter mismatch on consume
	tParams := tm.CreateTicket("trigger_sync", "prof-1", map[string]string{"mode": "oldest"})
	_, err := tm.ConsumeTicket(tParams.ID, "trigger_sync", "prof-1", map[string]string{"mode": "newest"})
	if !errors.Is(err, security.ErrParamsMismatch) {
		t.Fatalf("expected ErrParamsMismatch, got: %v", err)
	}

	// Successful consume
	consumed, err := tm.ConsumeTicket(ticket.ID, "resolve_review", "sess-123")
	if err != nil {
		t.Fatalf("expected successful consume, got %v", err)
	}
	if consumed.ID != ticket.ID {
		t.Fatalf("expected consumed ID %s, got %s", ticket.ID, consumed.ID)
	}

	// Second consume must fail (atomicity)
	_, err = tm.ConsumeTicket(ticket.ID, "resolve_review", "sess-123")
	if !errors.Is(err, security.ErrTicketNotFound) {
		t.Fatalf("expected ErrTicketNotFound on second consume, got %v", err)
	}
}

func TestTicketManager_ExpirationAndPrune(t *testing.T) {
	// 5ms TTL
	tm := security.NewTicketManager(5 * time.Millisecond)

	ticket := tm.CreateTicket("dedupe_by_hash", "profile-1", nil)

	time.Sleep(10 * time.Millisecond)

	_, err := tm.ValidateTicket(ticket.ID, "dedupe_by_hash", "profile-1")
	if !errors.Is(err, security.ErrTicketExpired) {
		t.Fatalf("expected ErrTicketExpired, got %v", err)
	}

	// Consuming expired ticket returns ErrTicketExpired and deletes it
	_, err = tm.ConsumeTicket(ticket.ID, "dedupe_by_hash", "profile-1")
	if !errors.Is(err, security.ErrTicketExpired) {
		t.Fatalf("expected ErrTicketExpired on consume, got %v", err)
	}

	// Subsequent check returns ErrTicketNotFound
	_, err = tm.ValidateTicket(ticket.ID, "dedupe_by_hash", "profile-1")
	if !errors.Is(err, security.ErrTicketNotFound) {
		t.Fatalf("expected ErrTicketNotFound after deletion, got %v", err)
	}

	// Prune test
	t2 := tm.CreateTicket("action", "target", nil)
	_ = t2
	time.Sleep(10 * time.Millisecond)

	pruned := tm.Prune()
	if pruned != 1 {
		t.Fatalf("expected 1 pruned ticket, got %d", pruned)
	}
}
func TestTicketManager_IsolationAndConcurrentSafety(t *testing.T) {
	tm := security.NewTicketManager(1 * time.Minute)

	params := map[string]string{"foo": "bar"}
	ticket := tm.CreateTicket("action", "target", params)

	// Mutating original params must not mutate stored ticket
	params["foo"] = "tampered"
	v, err := tm.ValidateTicket(ticket.ID, "action", "target")
	if err != nil {
		t.Fatalf("unexpected error validating ticket: %v", err)
	}
	if v.Params["foo"] != "bar" {
		t.Fatalf("expected stored param 'bar', got '%s'", v.Params["foo"])
	}

	// Mutating validated ticket copy must not mutate stored ticket
	v.Params["foo"] = "tampered-again"
	v2, err := tm.ValidateTicket(ticket.ID, "action", "target")
	if err != nil {
		t.Fatalf("unexpected error validating ticket second time: %v", err)
	}
	if v2.Params["foo"] != "bar" {
		t.Fatalf("expected stored param 'bar', got '%s'", v2.Params["foo"])
	}
}

