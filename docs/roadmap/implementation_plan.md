# Implementation Plan: Subsystem Security Hardening & Regression Suite

## Proposed Changes

Implement a 3-stage security hardening suite closing critical entry points across the HTTP API, local filesystem jails, Rclone RC argument compilation, secret hygiene in logging, and negative security regression tests.

### Affected Components & Packages

#### Issue 1: API Gate & Perimeter Hardening (BUG-1, BUG-5, BUG-6)
- `internal/server/handlers_profiles_sync.go`: Remove `ConfirmResync` from HTTP JSON request binding; unconditionally enforce `opts.ConfirmResync = false` for API callers so live resync strictly requires `ConfirmationToken`.
- `internal/server/handlers_sync.go`: Enforce `opts.ConfirmResync = false` for `/api/action`.
- `internal/server/security_middleware.go`: Remove `example.com` and `*.example.com` from production `isAllowedHost`.
- `internal/mcp/sse_security.go`: Remove `example.com` and `*.example.com` from `isAllowedMCPHostname`.
- `internal/server/handlers_review.go`: Require confirmation token for `POST /api/review/execute` when mutations/deletions are present.
- `internal/server/server_test.go`: Move `example.com` to `disallowedHosts`.
- `internal/server/handlers_profiles_sync_test.go`: Update tests to use `IssueResyncToken` and verify rejection of `confirm_resync: true` bypass attempts.
- `internal/server/handlers_profiles_test.go`: Update tests to use `IssueResyncToken`.

#### Issue 2: Filesystem Jail & Compiler Input Validation (BUG-2, BUG-3)
- `internal/services/explorer_service.go`, `explorer_download.go`, `explorer_preview.go`: Inspect `remote`. If it starts with `/`, `.`, or `~`, strictly jail within `LocalBase` via `IsLocalPathJailed` rather than routing to `client.RcloneClient`.
- `internal/core/compiler/compiler.go`: Sanitize `TypeBackendStr` inputs against unescaped quotes, commas, colons, and control characters to prevent connection string breakout.
- `internal/core/compiler/payload.go`: Confine `--filters-file` path.

#### Issue 3: Token Redaction & Ephemeral Regression Suite (BUG-4 + Negative Tests)
- `internal/engine/runner/runner_resync_preview.go`: Redact confirmation tokens in logged preview outcomes.
- `internal/core/logger/redact.go`: Add regex pattern for 32-character hex tokens.
- `internal/core/security/ticket.go`: Fail closed if `rand.Read` fails; remove predictable `time.Now().UnixNano()` fallback.
- `tests/integration/security_regression_test.go`: Codify negative security tests SEC-P1-01 through SEC-P3-04 against `startRcloneSandbox`.

### Safety & Error Handling
- Retain `--confirm-resync` as a CLI-only flag (`main.go`) for operators on the terminal.
- Disallow untrusted HTTP requests from bypassing live resync preview barriers.
- Fail closed across all compiler options and ticket generation routines.

## Verification Plan
- Unit tests: `go test -count=1 -v ./internal/server/... -run "TestHandler_ProfileSync|TestAllowedHost"`
- MCP tests: `go test -count=1 -v ./internal/mcp/... -run "TestSSESecurity"`
- Full pre-flight quality check: `./scripts/check.sh`



