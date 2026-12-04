# ADR-016: Configuration Snapshots & One-Click Rollback

**Status:** Accepted

**Date:** 2026-11-25

---

## Context

In Bisync Hub, sync profiles define critical bidirectional synchronization contracts: local and remote paths, schedule intervals, operational flags (`--resync`, `--dry-run`), conflict resolution heuristics, deletion limits, and filter rules.

Misconfiguring any of these attributes (e.g., an incorrect local directory path, overly aggressive deletion thresholds, or unintended schedule modifications) can lead to unintended sync failures, data desynchronization, or operational disruptions. 

Prior to version `v1.0.0-beta.28`, modifying a profile directly mutated the profile store without preserving historical states. If an operator inadvertently changed complex filter rules or directory mappings, recovery required manual reconstruction from logs or audit ledger entries. Furthermore, distributed processes (background schedulers, CLI tools, REST API, and MCP AI agents) require strict concurrency controls and atomic persistence to prevent split-brain store corruption during profile configuration changes and rollback operations.

---

## Decision

Bisync Hub adopts an **Immutable Versioned Snapshot and One-Click Rollback Architecture** embedded directly into the profile persistence layer (`internal/profiles/store_history.go`):

### 1. Versioned Immutable Snapshots (`ProfileVersion`)
Every mutating action on a profile (`Create`, `Update`, `SetSchedule`, `ToggleActive`, `Rollback`) records a frozen snapshot represented by the `ProfileVersion` struct:

```go
type ProfileVersion struct {
    Version   int       `json:"version"`
    ProfileID string    `json:"profile_id"`
    Timestamp time.Time `json:"timestamp"`
    Reason    string    `json:"reason"`
    Snapshot  Profile   `json:"snapshot"`
}
```

- Each snapshot captures the complete deep copy of the profile state at the moment of mutation.
- Snapshots are append-only; historical versions are never overwritten or mutated in place.

### 2. Monotonic Version Progression & Forward Rollback
Rollbacks do not destructively truncate or rewind the version counter. Instead, rollback follows a **forward-commit semantic**:
- Restoring to an earlier version `T` generates a brand new version `newVersion = current.Version + 1`.
- The profile configuration is restored from `targetSnapshot`, while preserving current runtime scheduling status (`restored.State = current.State`).
- A new history record is appended with the audit reason: `fmt.Sprintf("Rollback to version %d", targetVersion)`.
- This preserves the complete historical lineage, ensuring operators can roll forward or inspect previous rollback decisions.

### 3. Concurrency Safety & Advisory Lock Isolation
All rollback and snapshot operations execute within atomic transactional boundaries:
- **POSIX Advisory File Lock**: `s.withFileLock(...)` acquires an exclusive lock on `profiles.json.lock` to coordinate across external CLI commands and the running background daemon.
- **In-Memory RWLock**: `s.mu.Lock()` prevents race conditions across concurrent HTTP handler threads or background scheduler workers.
- **Inter-Process Reload**: `s.reloadIfModifiedLocked()` verifies file modtimes and reloads the store before mutations, preventing stale overwrite collisions.
- **Atomic Disk Persistence**: Writes new states to `.tmp.<pid>` before renaming atomically to `profiles.json`.

### 4. Zero-Downtime Hot Restore & Operator Interfaces
- **Zero Restart Required**: Restoring a profile updates the in-memory cache and disk store atomically without requiring a daemon restart.
- **Web Dashboard**: `ProfileHistoryTab.vue` provides a historical timeline, timestamped diff inspection, and one-click rollback activation.
- **REST API**: Handled via `GET /api/profiles/{id}/history` and `POST /api/profiles/{id}/rollback` (`internal/server/handlers_profiles.go`).
- **AI Agent Governance**: MCP tool `bisync_rollback_profile` exposes rollback capabilities to AI agents guarded by blast-radius confirmation tokens ([ADR-012](ADR-012-MCP-Agent-Tooling-And-Blast-Radius-Governance.md)).

---

## Rationale

1. **Forward-Commit History vs. Truncation**: Traditional history rewinds discard intermediate versions. Forward rollback treats rollback as an explicit event (`Version + 1`), maintaining a complete, auditable lineage of configuration adjustments.
2. **Crash & Multi-Process Resilience**: POSIX advisory file locking coupled with atomic rename guarantees that a crash midway through snapshot creation or rollback never leaves `profiles.json` corrupted or half-written.
3. **Operational Confidence**: Operators can fearlessly experiment with advanced sync flags, knowing any configuration error can be reverted with a single click.

---

## Consequences

### Positive
- Instant recovery from configuration mistakes without manual file editing or daemon restarts.
- Full provenance and change attribution tracked alongside timestamps and descriptive mutation reasons.
- Concurrency isolation across concurrent API requests, background scheduler tasks, and CLI commands.

### Negative / Trade-offs
- Storage footprint of `profiles.json` grows proportionally with the number of mutations per profile. Store compaction or retention limits may be required for workloads with high modification frequency.
- Rollback restores profile configuration but does not revert physical filesystem changes executed during previous synchronization runs (reverting file mutations requires [ADR-008](ADR-008-WAL-Resilient-Interactive-Conflict-Review.md) backups).

---

## Compliance & Verification

- `internal/profiles/store_history_test.go` and `internal/profiles/service_test.go` verify history retrieval, invalid version rejection (`ErrVersionNotFound`), monotonic version numbering, and forward-rollback semantics.
- Automated test command: `go test -count=1 ./internal/profiles/... -run "TestProfileService_CRUDAndHistory|TestStore_LifecycleAndRollback"`.

---

## Related Principles

- [Product Principle 1: Safety Before Automation](../PRODUCT_PRINCIPLES.md#1-safety-before-automation)
- [Product Principle 2: Human Decision Authority](../PRODUCT_PRINCIPLES.md#2-human-decision-authority)
- [Engineering Principle 5: Atomic State Changes & Concurrency Control](../ENGINEERING_PRINCIPLES.md#5-atomic-state-changes--concurrency-control)

---

## Related ADRs

- [ADR-001: Profiles As Primary User Object](ADR-001-Profiles-As-Primary-User-Object.md)
- [ADR-004: Cryptographic Append-Only SQLite Audit Ledger](ADR-004-Immutable-Audit-Ledger.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-012: Model Context Protocol (MCP) AI Agent Governance & Blast-Radius Circuit Breakers](ADR-012-MCP-Agent-Tooling-And-Blast-Radius-Governance.md)
- [ADR-014: Profile Scheduler Concurrency Queue & Lifecycle Finite State Machine](ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md)

---

## Metadata

**Owner:** @maintainer

**Tags:** profiles, configuration, snapshots, rollback, persistence, atomicity

