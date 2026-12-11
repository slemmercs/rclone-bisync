# Implementation Plan: Architectural Boundary Hardening & ADR Drift Remediation

## Proposed Changes

Address architectural boundary issues, handle leaks, untrusted header attribution, and ADR drift identified in the architectural audit:
1. **[H-2] `SyncRunner` Resource Leaks**: Eliminate per-run SQLite and logger handle leakage by providing `NewSyncRunnerWithDeps` and injecting shared `Client`, `Logger`, and `AuditService` from the container into profile sync runs while preserving per-run profile config isolation.
2. **[H-1] Proxy Trust Boundaries (`ADR-020`)**: Prevent identity spoofing in `resolveActor` by verifying client IP addresses against configured CIDR ranges (`TRUSTED_PROXIES` / `TRUSTED_PROXY_SUBNETS`) using `net.SplitHostPort` and `netip.ParseAddr().Unmap()`. Extract to `internal/server/proxy_trust.go` to maintain `< 400` LOC in `server.go`.
3. **[M-1] Remote Incompatibility Guards (`ADR-017`)**: Extract path and remote validation helpers from `internal/profiles/service.go` into `internal/profiles/validation.go` (dropping `service.go` from 395 LOC to ~310 LOC). Prevent configuring `union` or `combine` remotes in bisync profiles and prevent double-`crypt` wrapping in `CryptService`.
4. **[M-2] CI Quality Gate Alignment (`ADR-019`)**: Remove dead `app.js` check in `cmd/check/checks.go` while keeping `html_scanner.go` and `licenses.go` intact. Add contract drift validation in `cmd/check/contracts.go` comparing AST-generated TypeScript contracts against `dashboard/frontend/src/types/models.gen.ts` with CRLF normalization. Update `ADR-019` to reference `models.gen.ts`.

### Affected Components & Packages

- `internal/engine/runner/runner.go`: Introduce `NewSyncRunnerWithDeps`.
- `internal/app/container.go`: Inject dependencies into profile sync runner executions while preserving per-run `Config`.
- `internal/config/config.go`: Parse `TRUSTED_PROXIES` / `TRUSTED_PROXY_SUBNETS` into `Config.TrustedProxies`.
- `internal/server/proxy_trust.go`: Implement peer IP extraction, CIDR matching, and actor resolution gating.
- `internal/server/server.go`: Delegate `resolveActor` to `proxy_trust.go`.
- `internal/profiles/service.go`: Delegate validation routines to `validation.go` to maintain LOC `< 400`.
- `internal/profiles/validation.go`: Incompatibility guards (`union`, `combine`) and local path validation.
- `internal/services/crypt_service.go`: Reject double-`crypt` wrapping.
- `cmd/check/checks.go` & `cmd/check/contracts.go`: Remove obsolete `app.js` check and add in-memory contract drift check.
- `docs/architecture/adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md`: Update contract file paths and gate documentation.

### Technical Strategy & Data Flow

- Profile runs instantiated via `NewSyncRunnerWithDeps` reuse the single SQLite connection (`SetMaxOpenConns(1)`) and file logger from `Container`, preventing descriptor exhaustions and parallel `SQLITE_BUSY` contention.
- Web requests validate `r.RemoteAddr` against `netip.Prefix` CIDRs. If matching, headers like `X-Forwarded-User` or `Remote-User` are accepted; otherwise, requests safely fall back to `"USER"`.

### Safety & Error Handling

- Safe fallbacks for `r.RemoteAddr` without ports.
- In-memory contract drift comparison normalizes line endings (`\r\n` -> `\n`) to avoid Windows/Linux test drift.
- LOC guidelines strictly enforced across all touched files.

## Verification Plan

- `go test -count=1 -race ./internal/engine/runner/... ./internal/app/...`
- `go test -count=1 -race ./internal/server/...`
- `go test -count=1 -race ./internal/profiles/... ./internal/services/...`
- `go test -count=1 -race ./cmd/check/...`
- Full `./scripts/check.sh`





