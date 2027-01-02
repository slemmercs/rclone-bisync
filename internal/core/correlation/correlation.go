package correlation

import (
	"context"

	"github.com/google/uuid"

	"github.com/slemmercs/bisync-hub/internal/models"
)

type contextKey string

const (
	idKey          contextKey = "bisync_correlation_id"
	attributionKey contextKey = "bisync_error_attribution"
)

// NewID generates a time-ordered UUIDv7 correlation identifier.
// If UUIDv7 entropy generation fails unexpectedly, it falls back to UUIDv4.
func NewID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

// WithID attaches a correlation ID to ctx. Empty IDs leave ctx unchanged.
func WithID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, idKey, id)
}

// FromContext returns the correlation ID stored in ctx, or "" if unset.
func FromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(idKey).(string); ok {
		return id
	}
	return ""
}

// EnsureID returns the existing correlation ID from ctx, or generates and attaches a new UUIDv7.
func EnsureID(ctx context.Context) (context.Context, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if id := FromContext(ctx); id != "" {
		return ctx, id
	}
	id := NewID()
	return WithID(ctx, id), id
}

// WithAttribution attaches structured ErrorAttribution metadata to ctx.
func WithAttribution(ctx context.Context, attr *models.ErrorAttribution) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if attr == nil {
		return ctx
	}
	return context.WithValue(ctx, attributionKey, attr)
}

// AttributionFromContext retrieves structured ErrorAttribution metadata from ctx, or nil if unset.
func AttributionFromContext(ctx context.Context) *models.ErrorAttribution {
	if ctx == nil {
		return nil
	}
	if attr, ok := ctx.Value(attributionKey).(*models.ErrorAttribution); ok {
		return attr
	}
	return nil
}
