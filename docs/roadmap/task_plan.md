# Task Plan: Asynchronous Sync Admission & HTTP Timeout Decoupling

## Goal
Decouple HTTP sync/dry-run trigger endpoints from long-running bisync execution so jobs are not cancelled by the 15-second frontend HTTP timeout.

## Tasks

- [x] Task 1: Add `EnqueueSyncWithOptions` to Scheduler and Profile Service
  - **Scope**: `internal/profiles/scheduler_admission.go`, `internal/profiles/service.go`, `internal/profiles/scheduler_test.go`
  - **Verification**: `go test -v -count=1 ./internal/profiles/... -run "TestScheduler_EnqueueSync"`

- [ ] Task 2: Switch HTTP Sync Handlers to Asynchronous Admission
  - **Scope**: `internal/server/handlers_sync.go`, `internal/server/handlers_profiles_sync.go`, `internal/server/handlers_profiles_sync_test.go`
  - **Verification**: `go test -v -count=1 ./internal/server/... -run "TestHandler_ProfileSync|TestHandleAction"`

## Status Updates

- 2026-12-20: Completed Task 1. Added `EnqueueSyncWithOptions` and shared `enqueueJob` helper to `Scheduler`, exposed `EnqueueSync`/`EnqueueSyncWithOptions` on `Service`, and verified non-blocking admission via `TestScheduler_EnqueueSyncWithOptions_NonBlocking`.
- 2026-12-20: Initialized plan from implementation_plan.md on branch `fix/async-sync-admission`.
