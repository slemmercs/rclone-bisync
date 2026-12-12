# Implementation Plan: Control-Plane Safety Gates & Integrity Suite (Issue #100)

## Proposed Changes

Implement a service-layer enforced safety gate for `--resync` operations, an asynchronous post-sync deep integrity verification engine (`operations/check` / `cryptcheck`), and an interactive filter & exclude rule simulator across the Go domain layer, REST API, MCP AI Agent server, CLI (`--confirm-resync`), and Vue 3 Cockpit SPA.

### Affected Components & Packages

- `internal/core/security`: Shared `TicketManager` and cryptographically secure TTL ticket authority (with custom duration support).
- `internal/mcp`: Alias confirmation ticket types to `internal/core/security` maintaining 100% backward compatibility.
- `internal/models`: Add `internal/models/integrity.go` defining DTOs for resync gates, integrity verification, and filter simulation.
- `internal/audit`: Add `INTEGRITY_VERIFIED` and `INTEGRITY_DRIFT_DETECTED` to audit taxonomy.
- `internal/core/client`: Add `TriggerIntegrityCheck` for `POST /operations/check?_async=true` with `crypt` remote detection.
- `internal/profiles`: Add `SafetySettings.DeepVerifyAfterSync`, `SyncOptions.ConfirmationToken`, `SyncOptions.ConfirmResync`, and `resync_gate.go` in `ProfileService`.
- `internal/engine/runner`: Parse dry-run resync differences into review candidates and post-sync deep verify triggering.
- `internal/services`: Add `IntegrityService` (`internal/services/integrity_service.go`) and `FilterSimulatorService` (`internal/services/filter_simulator.go`).
- `internal/app`: Wire `TicketManager`, `IntegrityService`, and `FilterSimulatorService` into `Container`.
- `internal/server`: Register integrity verification, filter simulation, and resync preview endpoints; gate unconfirmed resync calls.
- `internal/mcp`: Add `bisync_verify_integrity` and `bisync_simulate_filters` tools.
- `main.go`: Add `--confirm-resync` flag to `sync` subcommand.
- `cmd/gendocs`: Update TypeScript generator if necessary and regenerate frontend AST models (`models.gen.ts`).
- `dashboard/frontend/src`: Add `FilterSimulatorPanel.vue`, `ModalIntegrityVerify.vue`, and update `ConflictReviewModal.vue`.

### Technical Strategy & Data Flow

- **Option 4 Architecture**: Domain-level safety enforcement. Any request with `resync=true` (unless `dryRun=true` or authorized via `ConfirmationToken` / `ConfirmResync`) is intercepted by `ProfileService.TriggerSyncWithOptions`.
- **Zero-Delta vs Diff Review**: When the pre-sync dry-run baseline check produces 0 diffs, issue a 15-minute affirmative confirmation token (`ZeroDelta: true`). When differences are detected, create a `RESYNC_BASELINE` review session so operators can inspect candidate transfers before execution.
- **Deep Integrity Audit**: Calls `POST /operations/check?_async=true` (passing `"crypt": true` when targeting encrypted remotes) and polls status until completion, appending results to `audit_ledger.db`.
- **Filter Simulator**: Pure-Go Rclone filter/exclude compiler and evaluator testing against directory listings without modifying the remote.

### Safety & Error Handling

- Strict 400 LOC file length enforcement (`cmd/check`).
- POSIX flock advisory isolation and atomic writes.
- All mutating operations audited in SQLite tamper-evident ledger.
- Local filesystem path containment jails (`filepath.Rel`).

## Verification Plan

- Unit tests: AAA tests with `httptest.NewServer` for `IntegrityService`, `FilterSimulatorService`, and `resync_gate`.
- Contract tests: AST model parity verified via `cmd/check -contracts` and `cmd/gendocs`.
- Frontend tests: `npm run type-check` and `npm run build`.
- Pre-flight quality gates: `./scripts/check.sh all` (all 8 stages clean).

