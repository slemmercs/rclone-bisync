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

- [x] Task 4: Core Engine, Jail Confinement & Compiler Input Hardening (SEC-01, SEC-05, SEC-06)
  - **Scope**: `internal/services/explorer_jail.go`, `internal/services/explorer_service.go`, `internal/services/explorer_download.go`, `internal/services/explorer_preview.go`, `internal/services/explorer_ops.go`, `internal/services/explorer_mkdir.go`, `internal/services/explorer_move.go`, `internal/services/explorer_copy.go`, `internal/core/compiler/compiler.go`, `internal/core/security/ticket.go`, `internal/services/explorer_service_test.go`, `internal/core/compiler/compiler_test.go`
  - **Verification**: `go test -count=1 -v ./internal/services/... -run "TestExplorer"` && `go test -count=1 -v ./internal/core/compiler/...` && `go test -count=1 -v ./internal/core/security/...`

- [x] Task 5: Secret Redaction & Log Token Elimination (SEC-04)
  - **Scope**: `internal/engine/runner/runner_resync_preview.go`, `internal/core/logger/redact.go`, `internal/core/logger/redact_test.go`
  - **Verification**: `go test -count=1 -v ./internal/core/logger/...`

- [x] Task 6: REST Confirmation Handshake & Vue Frontend Integration (SEC-02, SEC-03)
  - **Scope**: `internal/models/api.go`, `internal/server/handlers_sync.go`, `internal/server/handlers_explorer.go`, `internal/server/handlers_dedupe.go`, `internal/server/handlers_audit.go`, `internal/server/handlers_remotes_mgmt.go`, `internal/services/sync_actions.go`, `dashboard/frontend/src/stores/explorer.ts`, `dashboard/frontend/src/stores/dedupe.ts`, `dashboard/frontend/src/stores/audit.ts`, `dashboard/frontend/src/stores/remotes.ts`, `internal/server/handlers_explorer_test.go`, `internal/server/handlers_audit_test.go`, `internal/server/handlers_dedupe_test.go`, `internal/server/handlers_profiles_sync_test.go`
  - **Verification**: `go test -count=1 -v ./internal/server/...`

- [x] Task 7: Codify Prioritized Negative Regression Tests & Full Quality Gate (SEC-P1-01 to SEC-P4-02)
  - **Scope**: `tests/integration/security_regression_test.go`
  - **Verification**: `go test -count=1 -v ./tests/integration/... -run TestSecurity` && `./scripts/check.sh`

## Status Updates

- 2026-12-20: Completed Task 7 (Codify Prioritized Negative Regression Tests & Full Quality Gate). Codified negative regression test cases SEC-P1-01 through SEC-P4-02 in `tests/integration/security_regression_test.go`:
  - SEC-P1-01: Colon-prefixed on-the-fly backend jail escape (`:local:/etc`, `:local:`, `:s3:`) rejected across all Explorer operations.
  - SEC-P1-02: URL-encoded traversal sequences (`%2e%2e`, `%2f`, `%252e%252e`) decoded and rejected.
  - SEC-P1-03: Canary protection guard verified (RCLONE_TEST cannot be deleted via API).
  - SEC-P2-01: Destructive REST endpoints (`/api/browse/delete`, `/api/remotes/dedupe`, `/api/audit/reset`, `DELETE /api/remotes/{name}`) require two-step confirmation tickets and fail closed on unconfirmed requests.
  - SEC-P2-02: Ticket target parameter binding verified (replay attack across different files/targets is strictly rejected).
  - SEC-P2-03: Single-use invariant and TTL expiry verified.
  - SEC-P3-01: Sensitive hex token redaction verified with keyword-anchored context while keeping commit SHAs and HTTP status codes unmasked.
  - SEC-P4-01: Compiler input sanitization verified against control characters and backslashes in backend strings.
  - SEC-P4-02: Cryptographic ticket entropy (32 hex characters, zero collisions across 100 samples) and strict parameter validation verified.
  - Full `./scripts/check.sh` passed with 8/8 quality gates clean.
