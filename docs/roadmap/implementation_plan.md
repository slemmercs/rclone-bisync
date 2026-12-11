# Implementation Plan: Pre-Implementation ADRs for Reverse Proxy Hardening, OTLP Observability, and Unix Domain Socket IPC (Issue #109)

## Proposed Changes

Codify architectural decisions, transport invariants, security boundaries, and telemetry redaction rules in dedicated ADRs prior to implementing Horizon 1 and Horizon 3 backlog items:

1. **`ADR-020`: Reverse Proxy Trust Boundaries, Authentication Gateways, and OpenTelemetry (`OTLP`) Observability**:
   - Scope: `docs/architecture/adr/ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md`
   - Governs `internal/server/middleware.go`, `internal/telemetry/otel.go`, and `bisync.env`.
   - Defines trusted CIDR proxy subnet validation (`TRUSTED_PROXIES` / `TRUSTED_PROXY_SUBNETS`) for `X-Forwarded-For`, `X-Real-IP`, and `X-Forwarded-Proto`. Untrusted forwarders are ignored.
   - Defines optional HTTP Basic Auth and Forward-Auth header verification (`X-Forwarded-User`, `Remote-User`) contracts.
   - Defines OpenTelemetry (gRPC / HTTP) metrics and tracing schemas with strict compliance to `ADR-005` (Local-First / Zero Outbound Telemetry by default). Mandatory redaction rules: zero raw file paths, remote URLs, or secret credentials in metric tags or span attributes; only discrete categorical labels (`profile_id`, `provider_type`, `exit_code`, `status_code`, `circuit_breaker_tripped`).

2. **`ADR-021`: Local IPC via Unix Domain Sockets and Daemon Isolation**:
   - Scope: `docs/architecture/adr/ADR-021-Local-IPC-Via-Unix-Domain-Sockets-And-Daemon-Isolation.md`
   - Governs `internal/core/client/`, `internal/server/`, and daemon startup orchestration.
   - Specifies Unix Domain Socket (`UDS`) lifecycle management at `$XDG_RUNTIME_DIR/rclone-bisync/rclone.sock` (or `/tmp/rclone-bisync-$UID/rclone.sock`) with strict `0600` POSIX permissions and `0700` parent directories.
   - Stale socket detection and cleanup mechanics (probing `net.Dial("unix", ...)` before unlinking).
   - Dual-mode discovery: bare-metal user sessions vs container volume bind-mounts with graceful loopback TCP fallback (`IPC_MODE=auto|unix|tcp`).

3. **Registry and Documentation Alignment**:
   - Update `docs/architecture/adr/README.md` to index ADR-020 and ADR-021.
   - Ensure markdown formatting and cross-references adhere to repository standards.

### Affected Components & Packages

- `docs/architecture/adr/ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md`: New ADR.
- `docs/architecture/adr/ADR-021-Local-IPC-Via-Unix-Domain-Sockets-And-Daemon-Isolation.md`: New ADR.
- `docs/architecture/adr/README.md`: Registry update.

### Technical Strategy & Data Flow

- The ADRs serve as the normative contract and reference architecture for subsequent implementation PRs (Backlog Items 1 and 4).
- Adheres to existing `SECURITY_PRINCIPLES.md` (Least Privilege, Credential Protection, Defense in Depth) and `ADR-005` (Local-First Single Binary Deployment Model).

### Safety & Error Handling

- Strict local-first invariant: outbound telemetry remains disabled by default (`OTEL_SDK_DISABLED=true` unless explicitly enabled by the operator).
- Reverse proxy trust validation prevents IP spoofing in audit ledgers and rate limiters.
- Socket file permissions prevent multi-user eavesdropping on local systems.

## Verification Plan

- `./scripts/check.sh` (validates documentation formatting, AST generation, linting, tests, and security scans).
- Verify markdown relative links and cross-references.



