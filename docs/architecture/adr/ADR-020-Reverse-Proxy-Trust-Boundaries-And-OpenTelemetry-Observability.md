# ADR-020: Reverse Proxy Trust Boundaries, Authentication Gateways, and OpenTelemetry Observability

**Status:** Partially Implemented (Section 1 partial; Sections 2 & 3 Proposed / Deferred)

**Date:** 2026-12-11

**Last Reconciled:** 2026-12-23 (Issue #205)

## Implementation Status

| ADR Section | Status | Actual Codebase State |
| :--- | :--- | :--- |
| **1. Reverse Proxy Trust Boundaries (`TRUSTED_PROXIES`)** | **Partial** | `internal/server/proxy_trust.go` validates `r.RemoteAddr` against configured `TRUSTED_PROXIES` CIDR/exact IP entries (`isTrustedProxy`) and reads `X-Forwarded-User`, `Remote-User`, and `X-Forwarded-Email` for audit actor attribution (`resolveActor`, control-char stripped, capped at 128 bytes). Full `X-Forwarded-For` / `X-Real-IP` client IP extraction and `X-Forwarded-Proto` scheme normalization are **not** implemented yet. |
| **2. Authentication Gateways (`AUTH_MODE=none\|basic\|forward_auth`)** | **Proposed / Deferred** | `AUTH_MODE`, `BASIC_AUTH_USERNAME`, `BASIC_AUTH_PASSWORD_HASH`, and `AUTH_FORWARD_*` are **not** implemented in `internal/config/config.go` or server middleware. Today, API protection relies on `DASHBOARD_API_KEY`, CSRF/Host/Fetch-Site checks, and `TRUSTED_PROXIES` actor attribution. |
| **3. OpenTelemetry (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SDK_DISABLED`)** | **Proposed / Deferred** | No `internal/telemetry/otel.go` package or OTLP exporter exists. Deferred to keep the default single-binary Linux footprint lean; standard homelab metrics/logs remain local-first. |

> **Scope Note (Homelab-First Default):** Bisync Hub prioritizes a lean, safe, single-binary Linux experience for homelab and power users. Sections 2 and 3 remain opt-in future proposals rather than active guarantees.

---

## Context

As Bisync Hub transitions toward production General Availability (`v1.0.0` GA) and expands from local desktop workstations to self-hosted homelab server environments, two operational requirements emerge:

1. **Exposure Behind Reverse Proxies & Ingress Gateways**:
   Operators deploy Bisync Hub behind reverse proxies, container ingresses, and zero-trust tunnels (e.g., Traefik, Caddy, Nginx, Cloudflare Tunnels, Tailscale Ingress). In these topologies, the upstream proxy terminates TLS, routes subdomains, and supplies client IP information via `X-Forwarded-For`, `X-Real-IP`, and protocol context via `X-Forwarded-Proto`. Without rigorous trust boundaries, naively trusting forwarded headers opens the server to header spoofing, audit log manipulation, and rate-limiting bypasses. Additionally, operators frequently rely on external identity providers (Forward-Auth via Authelia, Authentik, Keycloak) or simple HTTP Basic Auth rather than managing credentials across multiple distinct endpoints.

2. **Standards-Based Observability via OpenTelemetry (OTel / OTLP)**:
   Homelab operators and sysadmins managing automated, unattended bidirectional synchronization schedules need visibility into synchronization health, execution duration, lock contention, throughput (transferred bytes), and error rates. Modern infrastructure stacks aggregate telemetry using the OpenTelemetry standard (exporting to Prometheus, Grafana Mimir, Tempo, or OpenTelemetry Collectors via gRPC or HTTP).

However, introducing external telemetry and proxy forwarding introduces substantial architectural and privacy risks:
- **Violation of Local-First Architecture ([ADR-005](ADR-005-Local-First-Architecture.md))**: Outbound network traffic, analytics beacons, or remote tracking violate Bisync Hub's core local-first commitment.
- **Sensitive Credential and PII Leakage ([SECURITY_PRINCIPLES.md](../SECURITY_PRINCIPLES.md))**: Sync operations manipulate personal files, confidential directories, cloud access tokens, and remote credentials. If telemetry payloads or spans inadvertently export raw file names, full folder paths, remote secrets, or user tokens, operator privacy is critically compromised.

An explicit architectural decision record is required to establish unambiguous boundaries, configuration schemas, header validation rules, and mandatory redaction contracts prior to implementation.

---

## Decision

Bisync Hub establishes a strict, defense-in-depth architecture governing **Reverse Proxy Trust Boundaries**, **Optional Authentication Gateways**, and **Opt-In Zero-Leak OpenTelemetry Observability**:

### 1. Reverse Proxy Trust Boundaries & CIDR Subnet Validation

To prevent client IP spoofing while reliably logging true client addresses in the cryptographic audit ledger (`internal/core/audit`), all proxy headers are treated as untrusted by default.

- **Zero-Trust Default**: Unless explicitly configured with trusted proxy CIDR ranges, Bisync Hub ignores `X-Forwarded-For`, `X-Real-IP`, and `X-Forwarded-Proto`, resolving client identity exclusively from the direct socket remote address (`r.RemoteAddr`).
- **Configurable Trusted Proxy Subnets (`TRUSTED_PROXIES` / `TRUSTED_PROXY_SUBNETS`)**:
  - Operators specify a comma-delimited list of trusted CIDR subnets in `bisync.env` (e.g., `127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7`).
  - Upon request ingress, the proxy middleware (`internal/server/middleware.go`) extracts the IP from `r.RemoteAddr`.
  - If the socket peer IP matches a configured trusted CIDR range:
    - **Client IP Extraction**: `X-Forwarded-For` is parsed from right to left (traversing upstream proxy hops) to identify the first untrusted client IP. If only `X-Real-IP` is provided, it is accepted.
    - **Protocol Scheme Normalization**: `r.URL.Scheme` is updated to reflect `X-Forwarded-Proto` (`https` vs `http`) for correct cookie generation (`Secure; SameSite=Strict`) and canonical redirects.
  - If the socket peer IP is **not** in a trusted CIDR range:
    - All incoming forwarded headers are stripped and ignored. The socket IP is retained as the authoritative remote address.
    - A security diagnostic event (`WARN`) is emitted to the daemon log if suspicious forwarded headers were supplied by an untrusted source IP.

### 2. Optional Authentication Gateways (Basic Auth & Forward-Auth)

To accommodate headless server deployments without compromising the single-binary standalone experience, Bisync Hub provides an optional gateway authentication layer configured in `bisync.env` (`AUTH_MODE=none|basic|forward_auth`):

1. **`AUTH_MODE=none` (Default)**:
   - Preserves standard local-first behavior. Local loopback requests and intranet access operate without additional gateway prompts, defended by `DASHBOARD_API_KEY` for API mutations and existing `isAllowedHost` DNS rebinding protection.
2. **`AUTH_MODE=basic`**:
   - Enforces HTTP Basic Authentication (`WWW-Authenticate: Basic realm="Bisync Hub"`) on all web and API routes.
   - Credentials configured via `BASIC_AUTH_USERNAME` and `BASIC_AUTH_PASSWORD_HASH` (bcrypt or argon2id, with support for plaintext fallback during initialization).
   - Rate-limited via exponential IP backoff to prevent brute-force credential stuffing.
3. **`AUTH_MODE=forward_auth`**:
   - Designed for integration with reverse proxy authentication gateways (Authelia, Authentik, Traefik ForwardAuth).
   - Relies on upstream proxy validating sessions and forwarding verified identity headers:
     - `AUTH_FORWARD_HEADER_USER` (defaults to `X-Forwarded-User` or `Remote-User`).
     - `AUTH_FORWARD_HEADER_EMAIL` (defaults to `X-Forwarded-Email`).
   - If the request originates from a `TRUSTED_PROXY_SUBNET` and contains a non-empty user header, access is granted, and the user identifier is attributed to mutations in the audit ledger (`Actor = "proxy:" + user`).
   - If the user header is missing or the request originates from an untrusted IP, the server immediately returns `401 Unauthorized` or redirects to `AUTH_FORWARD_LOGIN_URL`.
4. **Internal Health Probe Bypass**:
   - The unauthenticated `/api/health` endpoint is exempt from gateway authentication *only* when requested via local loopback (`127.0.0.1`, `::1`) or container healthcheck runners, returning lightweight daemon operational status without exposing private state.

### 3. OpenTelemetry (OTel / OTLP) Observability & Mandatory Redaction

In accordance with [ADR-005](ADR-005-Local-First-Architecture.md), Bisync Hub operates with **Zero Outbound Telemetry by Default**.

- **Strict Opt-In Invariant**:
  - The OpenTelemetry subsystem (`internal/telemetry/otel.go`) remains completely inert unless the operator explicitly defines standard OpenTelemetry environment variables:
    - `OTEL_EXPORTER_OTLP_ENDPOINT` (e.g., `http://localhost:4317` for gRPC or `http://localhost:4318` for HTTP).
    - `OTEL_SDK_DISABLED=false` (defaults to `true`).
  - No default cloud-hosted collection endpoints exist; Bisync Hub will never transmit telemetry to any hardcoded or vendor-controlled receiver.
- **Metric Definitions & Schema**:
  Exported metrics use standard OpenTelemetry semantic conventions and the `bisync_hub_` namespace:
  - `bisync_hub_sync_runs_total` (Counter): Total sync runs executed, partitioned by `{profile_id, status="success"|"failure"|"cancelled"}`.
  - `bisync_hub_sync_duration_seconds` (Histogram): Execution latency distribution of sync runs.
  - `bisync_hub_transferred_bytes_total` (Counter): Total volume transferred, partitioned by `{profile_id, direction="upload"|"download"}`.
  - `bisync_hub_lock_contention_wait_seconds` (Histogram): Lock acquisition duration before sync execution starts.
  - `bisync_hub_errors_total` (Counter): Operational failures, partitioned by `{component, error_type="too_many_deletes"|"missing_canary"|"auth_expired"|"rc_timeout"}`.
  - `bisync_hub_active_profiles` (Gauge): Current count of configured sync profiles.
- **Trace Spans & Hierarchy**:
  Traces instrument high-level pipeline stages:
  - `sync.run` -> `sync.acquire_lock` -> `sync.probe_canary` -> `sync.exec_bisync` -> `sync.post_audit`.
- **Absolute Redaction & Zero-PII Invariant**:
  - **Forbidden Attributes**:
    - Raw file names (e.g., `report.docx`, `private.key`).
    - Local absolute filesystem paths (e.g., `/home/user/Documents/Confidential`).
    - Remote URLs, bucket names, and credential tokens.
    - User query strings or HTTP request bodies.
  - **Permitted Attributes**:
    - Discrete categorical identifiers: `profile_id`, `provider_type` (`drive`, `s3`, `dropbox`), `exit_code`, `status_code`, `circuit_breaker_tripped` (`true`/`false`), and sanitized error categories.
  - **Sanitization Enforcement**: All span attributes and metric tags pass through an OTel sanitization filter wrapping `security.RedactSecrets` to automatically drop any dynamic string containing path separators (`/`, `\`) or sensitive pattern matches.

---

## Rationale

1. **Defense Against IP Spoofing**: In self-hosted setups exposed through reverse proxies, unvalidated `X-Forwarded-For` headers allow untrusted attackers to spoof local IPs (`127.0.0.1`), bypass rate limits, or disguise attack sources in security logs. Explicit CIDR verification guarantees that only verified gateway proxies can assert the upstream client IP.
2. **Homelab Single Sign-On Compatibility**: Operators using Docker and Kubernetes rely heavily on ingress-level Forward-Auth (Authelia, Authentik). Supporting standard forward-auth headers eliminates the friction of maintaining duplicate password credentials across multiple services while ensuring audit attribution.
3. **Preservation of Local-First Ethics**: Requiring explicit opt-in for OTLP exports and enforcing strict zero-PII sanitization preserves Bisync Hub's core values: user data sovereignty, offline capability, and complete privacy.

---

## Consequences

### Positive
- Production-grade security posture behind common reverse proxies (Traefik, Caddy, Nginx, Cloudflare Tunnels).
- Accurate client IP attribution in SQLite audit ledger and security logs.
- Native integration with modern homelab observability stacks (Prometheus, Grafana Tempo/Mimir) via standard OTLP protocols.
- Zero risk of personal file names, filesystem layouts, or cloud credentials leaking into external monitoring backends.

### Negative / Trade-offs
- Operators running behind reverse proxies must configure `TRUSTED_PROXIES` in `bisync.env` to see real client IPs rather than proxy IPs.
- Enabling OpenTelemetry introduces a lightweight background exporter goroutine when explicitly activated.

---

## Related Principles

- [Security Principle 1: Least Privilege](../SECURITY_PRINCIPLES.md#1-least-privilege)
- [Security Principle 2: Credential Protection](../SECURITY_PRINCIPLES.md#2-credential-protection)
- [Security Principle 6: Defense In Depth](../SECURITY_PRINCIPLES.md#6-defense-in-depth)
- [Security Principle 7: Secrets Must Be Sanitized](../SECURITY_PRINCIPLES.md#7-secrets-must-be-sanitized)
- [Product Principle 8: Local First](../PRODUCT_PRINCIPLES.md#8-local-first)

---

## Related ADRs

- [ADR-004: Cryptographic Append-Only SQLite Audit Ledger](ADR-004-Immutable-Audit-Ledger.md)
- [ADR-005: Local-First Single Binary Deployment Model](ADR-005-Local-First-Architecture.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle](ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md)

---

## Metadata

**Owner:** @maintainer

**Review Date:** 2026-12-11

**Tags:** security, reverse-proxy, authentication, opentelemetry, otlp, observability, audit

