package profiles

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/security"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

var (
	// ErrResyncConfirmationRequired is returned when an unconfirmed live --resync operation is intercepted and downgraded.
	ErrResyncConfirmationRequired = errors.New("resync confirmation required: live resync was downgraded to dry-run preview")
	// ErrInvalidConfirmationToken is returned when the provided token is missing, expired, or invalid.
	ErrInvalidConfirmationToken = errors.New("invalid or expired resync confirmation token")
)

// ResyncGateError encapsulates structured diagnostics when a resync gate blocks live execution.
type ResyncGateError struct {
	Response models.ResyncGateResponse
}

func (e *ResyncGateError) Error() string {
	return e.Response.Msg
}

// CheckResyncGate inspects whether an operation attempting live --resync possesses valid confirmation.
// If unconfirmed, opts is downgraded to DryRun = true and a ResyncGateError is returned.
func (s *Service) CheckResyncGate(ctx context.Context, profileID string, opts *SyncOptions) (*models.ResyncGateResponse, error) {
	if opts == nil || !opts.Resync || opts.DryRun {
		return nil, nil
	}

	// Explicit CLI override flag bypasses safety barrier
	if opts.ConfirmResync {
		return nil, nil
	}

	// Validate confirmation token if supplied
	if opts.ConfirmationToken != "" {
		if s.tickets == nil {
			return nil, fmt.Errorf("%w: ticket authority not configured", ErrInvalidConfirmationToken)
		}
		_, err := s.tickets.ConsumeTicket(opts.ConfirmationToken, "resync", profileID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidConfirmationToken, err)
		}
		return nil, nil
	}

	// Live resync requested without token or confirmation override:
	// Downgrade to preview dry-run and construct structured gate response.
	opts.DryRun = true
	resp := models.ResyncGateResponse{
		Status:          "resync_preview_required",
		ProfileID:       profileID,
		ZeroDelta:       false,
		ChangesDetected: 0,
		Msg: fmt.Sprintf(
			"Live --resync on profile %q requires prior baseline review. Downgraded to dry-run preview.",
			profileID,
		),
	}

	return &resp, &ResyncGateError{Response: resp}
}

// IssueResyncToken generates a 15-minute confirmation token for a profile after preview verification.
func (s *Service) IssueResyncToken(profileID string, zeroDelta bool) (*security.Ticket, error) {
	if s.tickets == nil {
		return nil, fmt.Errorf("ticket authority not configured")
	}
	params := map[string]string{
		"profile_id": profileID,
		"zero_delta": fmt.Sprintf("%t", zeroDelta),
	}
	ticket := s.tickets.CreateTicketWithTTL("resync", profileID, params, 15*time.Minute)
	return &ticket, nil
}
