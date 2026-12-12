# Task Plan: Control-Plane Safety Gates & Integrity Suite (Issue #100)

## Goal
Implement service-layer safety enforcement for `--resync`, automated post-sync deep integrity checks (`operations/check` / `cryptcheck`), and interactive filter/exclude rule simulation across the Go backend, REST API, MCP server, CLI (`--confirm-resync`), and Vue 3 Cockpit UI.

## Tasks

- [x] Task 1: Shared Confirmation Ticket Authority & Domain Contracts
  - **Scope**: `internal/core/security/ticket.go`, `internal/core/security/ticket_test.go`, `internal/mcp/confirmation.go`, `internal/models/integrity.go`, `internal/models/review.go`, `internal/audit/taxonomy.go`, `internal/profiles/model.go`
  - **Verification**: `go test -v -race ./internal/core/security/... ./internal/mcp/... ./internal/audit/...`

- [x] Task 2: Service-Layer Pre-Sync `--resync` Baseline Diff Gate & CLI Flag
  - **Scope**: `internal/profiles/resync_gate.go`, `internal/profiles/resync_gate_test.go`, `internal/profiles/service.go`, `internal/profiles/scheduler.go`, `internal/engine/runner/runner.go`, `internal/engine/runner/runner_handlers.go`, `main.go`
  - **Verification**: `go test -v -race ./internal/profiles/... ./internal/engine/runner/...`

- [x] Task 3: Post-Sync Deep Integrity Verification Engine (`operations/check`)
  - **Scope**: `internal/core/client/operations.go`, `internal/services/integrity_service.go`, `internal/services/integrity_service_test.go`, `internal/engine/runner/runner.go`
  - **Verification**: `go test -v -race ./internal/core/client/... ./internal/services/... -run TestIntegrity`

- [x] Task 4: Filter & Exclude Rule Simulator Service
  - **Scope**: `internal/services/filter_simulator.go`, `internal/services/filter_simulator_test.go`
  - **Verification**: `go test -v -race ./internal/services/... -run TestFilterSimulator`

- [x] Task 5: REST Endpoints, MCP Tools & AST Contract Generation
  - **Scope**: `internal/app/container.go`, `internal/server/handlers_integrity.go`, `internal/server/handlers_integrity_test.go`, `internal/server/routes.go`, `internal/server/handlers_profiles.go`, `internal/server/handlers_sync.go`, `internal/server/handlers_review.go`, `internal/mcp/tools_integrity.go`, `internal/mcp/tools_integrity_test.go`, `internal/mcp/tools_write.go`, `cmd/gendocs/ts_generator.go`
  - **Verification**: `go test -v -race ./internal/server/... ./internal/mcp/... && go run ./cmd/gendocs && go run ./cmd/check contracts`

- [x] Task 6: Vue 3 Cockpit UI Integration & Pre-Compiled Bundle
  - **Scope**: `dashboard/frontend/src/components/ConflictReviewModal.vue`, `dashboard/frontend/src/components/profiles/FilterSimulatorPanel.vue`, `dashboard/frontend/src/components/profiles/ProfileFormTab.vue`, `dashboard/frontend/src/components/ModalIntegrityVerify.vue`, `dashboard/frontend/src/components/header/HeaderActionToolbar.vue`, `dashboard/frontend/src/components/fleet/FleetProfileCard.vue`, `dashboard/frontend/src/App.vue`, `dashboard/frontend/dist/*`
  - **Verification**: `npm --prefix dashboard/frontend run type-check && npm --prefix dashboard/frontend run build && ./scripts/check.sh all`

## Status Updates

- 2026-12-12: Completed Task 2. Implemented service-layer resync safety gate (`internal/profiles/resync_gate.go`) with automated dry-run downgrade and token validation, added `--confirm-resync` flag to CLI (`main.go`), wired ticket manager to `ProfileService` and `SyncRunner`, handled zero-delta fast-track and diff candidate extraction in `runner_handlers.go`, and verified all unit tests with race detection.

- 2026-12-12: Completed Task 3. Added `TriggerCheck` to `internal/core/client/operations.go`, implemented `IntegrityService` in `internal/services/integrity_service.go` supporting `operations/check` with crypt remote detection and audit ledger events (`INTEGRITY_VERIFIED` / `INTEGRITY_DRIFT_DETECTED`), wired `IntegrityVerifier` in `internal/engine/runner/runner.go` and `internal/app/container.go` to support automated post-sync checks when `DeepVerifyAfterSync` is enabled, and added full unit tests with race detection.
- 2026-12-12: Completed Task 4. Implemented `FilterSimulatorService` in `internal/services/filter_simulator.go` with pure-Go Rclone glob-to-regex compilation (supporting `+`, `-`, `!`, rooted paths, dir matching, brace expansion), canary protection skipping, local & remote directory simulation with safe path confinement, wired `FilterSimulatorService` in `internal/app/container.go`, and added unit tests in `internal/services/filter_simulator_test.go` with race detection.
- 2026-12-12: Completed Task 5. Registered REST endpoints in `internal/server/handlers_integrity.go` and `internal/server/routes.go` (`POST/GET /api/profiles/{id}/verify`, `POST /api/profiles/{id}/filters/simulate`, `POST /api/filters/simulate`, `POST /api/profiles/{id}/resync/preview`), updated `handleAction` and `handleProfileSync` to support `ConfirmationToken`/`ConfirmResync` and gracefully surface `resync_preview_required` gate responses, registered MCP tools `bisync_verify_integrity` and `bisync_simulate_filters` in `internal/mcp/tools_integrity.go`, updated `tools_write.go` to forward confirmations to the resync gate, regenerated TypeScript AST models (`models.gen.ts`), and verified all test suites with race detection and contract guards.

- 2026-12-12: Completed Task 6. Implemented interactive filter rule simulator panel (`FilterSimulatorPanel.vue`), parity and cryptcheck verification modal (`ModalIntegrityVerify.vue`), updated `ConflictReviewModal.vue` to support `RESYNC_BASELINE` preview sessions, wired `deep_verify_after_sync` and filter testing in `ProfileFormTab.vue`, added integrity verification triggers in `HeaderActionToolbar.vue` and `FleetProfileCard.vue`, integrated into `App.vue`, built the production distribution bundle, and passed all 8 stages of `./scripts/check.sh all`.



- 2026-12-12: Completed Task 1. Extracted and promoted shared `TicketManager` to `internal/core/security/ticket.go`, aliased `internal/mcp/confirmation.go` to security primitives, added DTOs in `internal/models/integrity.go`, extended `ReviewSession` and `SafetySettings`, added integrity audit actions, and generated AST TypeScript models without contract drift.

- 2026-12-12: Initialized plan from implementation_plan.md for Issue #100.









