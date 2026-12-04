# Implementation Plan: Reconcile Lock Contention & Review Package Paths (Issue #108)

## Proposed Changes

Eliminate architectural documentation drift identified in Issue #108:
1. **Clarify Lock Contention vs. Scheduling Semantics (`ADR-006` & `ADR-014`)**:
   - Reconcile `ADR-006` Section 4 with `ADR-014` Section 4: Explain that in-daemon sync invocations (scheduled intervals, UI manual triggers, and MCP tool requests) are mediated through `ADR-014`'s bounded FIFO fair scheduler queue (`internal/profiles/scheduler.go`) with cohort-based option switching and single-flight deduplication (`ErrSyncInProgress`), whereas direct external CLI invocations and independent runner processes colliding on profile POSIX file locks fail fast with `ERR_PROFILE_LOCKED` (`internal/core/lock/`).
   - Add bidirectional cross-references between `ADR-006` and `ADR-014`.
2. **Standardize Review Execution Bounded Context (`ADR-008`)**:
   - Update `ADR-008` to standardize references around `internal/engine/review/` (`session.go`, `journal.go`, `executor.go`, `backup.go`) as the canonical bounded context for transactional Write-Ahead Log (WAL) staging and execution, replacing references to `internal/services/review_execution.go`.

### Affected Components & Packages

- `docs/architecture/adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md`
- `docs/architecture/adr/ADR-008-WAL-Resilient-Interactive-Conflict-Review.md`
- `docs/architecture/adr/ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md`

### Technical Strategy & Data Flow

- Ensure ADRs accurately describe runtime behavior in the Go backend (`internal/core/lock/`, `internal/profiles/scheduler.go`, `internal/engine/review/`).
- Preserve Markdown formatting, headers, and relative link structures.

### Safety & Error Handling

- Documentation-only updates. Validated against `./scripts/check.sh all` (formatting, broken links, AST verification).

## Verification Plan

- Link and format verification via `./scripts/check.sh all`.
- Manual review of cross-references and section numbers.
