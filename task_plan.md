# Task Plan: Unified Batch A & Batch B Post-Audit Hardening

## Goal
Resolve all 18 verified code audit findings across Batch A and Batch B, enforcing strict path confinement, secret masking on pointer values, fail-closed compiler validation, atomic file locking, directory-safe remote review backups, reliable rollback via TargetSide, and race-free runner FSM lifecycle management.

## Tasks

- [x] Task 1: Batch A Hardening — Core Client, Security, Compiler, Config & Main
  - **Scope**:
    - `internal/core/client/fs_ops.go`
    - `internal/core/client/operations.go`
    - `internal/core/client/fs_read.go`
    - `internal/core/client/jobs.go`
    - `internal/core/client/remotes.go`
    - `internal/core/client/client.go`
    - `internal/core/client/client_http.go`
    - `internal/core/security/security.go`
    - `internal/core/compiler/compiler.go`
    - `internal/config/env_writer.go`
    - `internal/config/env_migrator.go`
    - `main.go`
    - Unit tests in `internal/core/...` and `internal/config/...`
  - **Verification**: `go test -race -count=1 ./internal/core/... ./internal/config/...`

- [x] Task 2: Batch B Hardening — Review Engine Backup, Executor & Rollback
  - **Scope**:
    - `internal/models/review.go`
    - `internal/engine/review/journal.go`
    - `internal/engine/review/backup.go`
    - `internal/engine/review/executor.go`
    - `internal/engine/review/rollback.go`
    - Unit tests in `internal/engine/review/...` and sandbox integration tests
  - **Verification**: `go test -race -count=1 ./internal/engine/review/... ./tests/integration -run TestRcloneSandbox_Idempotent404Handling`

- [x] Task 2b: Batch B Audit Remediation & Batch A/B Regression Tests
  - **Scope**:
    - `internal/engine/review/executor_conflict.go`
    - `internal/engine/review/rollback.go`
    - `internal/engine/review/backup_remote.go`
    - `internal/engine/review/journal.go`
    - `internal/engine/review/journal_reconcile.go`
    - `internal/engine/review/backup_test.go`
    - `internal/engine/review/executor_test.go`
    - `internal/engine/review/journal_test.go`
    - `internal/core/client/operations.go`
    - `internal/core/client/operations_test.go`
    - `internal/config/config_test.go`
  - **Verification**: `go test -race -count=1 ./internal/core/... ./internal/config/... ./internal/engine/review/... && ./scripts/check.sh all`

- [x] Task 3: Batch B Hardening — SyncRunner FSM, Review Session & Completion Lifecycle
  - **Scope**:
    - `internal/engine/runner/runner_run.go`
    - `internal/engine/runner/runner_review_session.go`
    - `internal/engine/runner/runner_success.go`
    - `internal/engine/runner/runner.go`
    - `internal/engine/state_machine.go`
    - Unit tests in `internal/engine/runner/...`
  - **Verification**: `go test -race -count=1 ./internal/engine/... && ./scripts/check.sh all`

## Status Updates
- 2026-12-15: Initialized unified audit remediation plan for Batch A & Batch B.
- 2026-12-15: Completed Task 1 (Batch A core client, security, compiler, config, main).
- 2026-12-15: Completed Task 2 (Batch B review engine hardening: TargetSide WAL tracking, RemoteDirCopier backup/restore, fail-closed remote backup errors, detached rollback context, symlink confinement).
- 2026-12-15: Completed Task 2b (Batch B audit findings BUG-B1 through BUG-B5 resolved with regression tests; Batch A MoveDir traversal fix and concurrency/destructive path regression tests added; all 8 quality gate stages passed).
- 2026-12-15: Completed Task 3 (SyncRunner FSM non-idle reset, POSIX flock around review session file, protection of Ready/Running states, nil-safety for Client job termination; all 8 quality gate stages passed).
