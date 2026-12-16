# Implementation Plan: Batch E Edge Boundaries Hardening (Issues #168, #169, #170)

## Proposed Changes

Eliminate all 25 verified edge-boundary security, concurrency, state-synchronization, and input-validation vulnerabilities across `internal/server`, `internal/remoteauth`, `internal/mcp`, and `internal/app` (Issues #168, #169, and #170), while maintaining strict `< 400` LOC file ceilings, `≥ 85.0%` statement coverage, zero `-race` hazards, and zero CodeQL sinks.

### Affected Components & Packages

- `internal/server/`:
  - `security_middleware.go` (new file, ~175 LOC): Extracted from `server.go`. Centralizes `currentConfig`, `validateAPIKey` (constant-time), `isDirectLoopbackHealthProbe` (loopback only via direct `r.RemoteAddr`, ignoring spoofed headers), `isConfiguredHost` (hardened wildcard subdomain matching), and `decodeJSONBody` / `decodeOptionalJSONBody` (`1 MiB` `http.MaxBytesReader` + strict decode).
  - `server.go`: Add `inflightMu sync.RWMutex`, `propagateConfigLocked`, universal constant-time `DashboardAPIKey` enforcement across all `/api/*` routes with direct-loopback-only `GET /api/health` exemption.
  - `proxy_trust.go`: Safely read `s.currentConfig()`; strip ASCII control characters and cap actor string length (`128` bytes) in `resolveActor`.
  - `handlers_config.go`: Read via `s.currentConfig()`; in `handleUpdateConfig`, acquire `s.inflightMu.Lock()` + `s.configMu.Lock()` and invoke `s.propagateConfigLocked(nextConfig)` to atomically update `Server`, `Container`, and all 15 domain services.
  - `config_update.go` & `config_update_sections.go`: Validate `DefaultLocalPath` and `DefaultRemotePath` (reject `".."` traversal and leading `"-"` flag prefixes); validate `WebhookURL` and `WatchdogPingURL` via `url.Parse` requiring `http`/`https` and non-empty Host.
  - `handlers_audit.go`: Cap `page` and `offset` against integer overflow; pass `s.resolveActor(r)` into `s.AuditService.Reset(s.resolveActor(r))`.
  - `handlers_auth.go`, `handlers_dedupe.go`, `handlers_core.go`, `handlers_encryption.go`: Guard nil `s.TelemetryService`; eliminate unlocked `s.DedupeService` write race; enforce `1 MiB` `MaxBytesReader` and strict decode checks.
  - `handlers_telemetry.go`: Guard nil `s.TelemetryService` and `s.currentConfig()`; replace `http.ServeFile` with `os.OpenRoot` + `logger.MaskLine` streaming.
  - `handlers_operations.go`: Remove `GET /api/operations/publiclink`; harden `POST /api/operations/publiclink` with audit events and validation; enforce `decodeJSONBody`.
  - `handlers_profiles.go` & `handlers_profiles_sync.go` (new file, ~135 LOC): Validate `Remote`, `RemotePath`, `LocalPath`; check `s.ReviewService.HasBlockingReview(id)` in `handleProfileSync`; propagate actor to `Origin`.
  - `handlers_sync.go`: Enforce `HasBlockingReview` across all sync actions (`start_sync`, `resync`, `force_sync`, `force_resync`); nil-guard `s.DeletionService`.
  - `handlers_explorer.go`, `handlers_review.go`, `handlers_integrity.go`: Add nil guards, bounds checks (`maxCompareItems = 50`), scoped review session verification, and correct error mapping (`404`/`409`).
- `internal/app/`:
  - `container.go`: Add `GetConfig() *config.Config` and `UpdateConfig(next *config.Config)` propagating to all domain services.
  - `container_profiles.go`: Make `ProfileExecutor` and `WithFleetFlags` callbacks read `c.GetConfig()` dynamically.
  - `container_executor.go`: Guard nil `p`/`cfg`; expand `~` in `p.LocalPath` cleanly against `$HOME`.
- `internal/remoteauth/`:
  - `service.go`: Add `ValidateRemoteName` regex `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`; nil guards for `Client` and `AuditLogger`.
  - `reconnect.go`, `migration.go`, `health.go`: Validate remote names; pass `--config <RcloneConfigFile>`; invalidate auth cache on mutations.
- `internal/services/`:
  - `audit_service.go`: Update `Reset(actor ...string)` to record the resolved actor on `ActionGenesisCheckpoint`.
- `internal/audit/`:
  - `taxonomy.go`: Add `ActionWorkspacePublicLinkShared` and `ActionWorkspacePublicLinkRevoked`.
- `internal/mcp/`:
  - `output.go` (new file, ~45 LOC): Centralize `jsonResult` and `jsonResourceContents` with `security.RedactSecrets`.
  - `sse_security.go` (new file, ~130 LOC): Wrap `ServeSSE` with Host header, Origin/Sec-Fetch-Site, and `DashboardAPIKey` auth.
  - `tools_dedupe.go`, `tools_integrity.go`, `tools_review.go`, `ipi.go`: Enforce local path jailing, ReadOnly mode, stage-then-apply review execution, regex-safe IPI tags, and fail-closed profile scoping.

### Technical Strategy & Data Flow

- **Lock-Ordering Invariant**: Always acquire `inflightMu` before `configMu`, and `configMu` before `Container.mu`. `currentConfig()` uses `configMu.RLock()` without holding locks during downstream calls.
- **Loopback Liveness Probe Exemption**: When `DashboardAPIKey` is set, `GET /api/health` is permitted unauthenticated ONLY if `r.RemoteAddr` resolves to loopback IP (`127.0.0.1` / `::1`) without untrusted proxy forwarding headers, returning a minimal health payload per ADR-020.
- **Capability-Confined Log Streaming**: Raw log downloads open parent directories via `os.OpenRoot` and stream line-by-line via `logger.MaskLine` with `X-Content-Type-Options: nosniff`.

### Safety & Error Handling

- Zero relaxation of canary (`RCLONE_TEST`) protections.
- Constant-time comparison for all secret/API-key validation (`crypto/subtle.ConstantTimeCompare`).
- Strict bounded JSON decoding (`http.MaxBytesReader(w, r.Body, 1<<20)`).
- All modified Go backend files kept under 400 LOC.
- Maintain test statement coverage ≥ 85.0%.

## Verification Plan

- Micro-task verification: Targeted `go test -race -count=1` per task.
- Adversarial code review audit at the conclusion of every micro-task.
- Pre-commit verification: `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all`.

