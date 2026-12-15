# Task Plan: Batch B — Engine, Review & Runner Hardening (#161, #162, #163)

## Goal
Resolve all 24 verified bugs across `internal/engine`, `internal/engine/heuristics`, `internal/engine/review`, and `internal/engine/runner`.

## Tasks

- [x] Task 1: Harden `internal/engine` & `internal/engine/heuristics` (Issue #161 BUG-1 through BUG-7)
  - **Scope**: `internal/engine/state_machine.go`, `internal/engine/state_machine_test.go`, `internal/engine/heuristics/analyzers.go`, `internal/engine/heuristics/analyzers_ext.go`, `internal/engine/heuristics/engine.go`, `internal/engine/heuristics/engine_test.go`
  - **Verification**: `go test -race -count=1 ./internal/engine/...`

- [x] Task 2: Harden `internal/engine/review` (Issue #162 BUG-1 through BUG-9)
  - **Scope**: `internal/engine/review/backup.go`, `internal/engine/review/discovery.go`, `internal/engine/review/executor.go`, `internal/engine/review/journal.go`, `internal/engine/review/queue.go`, `internal/engine/review/rollback.go`, `internal/engine/review/session.go`, `internal/engine/review/*_test.go`
  - **Verification**: `go test -race -count=1 ./internal/engine/review/...`

- [x] Task 3: Harden `internal/engine/runner` & Quality Gate Verification (Issue #163 BUG-1 through BUG-8)
  - **Scope**: `internal/engine/runner/runner.go`, `internal/engine/runner/runner_run.go`, `internal/engine/runner/runner_failure.go`, `internal/engine/runner/runner_success.go`, `internal/engine/runner/runner_review_session.go`, `internal/engine/runner/runner_audit.go`, `internal/engine/runner/runner_integrity.go`, `internal/engine/runner/*_test.go`
  - **Verification**: `go test -race -count=1 ./internal/engine/runner/... && ./scripts/check.sh all`

## Status Updates
- 2026-12-14: Initialized Batch B plan for issues #161, #162, and #163.
- 2026-12-14: Completed Task 1 (Issue #161: FSM concurrency, clock skew protection, heuristics pipeline).
- 2026-12-14: Completed Task 2 (Issue #162: Review engine, recursive backup, symlink confinement, WAL logging).
- 2026-12-14: Completed Task 3 (Issue #163: Runner resource closing, subprocess termination polling, active session protection, 404 idempotency). All 8 quality gate stages passed in `./scripts/check.sh all`. PR #173 created.