- 2026-12-20: Completed Task 6 (REST Confirmation Handshake & Vue Frontend Integration). Wired TicketManager into Server and enforced two-step confirmation tickets across all destructive REST endpoints (`/api/browse/delete`, `/api/remotes/dedupe`, `/api/audit/reset`, `DELETE /api/remotes/{name}`, and `/api/action` resync). Tickets are strictly bound to canonical action and target parameters to eliminate replay attacks. Stripped `ConfirmResync` from `ActionRequest` and verified that payload injection is rejected with 400 Bad Request. Updated frontend stores (`explorer.ts`, `dedupe.ts`, `audit.ts`, `remotes.ts`) to transparently handle the two-step handshake without double-prompting the user. Re-generated TypeScript contracts and built frontend assets. All backend server tests and 114 frontend vitest suites passed.
- 2026-12-20: Completed Task 5 (Secret Redaction & Log Token Elimination). Eliminated partial token prefix emissions (`tokenID[:8] + "..."`) in `runner_resync_preview.go` to prevent confirmation token leakage. Updated `redact.go` regex patterns to match short/partial confirmation hex tokens and tickets ({6,}) while strictly preserving keyword context anchors (`\b(?:resync|review|confirmation|safety)\s+token\s+`) so normal Git commit SHAs, HTTP status codes, and checksums are not masked. Verified with comprehensive unit tests in `internal/core/logger`.
- 2026-12-20: Completed Task 4 (Core Engine, Jail Confinement & Compiler Input Hardening). Patched `IsLocalRemote` and `ResolveLocalJailPath` to intercept colon-prefixed on-the-fly backends (`:local:/etc`, `:local:`), normalize `local:`, and unescape URL-encoded traversals (`%2e%2e`, `%2f`). Added defense-in-depth colon-prefix checks across Explorer service handlers. Sanitized `TypeBackendStr` in `compiler.go` against backslashes and control characters. Updated `TicketManager.CreateTicketWithTTL` to fail closed on `rand.Read` error. Verified via unit test suites across `services`, `compiler`, and `security`.
- 2026-12-20: Initialized plan from implementation_plan.md for 3-stage security hardening.
- 2026-12-20: Completed Task 1 (API Gate & Perimeter Hardening). Stripped `ConfirmResync` from `handlers_profiles_sync.go` and enforced `opts.ConfirmResync = false` for API handlers so live resync strictly requires `ConfirmationToken`. Removed `example.com` and `*.example.com` from production Host header whitelists in `security_middleware.go` and `sse_security.go`. Updated tests and added negative verification asserting that `confirm_resync: true` payload injection without a token is rejected. Verified via `go test -count=1 ./internal/server/...` and `go test -count=1 ./internal/mcp/...`.
- 2026-12-20: Completed Task 2 (Filesystem Jail & Compiler Input Validation). Enforced `IsLocalRemote` and `ResolveLocalJailPath` across all Explorer operations (BrowsePath, DownloadStream, PreviewItem, DeleteItem, UploadFile, MakeDir, MoveItem, CopyItem), closing the local-remote jail escape vulnerability (BUG-2). Sanitized `TypeBackendStr` against quotes, colons, and control characters to prevent connection string option breakouts, and confined `--filters-file` against path traversal (BUG-3). Verified with unit tests in `internal/services` and `internal/core/compiler`.
- 2026-12-20: Completed Task 3 (Token Redaction & Security Regression Suite). Masked confirmation ticket token strings in `runner_resync_preview.go` to prevent raw plaintext leaks in warning logs (BUG-4). Added regex redaction rules in `internal/core/logger/redact.go` for confirmation tokens and tickets in prose and JSON fields. Codified negative security regression tests in `tests/integration/security_regression_test.go` covering API confirm_resync injection, Host header rebinding, Explorer remote jail traversal, compiler backend breakout, filters-file traversal, and secret log redaction. All 8/8 stages in `./scripts/check.sh` passed.



