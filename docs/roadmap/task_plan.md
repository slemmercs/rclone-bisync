# Task Plan: Reconcile Lock Contention & Review Package Paths (Issue #108)

## Goal
Reconcile ADR-006 lock contention with ADR-014 queueing semantics, standardize ADR-008 review execution package paths, and update bidirectional cross-references.

## Tasks

- [x] Task 1: Reconcile ADR-006 and ADR-014 lock contention vs. queueing semantics
  - **Scope**: `docs/architecture/adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md`, `docs/architecture/adr/ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md`
  - **Verification**: `go run ./cmd/check docs` or `./scripts/check.sh fmt`

- [x] Task 2: Standardize ADR-008 review execution package paths to `internal/engine/review/`
  - **Scope**: `docs/architecture/adr/ADR-008-WAL-Resilient-Interactive-Conflict-Review.md`
  - **Verification**: `grep -rn "review_execution" docs/` returns 0 occurrences

- [x] Task 3: Full quality gate verification and cross-link integrity check
  - **Scope**: Entire repository (`./scripts/check.sh all`)
  - **Verification**: `./scripts/check.sh all`

## Status Updates

- 2026-12-04: Completed Task 3. Ran full quality gate verification (`./scripts/check.sh all`) passing all 7 stages cleanly with zero regressions.
- 2026-12-04: Completed Task 2. Standardized ADR-008 around `internal/engine/review/` as the canonical bounded context for WAL transaction staging, backup snapshots, and crash-resilient execution, adding a Compliance & Verification section. Verified via `go test -count=1 ./internal/engine/review/...` and `grep -rn "review_execution" docs/architecture/`.
- 2026-12-04: Completed Task 1. Reconciled lock contention vs queueing semantics across ADR-006 and ADR-014, clarifying in-daemon queueing and external CLI fast-locking boundaries with bidirectional cross-links. Verified via `./scripts/check.sh fmt`.
- 2026-12-04: Initialized task plan from implementation_plan.md for Issue #108.


