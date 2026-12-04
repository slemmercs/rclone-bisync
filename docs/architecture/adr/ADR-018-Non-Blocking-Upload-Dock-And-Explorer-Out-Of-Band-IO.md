# ADR-018: Non-Blocking Upload Dock & Explorer Out-of-Band I/O

**Status:** Accepted

**Date:** 2026-11-27

---

## Context

The Bisync Hub File Explorer allows operators to navigate, preview, download, and upload files directly across local directories and configured cloud remotes.

In earlier designs, ad-hoc uploads performed in the Explorer were executed synchronously or attempted direct background writes without coordinating with the active synchronization engine. This created several critical failure modes:

1. **Mid-Sync File Mutation & Hash Inconsistency**: If an operator uploaded a file into a path while `rclone bisync` was actively scanning or transferring that directory, Rclone would detect concurrent modifications (`file changed while reading`), aborting the sync run or generating conflict copies.
2. **UI Thread Blocking**: Blocking the client browser during large multi-gigabyte uploads degraded the user experience, preventing operators from browsing other remotes or reviewing telemetry.
3. **Lock Starvation & Split-Brain Execution**: Uncontrolled concurrent transfers competed with scheduled sync profiles for network bandwidth and filesystem advisory locks.

A decoupled, non-blocking out-of-band I/O coordination architecture was necessary to allow seamless user file operations while guaranteeing synchronization integrity.

---

## Decision

Bisync Hub establishes the **Non-Blocking Upload Dock & Out-of-Band I/O Architecture** (`internal/services/upload_dock.go` and `ModalUploadDock.vue`):

### 1. Decoupled In-Memory Upload Dock
Ad-hoc transfers initiated from the File Explorer do not block the UI or perform uncoordinated writes. Instead, requests are registered into the in-memory `UploadDock` service:

```go
type UploadDock struct {
    mu      sync.RWMutex
    checker SyncStatusChecker
    items   []models.UploadQueueItem
}
```

- Each upload item is assigned a unique identifier (`upl-<nanos>-<token>`), timestamp, file metadata, and targeted profile/remote path.
- The dock status is exposed via `GET /api/explorer/upload-dock` and mutations managed via `POST /api/explorer/upload-dock/enqueue` and `DELETE /api/explorer/upload-dock/{id}`.

### 2. Sync-Aware State Coordination (`SyncStatusChecker`)
The Upload Dock integrates directly with the profile scheduler engine ([ADR-014](ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md)) via the `SyncStatusChecker` interface:

```go
type SyncStatusChecker interface {
    IsProfileSyncing(profileID string) bool
    IsAnySyncing() bool
}
```

- **Sync Active Conflict Guard**: When an upload is enqueued targeting a profile that is currently syncing (`IsProfileSyncing(profileID) == true`), the dock immediately sets the item status to `waiting_for_sync`.
- **Automatic Deferral Release**: When `GetStatus` is called or a sync cycle concludes, deferred items automatically transition from `waiting_for_sync` to `queued`, allowing outbound transfer execution to proceed without corrupting active sync passes.

### 3. Asynchronous Out-of-Band Execution
- **RC API Streaming**: Out-of-band transfers execute via Rclone RC endpoints (`operations/copyfile` or direct stream upload), bypassing the profile sync lock while respecting path confinement ([ADR-006](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)).
- **UI Non-Blocking Docking**: In `ModalUploadDock.vue`, uploads are rendered as background progress bars. The user can dismiss the modal, navigate freely across the web app, and re-open the dock at any time to monitor status, pause, cancel, or clear completed transfers.

---

## Rationale

1. **Isolation from Sync Failures**: Decoupling explorer uploads from the bisync cycle guarantees that a failure or timeout during an individual file upload never aborts a scheduled sync profile or marks a sync run as degraded.
2. **Deterministic Rclone State**: By deferring explorer uploads until active sync passes finish (`waiting_for_sync`), the synchronization engine's file inventory snapshots remain deterministic and free of race conditions.
3. **Responsive User Experience**: Operators handling multi-gigabyte cloud transfers can continue managing profiles, reviewing conflict diffs, or inspecting logs without waiting on slow browser file POST requests.

---

## Consequences

### Positive
- Zero race conditions or mid-sync file change errors between interactive explorer operations and background bisync schedules.
- Background persistence of transfer queues in memory with clear status transitions (`waiting_for_sync` &rarr; `queued` &rarr; `uploading` &rarr; `completed` / `failed`).
- Intuitive dock interface allowing batched uploads, item deletion, and completed queue purging.

### Negative / Trade-offs
- In-memory dock items are transient; uncompleted uploads are canceled if the Bisync Hub daemon process is restarted.
- Transfers targeting paths with heavy write workloads may experience queuing delays if background sync runs frequently.

---

## Compliance & Verification

- `internal/services/upload_dock_test.go` verifies enqueueing, status filtering, synchronization deferrals (`waiting_for_sync`), transition to `queued` on sync release, and queue item management.
- Automated test command: `go test -count=1 ./internal/services/... -run "TestUploadDock"`.

---

## Related Principles

- [Product Principle 1: Safety Before Automation](../PRODUCT_PRINCIPLES.md#1-safety-before-automation)
- [Product Principle 2: Human Decision Authority](../PRODUCT_PRINCIPLES.md#2-human-decision-authority)
- [Engineering Principle 5: Atomic State Changes & Concurrency Control](../ENGINEERING_PRINCIPLES.md#5-atomic-state-changes--concurrency-control)

---

## Related ADRs

- [ADR-002: Rclone Remote Control API As Source Of Truth](ADR-002-Rclone-As-Source-Of-Truth.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-014: Profile Scheduler Concurrency Queue & Lifecycle Finite State Machine](ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md)

---

## Metadata

**Owner:** @maintainer

**Tags:** explorer, upload, dock, out-of-band, concurrency, synchronization, non-blocking

