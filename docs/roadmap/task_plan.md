# Task Plan: Subsystem Security Hardening & Regression Suite

## Goal
Implement a 3-stage security hardening suite closing critical entry points across the HTTP API, local filesystem jails, Rclone RC argument compilation, secret hygiene in logging, and negative security regression tests.

## Tasks

- [x] Task 1: API Gate & Perimeter Hardening (BUG-1, BUG-5, BUG-6)
  - **Scope**: `internal/server/handlers_profiles_sync.go`, `internal/server/handlers_sync.go`, `internal/server/security_middleware.go`, `internal/mcp/sse_security.go`, `internal/server/handlers_review.go`, `internal/server/server_test.go`, `internal/server/handlers_profiles_sync_test.go`, `internal/server/handlers_profiles_test.go`
  - **Verification**: `go test -count=1 -v ./internal/server/... -run "TestHandler_ProfileSync|TestAllowedHost|TestReview"` && `go test -count=1 -v ./internal/mcp/... -run "TestSSESecurity"`

- [x] Task 2: Filesystem Jail & Compiler Input Validation (BUG-2, BUG-3)
  - **Scope**: `internal/services/explorer_service.go`, `internal/services/explorer_download.go`, `internal/services/explorer_preview.go`, `internal/services/explorer_ops.go`, `internal/services/explorer_mkdir.go`, `internal/services/explorer_move.go`, `internal/services/explorer_copy.go`, `internal/services/explorer_jail.go`, `internal/core/compiler/compiler.go`, `internal/core/compiler/payload.go`
  - **Verification**: `go test -count=1 -v ./internal/services/... -run "TestExplorer"` && `go test -count=1 -v ./internal/core/compiler/...`

- [x] Task 3: Token Redaction & Security Regression Suite (BUG-4 + Negative Tests)
  - **Scope**: `internal/engine/runner/runner_resync_preview.go`, `internal/core/logger/redact.go`, `internal/core/security/ticket.go`, `tests/integration/security_regression_test.go`
  - **Verification**: `go test -count=1 -v ./internal/core/logger/...` && `go test -count=1 -v ./tests/integration/... -run TestSecurity`

## Status Updates

- 2026-12-20: Initialized plan from implementation_plan.md for 3-stage security hardening.
- 2026-12-20: Completed Task 1 (API Gate & Perimeter Hardening). Stripped `ConfirmResync` from `handlers_profiles_sync.go` and enforced `opts.ConfirmResync = false` for API handlers so live resync strictly requires `ConfirmationToken`. Removed `example.com` and `*.example.com` from production Host header whitelists in `security_middleware.go` and `sse_security.go`. Updated tests and added negative verification asserting that `confirm_resync: true` payload injection without a token is rejected. Verified via `go test -count=1 ./internal/server/...` and `go test -count=1 ./internal/mcp/...`.
- 2026-12-20: Completed Task 2 (Filesystem Jail & Compiler Input Validation). Enforced `IsLocalRemote` and `ResolveLocalJailPath` across all Explorer operations (BrowsePath, DownloadStream, PreviewItem, DeleteItem, UploadFile, MakeDir, MoveItem, CopyItem), closing the local-remote jail escape vulnerability (BUG-2). Sanitized `TypeBackendStr` against quotes, colons, and control characters to prevent connection string option breakouts, and confined `--filters-file` against path traversal (BUG-3). Verified with unit tests in `internal/services` and `internal/core/compiler`.
- 2026-12-20: Completed Task 3 (Token Redaction & Security Regression Suite). Masked confirmation ticket token strings in `runner_resync_preview.go` to prevent raw plaintext leaks in warning logs (BUG-4). Added regex redaction rules in `internal/core/logger/redact.go` for confirmation tokens and tickets in prose and JSON fields. Codified negative security regression tests in `tests/integration/security_regression_test.go` covering API confirm_resync injection, Host header rebinding, Explorer remote jail traversal, compiler backend breakout, filters-file traversal, and secret log redaction. All 8/8 stages in `./scripts/check.sh` passed.



