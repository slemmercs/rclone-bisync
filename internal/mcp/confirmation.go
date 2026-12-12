package mcp

import (
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
)

var (
	// ErrTicketNotFound is returned when the ticket ID does not exist in the store.
	ErrTicketNotFound = security.ErrTicketNotFound
	// ErrTicketExpired is returned when the ticket's TTL has elapsed.
	ErrTicketExpired = security.ErrTicketExpired
	// ErrActionMismatch is returned when the ticket was generated for a different action.
	ErrActionMismatch = security.ErrActionMismatch
	// ErrTargetMismatch is returned when the ticket was generated for a different target.
	ErrTargetMismatch = security.ErrTargetMismatch
	// ErrParamsMismatch is returned when the ticket was generated for different parameters.
	ErrParamsMismatch = security.ErrParamsMismatch
)

// Ticket represents a cryptographically verified confirmation token for destructive operations.
type Ticket = security.Ticket

// TicketManager manages confirmation tickets with automatic expiration and concurrency safety.
type TicketManager = security.TicketManager

// NewTicketManager initializes a TicketManager with the specified ticket time-to-live.
func NewTicketManager(ttl time.Duration) *TicketManager {
	return security.NewTicketManager(ttl)
}

