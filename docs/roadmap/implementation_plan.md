# Implementation Plan: Resync Baseline UX & Initial Sync Confirmation Flow

## Proposed Changes

Restore and complete the interactive UX for uninitialized profile synchronization (`requires_resync`) and resync baseline preview confirmations (`resync_preview_required` / `RESYNC_BASELINE`):

1. **Backend Zero-Delta Review State**: Ensure `handleResyncPreviewOutcome` transitions the FSM to `REVIEW_REQUIRED` when a confirmation token is issued (both for zero-delta and diff previews), so the UI review badge and modal accurately reflect pending operator confirmation.
2. **Frontend Resync Token & Execution Bridge**: Surface `confirmation_token`, `zero_delta`, `expires_at`, and `profile_id` from `PendingDeletionsData` in `ConflictReviewModal.vue`, and wire the "Confirm Resync Baseline" action to dispatch `POST /api/action` with `{ action: "resync", profile_id, confirmation_token }` instead of `/api/review/execute`.
3. **Interactive Initial Resync Prompt & Auto-Open Review Modal**: In `ViewTelemetry.vue`, prompt operators with a PrimeVue confirmation dialog when `start_sync` returns `requires_resync`, and automatically open the Resync tab of `ConflictReviewModal` (with a direct action button in the banner) when `resync_preview_required` is returned.

### Affected Components & Packages

- `internal/engine/runner/runner_resync_preview.go` & `internal/engine/runner/runner_test.go`: Transition FSM to `StateReviewRequired` when a resync preview issues a confirmation token (including zero-delta baselines).
- `dashboard/frontend/src/types/models.ts`: Extend `PendingDeletionsData` with `profile_id`, `zero_delta`, `confirmation_token`, `expires_at`.
- `dashboard/frontend/src/stores/profiles.ts`: Support `confirmationToken?: string` in `triggerSync()`.
- `dashboard/frontend/src/components/ConflictReviewModal.vue` & `ConflictReviewModal.test.ts`: Read token from `pendingDeletions` (fallback to `session`), display zero-delta badge, and execute confirmed live resync via `profilesStore.triggerSync`.
- `dashboard/frontend/src/views/ViewTelemetry.vue`: Add Initial Resync Required confirmation `Dialog`, auto-open `reviewStore.openModal(profileId, 'resync')` on `resync_preview_required`, and add an "Open Review" button in `actionNotice`.

### Technical Strategy & Data Flow

- **Initial Sync (`start_sync` on uninitialized profile)**:
  `POST /api/action { action: "start_sync", profile_id }` -> `{ status: "requires_resync", requires_resync: true }` -> `ViewTelemetry.vue` opens Initial Resync dialog -> operator clicks "Run Resync Preview" -> calls `handleAction('resync')`.
- **Resync Preview Downgrade (`resync` without token)**:
  `POST /api/action { action: "resync", profile_id }` -> backend downgrades to `--dry-run`, queues preview, returns `{ status: "resync_preview_required" }` -> `runner_resync_preview.go` writes `PendingDeletionsFile` with `confirmation_token` & transitions FSM to `REVIEW_REQUIRED` -> `ViewTelemetry.vue` refreshes pending deletions & opens `ConflictReviewModal` on tab `resync`.
- **Resync Confirmation (`Confirm Resync Baseline`)**:
  `ConflictReviewModal.vue` reads `confirmation_token` from `pendingDeletions` -> user clicks "Confirm & Apply" -> calls `profilesStore.triggerSync({ resync: true, confirmationToken })` -> `POST /api/action { action: "resync", profile_id, confirmation_token }` -> backend consumes single-use ticket and executes live `--resync`.

### Safety & Error Handling

- Backend security gates remain 100% intact: no `confirm_resync` override via API, single-use TTL-bound confirmation tickets strictly enforced.
- Confirmation modal clearly distinguishes between dry-run preview and confirmed live `--resync` execution.
- Zero-delta baselines clearly indicate that 0 file differences were detected before confirming initialization.

## Verification Plan
- Unit tests: `go test -count=1 -v ./internal/services/... ./internal/core/compiler/... ./internal/core/security/...`
- Redaction tests: `go test -count=1 -v ./internal/core/logger/...`
- Server tests: `go test -count=1 -v ./internal/server/...`
- Integration tests: `go test -count=1 -v ./tests/integration/... -run TestSecurity`
- Full check: `./scripts/check.sh`


- Task 1: `go test -count=1 -v ./internal/engine/runner/... -run TestSyncRunner_HandleResyncPreviewOutcome`
- Task 2: `cd dashboard/frontend && npx vitest run src/components/ConflictReviewModal.test.ts`
- Task 3: `cd dashboard/frontend && npm run build && npx vitest run` && `./scripts/check.sh`
