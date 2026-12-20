# Implementation Plan: Asynchronous Sync Admission & HTTP Timeout Decoupling

## Proposed Changes

Fix the 15-second timeout and context cancellation bug during profile sync and dry-run execution by decoupling ephemeral HTTP request lifecycles from long-running synchronization jobs.

### Root Cause
1. In `dashboard/frontend/src/api/client.ts`, `DEFAULT_TIMEOUT_MS = 15000` (15 seconds) applies to all API calls without an explicit override.
2. In `internal/server/handlers_sync.go` and `internal/server/handlers_profiles_sync.go`, triggering a sync/dry-run calls `s.ProfileService.TriggerSyncWithOptions(r.Context(), targetProfileID, opts)`.
3. In `internal/profiles/scheduler_admission.go`, `TriggerSyncWithOptions` blocks synchronously waiting for `item.ErrCh` and listens to `case <-ctx.Done()`.
4. When bisync operations exceed 15 seconds (e.g., Google Drive dry-run traversal/diffing), the browser aborts the HTTP request at `15.000s`, cancelling `r.Context()`. `TriggerSyncWithOptions` intercepts `<-ctx.Done()` at `15.004s` and calls `item.cancel()`, terminating the active rclone job with `[CANCELLED]: Context cancelled`.

### Affected Components & Packages

- `internal/profiles/scheduler_admission.go`: Add `EnqueueSyncWithOptions(profileID string, opts SyncOptions) error` to admit items to `s.queue` with `ErrCh: nil` without waiting for completion. Share admission logic with `TriggerSyncWithOptions`.
- `internal/profiles/service.go`: Add `EnqueueSync(ctx context.Context, id string, force bool) error` and `EnqueueSyncWithOptions(ctx context.Context, id string, opts SyncOptions) error`.
- `internal/server/handlers_sync.go`: Switch `handleAction` to use `EnqueueSyncWithOptions` for `start_sync`, `resync`, `force_resync`, `force_sync`, and `dry_run`.
- `internal/server/handlers_profiles_sync.go`: Switch `handleProfileSync` to use `EnqueueSyncWithOptions`.
- `internal/profiles/scheduler_test.go` & `internal/server/handlers_profiles_sync_test.go`: Add unit tests verifying immediate non-blocking admission and background execution.

### Technical Strategy & Data Flow

- HTTP handlers perform all pre-flight admission checks synchronously (`HasBlockingReview`, `RequiresResync`, `CheckResyncGate`, `ErrSyncInProgress`, `ErrProfileNotActive`).
- Upon passing admission, `EnqueueSyncWithOptions` appends the job to `s.queue` with `ErrCh: nil`, signals the dispatcher, and returns `nil` immediately (< 5ms).
- Background job context is bound to the scheduler daemon context (`s.ctx`), NOT the ephemeral HTTP request context (`r.Context()`).
- Dashboard receives HTTP 200 immediately, transitions FSM to `RUNNING`, and tracks execution via background polling.
- Synchronous `TriggerSyncWithOptions` is retained for callers requiring completion wait (e.g., MCP tools in `internal/mcp/tools_write.go`).

### Safety & Error Handling

- Mutex locking and `ErrSyncInProgress` deduplication remain enforced atomically.
- All safety gates (`CheckResyncGate`, review barriers, canary validation) remain evaluated before dispatch.
- Daemon shutdown (`s.ctx`) gracefully cancels running jobs with full lock cleanup and rclone stop signaling.

## Verification Plan

- Unit tests in `internal/profiles` verifying `EnqueueSyncWithOptions` non-blocking admission, duplicate rejection, and disabled profile handling.
- Unit tests in `internal/server` verifying immediate HTTP 200 response for slow executors (> 200ms).
- Full test suite & pre-flight checks (`./scripts/check.sh`).
