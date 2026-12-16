# Task Plan: Batch E Edge Boundaries Hardening (Issues #168, #169, #170)

## Goal
Eliminate all 25 verified edge-boundary security, concurrency, state-synchronization, and input-validation vulnerabilities across `internal/server`, `internal/remoteauth`, `internal/mcp`, and `internal/app` (Issues #168, #169, #170).

## Tasks

- [x] Task 1: HTTP Auth Perimeter, Atomic Config Propagation, Proxy & Audit Hardening (Issue #168 Part A)
  - **Scope**: `internal/server/security_middleware.go` (new), `internal/server/server.go`, `proxy_trust.go`, `handlers_config.go`, `config_update.go`, `config_update_sections.go`, `handlers_audit.go`, `internal/app/container.go`, `container_profiles.go`, `internal/services/audit_service.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/server/... ./internal/app/... ./internal/services/... -run "TestServer_|TestConfig|TestAudit|TestContainer"`

- [x] Task 2: RemoteAuth Subprocess Isolation, Cache Invalidation & Request Body/Race Hardening (Issue #168 Part B)
  - **Scope**: `internal/remoteauth/service.go`, `reconnect.go`, `migration.go`, `health.go`, `internal/server/handlers_auth.go`, `handlers_dedupe.go`, `handlers_core.go`, `handlers_encryption.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/remoteauth/... ./internal/server/... -run "TestRemoteAuth|TestDedupe|TestEncryption|TestCore"`

- [x] Task 3: Raw Log Redaction, PublicLink CSRF/Audit, Blocking-Review Sync Barrier & REST Handler Hardening (Issue #169)
  - **Scope**: `internal/server/handlers_profiles_sync.go` (new), `handlers_telemetry.go`, `handlers_operations.go`, `handlers_profiles.go`, `handlers_sync.go`, `handlers_explorer.go`, `handlers_review.go`, `handlers_integrity.go`, `internal/audit/taxonomy.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/server/...`

- [x] Task 4: MCP Output Redaction, Dedupe Jail, ReadOnly/Review Integrity, SSE Auth Perimeter, IPI & App Executor Hardening (Issue #170)
  - **Scope**: `internal/mcp/output.go` (new), `sse_security.go` (new), `tools_read.go`, `resources.go`, `tools_dedupe.go`, `tools_write.go`, `tools_integrity.go`, `tools_review.go`, `server.go`, `ipi.go`, `internal/app/container_executor.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/mcp/... ./internal/app/...` and `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all`

- [x] Task 5: HTTP Server & RemoteAuth Adversarial Audit Remediation (BUG-5, BUG-6, BUG-7, BUG-8, BUG-12, BUG-13)
  - **Scope**: `internal/server/handlers_profiles.go`, `handlers_profiles_sync.go` (new), `handlers_operations.go`, `handlers_telemetry.go`, `handlers_explorer.go`, `handlers_review.go`, `handlers_integrity.go`, `internal/remoteauth/reconnect.go`, `internal/server/server.go`, `internal/app/container.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/server/... ./internal/remoteauth/... ./internal/app/...`

- [x] Task 6: MCP CodeQL & Adversarial Audit Remediation (BUG-1, BUG-2, BUG-3, BUG-4, BUG-9, BUG-10 / 4 Critical CodeQL Alerts, BUG-11, BUG-14)
  - **Scope**: `internal/mcp/output.go`, `internal/mcp/tools_dedupe.go`, `internal/mcp/sse_security.go`, `internal/mcp/tools_integrity.go`, `internal/mcp/tools_review.go`, `internal/mcp/tools_write.go`, `internal/mcp/ipi.go`, `internal/mcp/tools_explorer_ops.go`, `internal/mcp/server.go`, and tests.
  - **Verification**: `go test -race -count=1 ./internal/mcp/... ./internal/app/...` and `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all`

## Status Updates

- 2026-12-16: Initialized branch `fix/batch-e-edge-boundaries` and task plan from approved implementation_plan.md.

- 2026-12-16: Completed Task 1 (HTTP auth perimeter on all /api/* routes with direct loopback GET /api/health exemption, atomic config propagation with inflight reader locks, wildcard host & actor sanitization, and audit page cap & genesis actor tracking). All tests passed with -race.

- 2026-12-16: Completed Task 2 (remote name validation regex ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$, subprocess isolation with --config and context propagation, auth cache invalidation, thread-safe dedupe service lazy initialization, and bounded strict JSON decoding across auth/core/dedupe/encryption). All tests passed with -race.
- 2026-12-16: Completed Task 3 (capability-confined streaming log download with logger.MaskLine secret redaction and nosniff header, removed GET /api/operations/publiclink for CSRF immunity, added ActionPublicLinkGenerated audit events and remote/path validation, enforced blocking review barrier across all sync actions in handlers_sync.go and handlers_profiles.go, nil-guarded TelemetryService/DeletionService). All tests passed with -race.
- 2026-12-16: Completed Task 5 (extracted handlers_profiles_sync.go, enforced validateProfilePathsAndFlags with remoteauth regex and segment traversal checks, updated handlePublicLink with remote name and revoke action, added nil guards and currentConfig synchronization across telemetry/explorer/review/integrity, handled >1MB log lines via ReadString, and mapped 404/409 in handleProfileResyncPreview). All tests passed with -race.



- 2026-12-16: Completed Task 4 (centralized MCP output secret sanitization in output.go preserving ephemeral confirmation tokens, wrapped SSE transport in sse_security.go with Host/Origin/Sec-Fetch-Site and API key authentication, enforced local path jail in tools_dedupe.go, added subpath traversal checks in tools_integrity.go, bounded compare items to 50 in handlers_explorer.go, guarded nil executor configs and expanded ~ against $HOME in container_executor.go). All 8 quality checks passed via RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all.
- 2026-12-16: Completed Task 6 (resolved 4 CodeQL unsafe quoting alerts via json.Marshal in output.go, removed ?api_key= query param from SSE security to strictly enforce HTTP headers, hardened path traversal and leading hyphen injection across tools_dedupe.go, tools_integrity.go, and ipi.go, enforced stage-then-apply review checks in tools_review.go, capped IPI untrusted content length, and verified all 8 quality gates with RUN_RACE=true). All tests passed with -race.


