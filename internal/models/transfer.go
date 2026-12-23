package models

import "time"

// TransferOperation identifies the rclone operation executed by the async transfer engine.
type TransferOperation string

const (
	TransferOpCopy     TransferOperation = "copy"
	TransferOpCopyFile TransferOperation = "copyfile"
	TransferOpSync     TransferOperation = "sync"
	TransferOpMove     TransferOperation = "move"
	TransferOpMoveFile TransferOperation = "movefile"
)

// TransferStatus represents the lifecycle state of a persisted transfer job.
type TransferStatus string

const (
	TransferStatusPending        TransferStatus = "pending"
	TransferStatusWaitingForSync TransferStatus = "waiting_for_sync"
	TransferStatusRunning        TransferStatus = "running"
	TransferStatusSucceeded      TransferStatus = "succeeded"
	TransferStatusFailed         TransferStatus = "failed"
	TransferStatusCancelled      TransferStatus = "cancelled"
)

// IsTerminal reports whether the status represents a finished transfer state.
func (s TransferStatus) IsTerminal() bool {
	return s == TransferStatusSucceeded || s == TransferStatusFailed || s == TransferStatusCancelled
}

// RequiresDryRun reports whether the operation must pass a dry-run confirmation barrier.
func (op TransferOperation) RequiresDryRun() bool {
	return op == TransferOpSync || op == TransferOpMove || op == TransferOpMoveFile
}

// TransferJobStats holds normalized counters returned by rclone core/stats for a transfer group.
type TransferJobStats struct {
	Bytes               int64    `json:"bytes"`
	TotalBytes          int64    `json:"total_bytes"`
	Transfers           int64    `json:"transfers"`
	TotalTransfers      int64    `json:"total_transfers"`
	Checks              int64    `json:"checks"`
	TotalChecks         int64    `json:"total_checks"`
	Deletes             int64    `json:"deletes"`
	DeletedDirs         int64    `json:"deleted_dirs"`
	Listed              int64    `json:"listed"`
	Renames             int64    `json:"renames"`
	ServerSideCopies    int64    `json:"server_side_copies"`
	ServerSideMoves     int64    `json:"server_side_moves"`
	ServerSideMoveBytes int64    `json:"server_side_move_bytes"`
	Errors              int64    `json:"errors"`
	FatalError          bool     `json:"fatal_error"`
	RetryError          bool     `json:"retry_error"`
	Speed               float64  `json:"speed"`
	ETA                 *float64 `json:"eta,omitempty"`
}

// TransferPreviewCounts captures the key dry-run counters bound into the confirmation token hash.
type TransferPreviewCounts struct {
	TotalBytes      int64 `json:"total_bytes"`
	TotalTransfers  int64 `json:"total_transfers"`
	Deletes         int64 `json:"deletes"`
	DeletedDirs     int64 `json:"deleted_dirs"`
	Renames         int64 `json:"renames"`
	ServerSideMoves int64 `json:"server_side_moves"`
	Listed          int64 `json:"listed"`
}

// TransferDryRunPreview is returned to callers after executing a dry-run preview.
type TransferDryRunPreview struct {
	Token           string                `json:"ticket_id"`
	ExpiresAt       time.Time             `json:"expires_at"`
	Operation       TransferOperation     `json:"operation"`
	SrcFs           string                `json:"src_fs"`
	DstFs           string                `json:"dst_fs"`
	ExcludeRules    []string              `json:"exclude_rules,omitempty"`
	Counts          TransferPreviewCounts `json:"counts"`
	Stats           TransferJobStats      `json:"stats"`
	FallbackListing bool                  `json:"fallback_listing,omitempty"`
}

// TransferJob represents a persisted async transfer job in transfers.db.
type TransferJob struct {
	ID                string                 `json:"id"`
	Operation         TransferOperation      `json:"operation"`
	Status            TransferStatus         `json:"status"`
	SrcFs             string                 `json:"src_fs"`
	DstFs             string                 `json:"dst_fs"`
	SrcRemote         string                 `json:"src_remote,omitempty"`
	DstRemote         string                 `json:"dst_remote,omitempty"`
	ExcludeRules      []string               `json:"exclude_rules,omitempty"`
	RCJobID           int                    `json:"rc_job_id,omitempty"`
	RCExecuteID       string                 `json:"rc_execute_id,omitempty"`
	RCGroup           string                 `json:"rc_group"`
	BlockingProfileID string                 `json:"blocking_profile_id,omitempty"`
	Preview           *TransferPreviewCounts `json:"preview,omitempty"`
	Stats             TransferJobStats       `json:"stats"`
	ErrorCode         string                 `json:"error_code,omitempty"`
	ErrorMessage      string                 `json:"error_message,omitempty"`
	Actor             string                 `json:"actor,omitempty"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
	StartedAt         *time.Time             `json:"started_at,omitempty"`
	CompletedAt       *time.Time             `json:"completed_at,omitempty"`
	DeferralDeadline  *time.Time             `json:"deferral_deadline,omitempty"`
}

// TransferRequest defines inputs for creating a dry-run preview or launching a transfer job.
type TransferRequest struct {
	Operation    TransferOperation `json:"operation"`
	SrcFs        string            `json:"src_fs"`
	DstFs        string            `json:"dst_fs"`
	SrcRemote    string            `json:"src_remote,omitempty"`
	DstRemote    string            `json:"dst_remote,omitempty"`
	ExcludeRules []string          `json:"exclude_rules,omitempty"`
	ConfirmToken string            `json:"ticket_id,omitempty"`
	Actor        string            `json:"actor,omitempty"`
}

// TransferListResponse wraps a list of transfer jobs for API responses.
type TransferListResponse struct {
	Jobs  []TransferJob `json:"jobs"`
	Total int           `json:"total"`
}
