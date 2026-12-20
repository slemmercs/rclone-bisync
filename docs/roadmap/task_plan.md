# Task Plan: Resync Baseline UX & Initial Sync Confirmation Flow

## Goal
Restore the interactive initial resync prompt when starting sync on uninitialized profiles, and connect downgraded resync baseline previews (including zero-delta baselines) directly to `ConflictReviewModal` with working token confirmation.

## Tasks

- [x] Task 1: Transition FSM to `REVIEW_REQUIRED` on Zero-Delta Resync Preview with Token
  - **Scope**: `internal/engine/runner/runner_resync_preview.go`, `internal/engine/runner/runner_test.go`
  - **Verification**: `go test -count=1 -v ./internal/engine/runner/... -run TestSyncRunner_HandleResyncPreviewOutcome`

- [x] Task 2: Wire `PendingDeletionsData` Resync Token & Live Execution in `ConflictReviewModal`
  - **Scope**: `dashboard/frontend/src/types/models.ts`, `dashboard/frontend/src/stores/profiles.ts`, `dashboard/frontend/src/components/ConflictReviewModal.vue`, `dashboard/frontend/src/components/ConflictReviewModal.test.ts`
  - **Verification**: `cd dashboard/frontend && npx vitest run src/components/ConflictReviewModal.test.ts`

- [x] Task 3: Restore Initial Resync Dialog & Auto-Open Review Modal in `ViewTelemetry` + Full Build
  - **Scope**: `dashboard/frontend/src/views/ViewTelemetry.vue`, `dashboard/frontend/dist/*`
  - **Verification**: `cd dashboard/frontend && npm run build && npx vitest run` && `./scripts/check.sh`

## Status Updates

- 2026-12-20: Completed Task 3 (Restore Initial Resync Dialog & Auto-Open Review Modal in `ViewTelemetry` + Full Build). Added PrimeVue confirmation Dialog for `requires_resync`, auto-refresh & modal launch on `resync_preview_required`, and "Open Review" action button inside `actionNotice`. Rebuilt `dashboard/frontend/dist/*`, verified `npm run build && npx vitest run` (21 files / 115 tests passed) and `./scripts/check.sh` (8/8 passed).
- 2026-12-20: Completed Task 2 (Wire `PendingDeletionsData` Resync Token & Live Execution in `ConflictReviewModal`). Extended `PendingDeletionsData` with `profile_id`, `zero_delta`, `confirmation_token`, and `expires_at`; updated `profilesStore.triggerSync` to forward `confirmation_token`; wired `ConflictReviewModal` to read the token from `pendingDeletions`, show zero-delta verified messaging, and dispatch confirmed live resync via `profilesStore.triggerSync`. Added unit test verifying the flow (`5 passed`).
- 2026-12-20: Completed Task 1 (Transition FSM to `REVIEW_REQUIRED` on Zero-Delta Resync Preview with Token). Updated `handleResyncPreviewOutcome` to transition the FSM to `REVIEW_REQUIRED` when a confirmation token is issued on zero-delta previews as well, and verified with `TestSyncRunner_HandleResyncPreviewOutcome`.
- 2026-12-20: Initialized plan from `docs/roadmap/implementation_plan.md` for Resync Baseline UX & Initial Sync Confirmation Flow.
