# Implementation Plan: Architecture Review Hardening (P1–P3)

**Issue**: #215

## Proposed Changes

Incremental, low-risk hardening addressing the medium/low findings from the software architecture review without changing external UX or breaking existing API contracts.

### Affected Components & Packages

- `main.go`: Default `--mcp-host` to `""` and `--mcp-port` to `0` so `bisync.env` values (`MCP_HOST`, `MCP_PORT`) take effect when CLI flags are omitted. Extract a tiny helper `resolveMCPAddr` for unit testability.
- `internal/app/container.go`: Add an `atomic.Pointer[config.Config]` snapshot helper / single config propagation path; eliminate duplicated fan-out boilerplate.
- `internal/app/container_profiles.go`: Replace detached `go orch.CheckDeferredJobs(context.Background())` with a non-blocking trigger on `TransferOrchestrator`.
- `internal/transfer/orchestrator.go`: Own a cancellable lifecycle context and coalesced buffered channel (size 1) for deferred-job checks, drained cleanly in `Close()`.
- `internal/server/server.go`: Delegate `propagateConfigLocked` to `Container.UpdateConfig` where available, and ensure `NewServerWithContainer` / `NewServer` do not silently discard container errors.
- `internal/server/handlers_diagnostics.go`: Replace direct `s.Config` reads with `s.currentConfig()`.
- `internal/server/config_update.go`: Replace duplicate `parseConfigUpdate` with `decodeJSONBody(w, r, &req)`.
- `internal/server/handlers_transfer.go`: Wire `security.ActorFromContext(r.Context())` (fallback `"dashboard-api"`) and standardize errors with `writeJSONError`.
- `internal/server/handlers_backup.go`: Standardize errors with `writeJSONError` and redact error strings via `logger.RedactString`.

### Technical Strategy & Data Flow

- **Config Snapshots**: `Container` stores the canonical `*config.Config` in `atomic.Pointer[config.Config]`. `GetConfig()` is lock-free and race-free across HTTP handlers, MCP tools, and background workers. `UpdateConfig(next)` swaps the pointer atomically and updates service pointers under lock during the transition (preserving existing struct fields).
- **Deferred Transfer Coalescing**: `TransferOrchestrator.NotifyStateChange()` sends a non-blocking signal into a 1-buffered channel. A single background goroutine owned by the orchestrator runs `CheckDeferredJobs(ctx)` and exits when `Close()` cancels `ctx` and waits on a `WaitGroup`.

### Safety & Error Handling

- Preserve `http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)` and `DisallowUnknownFields()` via `decodeJSONBody`.
- Ensure error responses in `handlers_backup.go` and `handlers_transfer.go` never leak raw secrets (`logger.RedactString`).
- Preserve existing HTTP status codes (e.g., `428 Precondition Required` for dry-run barrier failures in `handlers_transfer.go`).

## Verification Plan

- Targeted unit/race tests after each task (`go test -race -count=1 ./internal/...`).
- Regression tests for:
  - `main.go` MCP flag precedence over `bisync.env`.
  - Concurrent `UpdateConfig` + `GetConfig` race safety (`-race`).
  - `TransferOrchestrator.Close()` cleanly terminating pending deferred-job checks.
  - `handlers_transfer.go` actor attribution from context and error redaction.
- Full pre-commit gate: `./scripts/check.sh -race`.
