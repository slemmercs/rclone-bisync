# Task Plan: v1.2.1 Audit & Defense-in-Depth Polish

## Goal
Eliminate residual Medium/Low audit findings across remote name validation, segment-aware path traversal, fail-closed canary checks, capability-confined deletion, nil/context guards, and thread-safe MCP config reads.

## Tasks

- [x] Task 1: Domain-Wide Remote Name Invariant & Segment-Aware Path Traversal (BUG-1, BUG-2)
  - **Scope**: `internal/profiles/{model.go,validation.go}`, `internal/server/{security_middleware.go,handlers_explorer.go,handlers_operations.go,handlers_integrity.go,config_update.go}`, `internal/mcp/{output.go,tools_profile.go,tools_explorer_ops.go,tools_explorer_delete.go}`, `internal/services/{crypt_service.go,hasher_service.go,dedupe_service.go}`, and unit tests.
  - **Verification**: `go test -race -count=1 ./internal/profiles/... ./internal/server/... ./internal/mcp/... ./internal/services/...`

- [x] Task 2: Fail-Closed Canary Checks, os.Root Local Deletion/Purge & SyncService.HandleAction Hardening (BUG-3, BUG-4)
  - **Scope**: `internal/services/{canary_service.go,explorer_ops.go,explorer_purge.go,sync_actions.go}` and unit tests (`canary_service_test.go`, `explorer_ops_test.go`, `sync_service_test.go`).
  - **Verification**: `go test -race -count=1 ./internal/services/...`

- [x] Task 3: Thread-Safe MCP Config Reads, Strict Remote JSON Decoding & Full Gate Check (BUG-5)
  - **Scope**: `internal/mcp/{server.go,tools_explorer_ops.go,tools_read_compiler.go,tools_read_explorer.go}`, `internal/server/{handlers_remotes_mgmt.go,handlers_virtual_remotes.go}`, `config/rc-secrets.env.example`, and preflight validation (`./scripts/check.sh all`).
  - **Verification**: `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all`

## Status Updates

- 2026-12-16: Initialized branch `fix/v1.2.1-audit-polish` and canonical task plan in `docs/roadmap/task_plan.md`. Removed root duplicate plans.
- 2026-12-16: Completed Task 1 (`BUG-1`, `BUG-2`). Enforced remote name invariants in `profiles.Profile.Validate()` and `ValidateRemote`, moved `ProviderLabels` to `internal/models` to break import cycle, standardized cross-platform segment-aware `hasPathTraversal` across HTTP handlers, MCP tools, and overlay services, and verified all tests pass under `-race`.
- 2026-12-16: Completed Task 2 (`BUG-3`, `BUG-4`). Implemented fail-closed canary checks on non-`os.ErrNotExist` errors, converted local deletion and purge to capability-confined `os.Root` (`root.Remove` / `root.RemoveAll`), added `s.Config` and `s.Client` nil guards, protected `force_sync` with `HasBlockingReview`, and propagated `context.Context` to systemd commands.
- 2026-12-16: Completed Task 3 (`BUG-5`). Switched MCP direct container config reads to thread-safe `GetConfig()`, enforced strict `decodeJSONBody` on remote and virtual-remote endpoints, added `DisallowUnknownFields` to `HasherWrapRequest.UnmarshalJSON`, documented `# DASHBOARD_API_KEY=` in `config/rc-secrets.env.example`, and verified all 8 quality gates pass via `./scripts/check.sh all`.

