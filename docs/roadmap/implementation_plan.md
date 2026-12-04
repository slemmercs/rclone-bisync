# Implementation Plan: Codify Subsystem ADRs 015-019 (Issue #107)

## Proposed Changes

Codify Architecture Decision Records (ADRs 015 through 019) for implemented production subsystems to reconcile undocumented architecture with the codebase:

1. **`ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle`**:
   - Subsystem: `internal/config/secrets.go`, `internal/server/`, `rc-secrets.env`, `rclone.conf` encryption at rest, automated unlock/restart workflows.
   - Core invariants: Atomic file replacement with POSIX `0600` permissions (`.tmp.<pid>` + `os.Rename`), zero secret leakage in logs, separation of public daemon configs (`bisync.env`) from encrypted secrets (`rc-secrets.env`), background unlock via `RCLONE_CONFIG_PASS`.

2. **`ADR-016: Configuration Snapshots & One-Click Rollback`**:
   - Subsystem: `internal/profiles/store_history.go`, `internal/profiles/store.go`, `internal/server/handlers_profiles.go`, `ProfileHistoryTab.vue`.
   - Core invariants: Versioned immutable JSON snapshots archived upon every profile mutation, monotonic version increments (`Version + 1`), advisory POSIX file locks protecting history persistence, one-click REST rollback restoring past state without daemon restarts.

3. **`ADR-017: Virtual Remote Overlay Topology & Incompatibility Guards`**:
   - Subsystem: `internal/services/remotes.go`, `ViewRemotes.vue`, `ModalCryptWrap.vue`, `ModalHasherManager.vue`, `WizardStepConfigure.vue`.
   - Core invariants: Canonical overlay stacking order (`Base -> Base_crypt -> Base_crypt_hasher`), local BoltDB checksum caching (`RCLONE_CACHE_DIR`), double-encryption prevention, bisync incompatibility guards rejecting `union` and `combine` backends for bidirectional sync.

4. **`ADR-018: Non-Blocking Upload Dock & Explorer Out-of-Band I/O`**:
   - Subsystem: `internal/services/upload_dock.go`, `internal/services/explorer_preview.go`, `ModalUploadDock.vue`, `ModalCompare.vue`.
   - Core invariants: Decoupling out-of-band exploratory operations (hash comparison, public link generation, manual transfers) from the profile `SyncFSM`, concurrency control deferring active uploads (`waiting_for_sync`) during sync execution, strict path-confinement jail enforcement on local targets.

5. **`ADR-019: Go AST Contract Generation & CI Quality Gates`**:
   - Subsystem: `cmd/gendocs/`, `cmd/check/`, `scripts/check.sh`, `internal/models/`.
   - Core invariants: Go AST parsing as single source of truth for TypeScript types (`models.gen.ts`) and Markdown documentation (`technical-reference.md`), strict 7-stage pre-flight quality gate enforcing formatting, licenses (`THIRD_PARTY_LICENSES.md`), template security, CVE scanning, and linting.

6. **Registry & Cross-Link Updates**:
   - Update `docs/architecture/adr/README.md` to register ADR-015 through ADR-019.
   - Update `docs/design/README.md` to map design specifications to governing ADRs 015-019.
   - Cross-link related ADRs (`ADR-001`, `ADR-002`, `ADR-004`, `ADR-006`, `ADR-011`).

### Affected Components & Packages

- `docs/architecture/adr/ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md` (new)
- `docs/architecture/adr/ADR-016-Configuration-Snapshots-And-One-Click-Rollback.md` (new)
- `docs/architecture/adr/ADR-017-Virtual-Remote-Overlay-Topology-And-Incompatibility-Guards.md` (new)
- `docs/architecture/adr/ADR-018-Non-Blocking-Upload-Dock-And-Explorer-Out-Of-Band-IO.md` (new)
- `docs/architecture/adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md` (new)
- `docs/architecture/adr/README.md` (registry update)
- `docs/design/README.md` (cross-link update)
- `docs/architecture/adr/ADR-001-Profiles-As-Primary-User-Object.md` (cross-link)
- `docs/architecture/adr/ADR-002-Rclone-As-Source-Of-Truth.md` (cross-link)
- `docs/architecture/adr/ADR-004-Immutable-Audit-Ledger.md` (cross-link)
- `docs/architecture/adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md` (cross-link)
- `docs/architecture/adr/ADR-011-Modern-Frontend-Component-Architecture-And-Precompiled-Single-Binary.md` (cross-link)

### Safety & Error Handling

- Documentation-only updates. Validated against `./scripts/check.sh all` (all 7 quality stages, markdown linting, link checking).

## Verification Plan

- Full repo quality verification via `./scripts/check.sh all`.
- Verification of ADR template conformity, Markdown linting, and internal link integrity.

