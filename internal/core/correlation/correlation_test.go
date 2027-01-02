package correlation

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/slemmercs/bisync-hub/internal/models"
)

func TestNewID_IsValidUUIDv7(t *testing.T) {
	// Act
	id1 := NewID()
	id2 := NewID()

	// Assert
	parsed1, err := uuid.Parse(id1)
	if err != nil {
		t.Fatalf("expected valid UUID, got %q: %v", id1, err)
	}
	parsed2, err := uuid.Parse(id2)
	if err != nil {
		t.Fatalf("expected valid UUID, got %q: %v", id2, err)
	}
	if parsed1.Version() != 7 {
		t.Errorf("expected UUIDv7, got version %d (%s)", parsed1.Version(), id1)
	}
	if parsed2.Version() != 7 {
		t.Errorf("expected UUIDv7, got version %d (%s)", parsed2.Version(), id2)
	}
	if id1 == id2 {
		t.Errorf("expected distinct UUIDv7 values, both were %q", id1)
	}
}

func TestContextRoundTrip_ID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	expected := NewID()

	// Act
	var nilCtx context.Context
	if got := FromContext(nilCtx); got != "" {
		t.Errorf("expected empty string from nil context, got %q", got)
	}
	if got := FromContext(ctx); got != "" {
		t.Errorf("expected empty string from empty context, got %q", got)
	}

	ctxWithID := WithID(ctx, expected)
	if got := FromContext(ctxWithID); got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}

	// EnsureID preserves existing ID
	ctxSame, ensuredExisting := EnsureID(ctxWithID)
	if ensuredExisting != expected || FromContext(ctxSame) != expected {
		t.Errorf("expected EnsureID to preserve %q, got %q", expected, ensuredExisting)
	}

	// EnsureID generates UUIDv7 when absent
	ctxNew, generated := EnsureID(ctx)
	parsed, err := uuid.Parse(generated)
	if err != nil || parsed.Version() != 7 {
		t.Errorf("expected generated UUIDv7, got %q (err=%v)", generated, err)
	}
	if FromContext(ctxNew) != generated {
		t.Errorf("expected context to hold %q, got %q", generated, FromContext(ctxNew))
	}

	// Empty WithID is a no-op
	if got := FromContext(WithID(ctxWithID, "")); got != expected {
		t.Errorf("expected empty WithID to keep %q, got %q", expected, got)
	}
}

func TestContextRoundTrip_Attribution(t *testing.T) {
	// Arrange
	ctx := context.Background()
	attr := &models.ErrorAttribution{
		CorrelationID: NewID(),
		Source:        models.ErrorSourceRclone,
		Component:     "rc",
		ErrorType:     "DAEMON_ERROR",
		RCExecuteID:   "exec-123",
	}

	// Act & Assert
	var nilCtx context.Context
	if got := AttributionFromContext(nilCtx); got != nil {
		t.Fatalf("expected nil from nil context, got %+v", got)
	}
	if got := AttributionFromContext(ctx); got != nil {
		t.Fatalf("expected nil from empty context, got %+v", got)
	}

	ctxWithAttr := WithAttribution(ctx, attr)
	got := AttributionFromContext(ctxWithAttr)
	if got == nil || got.Source != models.ErrorSourceRclone || got.RCExecuteID != "exec-123" {
		t.Fatalf("unexpected attribution from context: %+v", got)
	}
}
