# Task Plan: Codify Subsystem ADRs 015-019 (Issue #107)

## Goal

Codify Architecture Decision Records (ADRs 015 through 019) for undocumented implemented production subsystems (Secret Lifecycle, Configuration Snapshots, Overlay Topology, Upload Dock, Go AST Codegen & CI Gates) and update all documentation registries and cross-references.

## Tasks

- [x] Task 1: Draft ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle
  - **Scope**: `docs/architecture/adr/ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 2: Draft ADR-016: Configuration Snapshots & One-Click Rollback
  - **Scope**: `docs/architecture/adr/ADR-016-Configuration-Snapshots-And-One-Click-Rollback.md`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 3: Draft ADR-017: Virtual Remote Overlay Topology & Incompatibility Guards
  - **Scope**: `docs/architecture/adr/ADR-017-Virtual-Remote-Overlay-Topology-And-Incompatibility-Guards.md`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 4: Draft ADR-018: Non-Blocking Upload Dock & Explorer Out-of-Band I/O
  - **Scope**: `docs/architecture/adr/ADR-018-Non-Blocking-Upload-Dock-And-Explorer-Out-Of-Band-IO.md`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 5: Draft ADR-019: Go AST Contract Generation & CI Quality Gates
  - **Scope**: `docs/architecture/adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 6: Update ADR registry, Design registry, and cross-links across existing ADRs
  - **Scope**: `docs/architecture/adr/README.md`, `docs/design/README.md`, `docs/architecture/adr/ADR-001...`
  - **Verification**: `./scripts/check.sh fmt`

- [x] Task 7: Full repository quality gate verification
  - **Scope**: Entire repository (`./scripts/check.sh all`)
  - **Verification**: `./scripts/check.sh all`

## Status Updates

- 2026-12-04: Completed Task 7. Executed full repository quality gate `./scripts/check.sh all` (all 7/7 checks passed cleanly including fmt, vet, lint, test with race detection, coverage >80%, LOC limits, and static binary build).
- 2026-12-04: Completed Task 6. Updated ADR registry in `docs/architecture/adr/README.md`, Design Specifications registry in `docs/design/README.md`, and cross-links in `ADR-001` and `ADR-002` to encompass ADR-015 through ADR-019. Verified file existence and `./scripts/check.sh fmt`.
- 2026-12-04: Completed Task 5. Drafted ADR-019 documenting Go AST parsing, TypeScript contract generation, markdown doc rendering, and the native 8-stage Go CI quality gate engine (`cmd/check`). Verified via `./scripts/check.sh fmt` and `go test -count=1 ./cmd/gendocs/... ./cmd/check/...`.
- 2026-12-04: Completed Task 4. Drafted ADR-018 documenting the non-blocking upload dock, out-of-band I/O decoupling, SyncStatusChecker sync conflict guard, waiting_for_sync status lifecycle, and background progress tracking. Verified via `./scripts/check.sh fmt` and `go test -count=1 ./internal/services/... -run "TestUploadDock"`.
- 2026-12-04: Completed Task 3. Drafted ADR-017 documenting the canonical Base -> Crypt -> Hasher overlay topology, double-encryption prevention, persistent BoltDB cache directory allocation, and bisync incompatibility guards for union/combine remotes. Verified via `./scripts/check.sh fmt`.
- 2026-12-04: Completed Task 2. Drafted ADR-016 documenting configuration snapshots, forward-commit rollback semantics, POSIX file lock isolation, and zero-downtime hot restore. Verified via `./scripts/check.sh fmt` and `go test -count=1 ./internal/profiles/... -run "TestProfileService_CRUDAndHistory|TestStore_LifecycleAndRollback"`.
- 2026-12-04: Completed Task 1. Drafted ADR-015 documenting Rclone RCD supervision, rc-secrets.env permission confinement, atomic secret updates, and deep secret redaction. Verified via `./scripts/check.sh fmt` and `go test -count=1 ./internal/config/... ./internal/core/security/...`.
- 2026-12-04: Initialized implementation plan and task execution plan for Issue #107.



