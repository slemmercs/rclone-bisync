# Implementation Plan: Subsystem Security Hardening & Remediation (SEC-01 through SEC-06)

## Proposed Changes

Remediate security audit findings across filesystem jail boundaries, compiler option parsing, cryptographic tickets, secret log redaction, REST API confirmation gates, and frontend two-step handshakes.

### Affected Components & Packages

#### Module 1: Filesystem Jail & Compiler Hardening (SEC-01, SEC-05, SEC-06)
- `internal/services/explorer_jail.go`: Enforce that `IsLocalRemote` and `ResolveLocalJailPath` intercept and reject any remote starting with `:` (`:local:/etc`, `:local:`), normalize `local:`, and unescape URL-encoded traversals.
- `internal/services/explorer_service.go`, `explorer_download.go`, `explorer_preview.go`, `explorer_ops.go`, `explorer_mkdir.go`, `explorer_move.go`, `explorer_copy.go`: Defense-in-depth rejection for colon-prefixed remotes.
- `internal/core/compiler/compiler.go`: Sanitize `TypeBackendStr` to reject backslashes `\` and ASCII control characters (`< 0x20`, `0x7f`) to prevent quote escaping and injection.
- `internal/core/security/ticket.go`: Remove predictable `UnixNano` fallback in `CreateTicketWithTTL`; fail closed on `rand.Read` error.

#### Module 2: Secret Hygiene & Redaction (SEC-04)
- `internal/engine/runner/runner_resync_preview.go`: Cease emitting partial token prefixes (`tokenID[:8] + "..."`) in log output.
- `internal/core/logger/redact.go`: Expand regex patterns to match short/partial token prefixes (`[0-9a-fA-F]{6,}`).

#### Module 3: REST Confirmation Handshake & Frontend Store Parity (SEC-02, SEC-03)
- `internal/models/api.go`: Strip `ConfirmResync` from `ActionRequest`.
- `internal/server/handlers_sync.go`: Require confirmation token on `/api/action` resync operations.
- `internal/server/handlers_explorer.go`, `handlers_dedupe.go`, `handlers_audit.go`, `handlers_remotes_mgmt.go`: Enforce confirmation ticket requirement for destructive operations.
- `dashboard/frontend/src/stores/explorer.ts`, `dedupe.ts`, `audit.ts`, `remotes.ts`: Implement two-step confirmation flow and rebuild static assets.

#### Module 4: Negative Regression Tests (SEC-P1-01 through SEC-P4-02)
- `tests/integration/security_regression_test.go`: Implement prioritized negative regression tests SEC-P1-01 through SEC-P4-02.

## Verification Plan
- Unit tests: `go test -count=1 -v ./internal/services/... ./internal/core/compiler/... ./internal/core/security/...`
- Redaction tests: `go test -count=1 -v ./internal/core/logger/...`
- Server tests: `go test -count=1 -v ./internal/server/...`
- Integration tests: `go test -count=1 -v ./tests/integration/... -run TestSecurity`
- Full check: `./scripts/check.sh`




