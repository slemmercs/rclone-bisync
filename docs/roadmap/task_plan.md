# Task Plan: Architecture Review Hardening (P1–P3)

**Issue**: #215

## Goal
Resolve P1–P3 findings from the software architecture review (config live-reload safety & MCP flag precedence, shutdown-safe deferred transfer triggers, and API handler consistency).

## Tasks

- [x] Task 1: Fix MCP CLI flag precedence & diagnostics `currentConfig()` reads
  - **Scope**: `main.go`, `main_test.go`, `internal/server/handlers_diagnostics.go`
  - **Verification**: `go test -race -count=1 . ./internal/server -run 'TestResolveMCPAddr|TestDiagnostics'`

- [x] Task 2: Use `atomic.Pointer[config.Config]` in `Container` & deduplicate `Server` config propagation
  - **Scope**: `internal/app/container.go`, `internal/server/server.go`, `internal/app/container_test.go`
  - **Verification**: `go test -race -count=1 ./internal/app ./internal/server -run 'TestContainer|TestConfig'`

- [x] Task 3: Replace detached `CheckDeferredJobs` goroutine with lifecycle-managed trigger
  - **Scope**: `internal/transfer/orchestrator.go`, `internal/app/container_profiles.go`, `internal/transfer/transfer_test.go`
  - **Verification**: `go test -race -count=1 ./internal/transfer ./internal/app`

- [x] Task 4: Standardize handler JSON decoding, actor attribution, and error redaction
  - **Scope**: `internal/server/config_update.go`, `internal/server/handlers_transfer.go`, `internal/server/handlers_backup.go`, tests
  - **Verification**: `go test -race -count=1 ./internal/server -run 'TestConfig|TestTransfer|TestBackup'`

- [x] Task 5: Full quality gate & PR preparation
  - **Scope**: Full repo check
  - **Verification**: `./scripts/check.sh -race`

## Status Updates

- 2026-12-23: Created issue #215 and initialized plan from software architecture review.
- 2026-12-23: Completed Task 1 (MCP CLI flag precedence + diagnostics `currentConfig()` reads); verified with `go test -race -count=1 . ./internal/server -run 'TestResolveMCPAddr|TestDiagnostics'`.
- 2026-12-23: Completed Task 2 (`atomic.Pointer[config.Config]` in `Container`, deduplicated `propagateConfigLocked`, logged `NewContainer` errors); verified with `go test -race -count=1 ./internal/app ./internal/server -run 'TestContainer|TestConfig|TestPropagateConfigLocked'`.
- 2026-12-23: Completed Task 3 (coalesced `SignalDeferredCheck` loop owned by `transfer.Orchestrator` and drained in `Close()`); verified with `go test -race -count=1 ./internal/transfer ./internal/app`.
- 2026-12-23: Completed Task 4 (reused `decodeJSONBody` in config update, wired `security.ActorFromContext` in transfer handlers, standardized `writeJSONError` + `logger.RedactString` + `currentConfig()` in transfer/backup handlers); verified with `go test -race -count=1 ./internal/server -run 'TestConfig|TestTransfer|TestBackup'`.
- 2026-12-23: Completed Task 5 (full quality gate `./scripts/check.sh -race` passed 8/8); branch ready for PR.
