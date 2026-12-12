# Task Plan: Architectural Boundary Hardening & ADR Drift Remediation

## Goal
Address resource leaks, actor spoofing across reverse proxies, virtual remote validation guards, and AST contract quality gates across three execution phases.

## Tasks

- [x] Task 1: Fix `SyncRunner` Resource Leaks & Concurrency Safety (`[H-2]`, `[M-3]`)
  - **Scope**: `internal/engine/runner/runner.go`, `internal/app/container.go`
  - **Verification**: `go test -count=1 -race ./internal/engine/runner/... ./internal/app/...`

- [x] Task 2: Implement Trusted Proxy CIDR Validation in `resolveActor` (`[H-1]`, ADR-020)
  - **Scope**: `internal/config/config.go`, `internal/server/proxy_trust.go`, `internal/server/server.go`, `internal/server/server_test.go`, `internal/server/handlers_explorer_test.go`
  - **Verification**: `go test -count=1 -race ./internal/config/... ./internal/server/... -run "TestServer_ResolveActor|TestExplorer"`

- [x] Task 3: Enforce Virtual Remote & Profile Incompatibility Guards (`[M-1]`, ADR-017)
  - **Scope**: `internal/profiles/service.go`, `internal/profiles/validation.go`, `internal/services/crypt_service.go`, `internal/profiles/service_test.go`, `internal/services/crypt_service_test.go`
  - **Verification**: `go test -count=1 -race ./internal/profiles/... ./internal/services/... -run "TestProfileService|TestCryptService"`

- [x] Task 4: Align AST Quality Gates in `cmd/check` & ADR Status (`[M-2]`, ADR-019)
  - **Scope**: `cmd/check/checks.go`, `cmd/check/contracts.go`, `docs/architecture/adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md`, `docs/architecture/code-review.md`
  - **Verification**: `./scripts/check.sh all`

## Status Updates
- 2026-12-11: Completed Task 4. Integrated `checkContracts` into `cmd/check/contracts.go` verifying committed TypeScript models (`dashboard/frontend/src/types/models.gen.ts`) match the Go AST generator output with CRLF normalization. Removed dead legacy `app.js` check from `cmd/check/checks.go`. Synchronized `ADR-019` and `docs/architecture/code-review.md` to reflect 8 quality stages and exact generated paths. All 8 quality stages pass cleanly via `./scripts/check.sh all`.

- 2026-12-11: Completed Task 3. Extracted path resolution and remote validation helpers from `internal/profiles/service.go` into `internal/profiles/validation.go`, enforcing ADR-017 incompatibility guards against `union` and `combine` backend remote types for bisync profiles. Added double-wrapping guard in `internal/services/crypt_service.go` rejecting crypt overlays on base remotes already of type crypt. Reduced `service.go` to 299 LOC (comfortably below 400 LOC ceiling).


- 2026-12-11: Completed Task 1. Implemented `NewSyncRunnerWithDeps` in `internal/engine/runner/runner.go` and wired shared `Client`, `Logger`, and `AuditService` in `internal/app/container.go` via `NewProfileExecutor`, ensuring connection and file descriptor reuse while preserving per-run `profCfg` isolation. All tests pass with race detection enabled.
- 2026-12-11: Completed Task 2. Parsed `TRUSTED_PROXIES` in `internal/config/config.go` and implemented `isTrustedProxy` / `resolveActor` in `internal/server/proxy_trust.go` with `net.SplitHostPort` and `netip.ParseAddr().Unmap()`. Untrusted clients attempting to spoof `X-Forwarded-User` / `Remote-User` are ignored and safely fall back to "USER", while requests from configured CIDRs cleanly attribute forwarded identities. All tests pass with race detection enabled.


- 2026-12-11: Initialized task plan from approved implementation plan for `fix/boundary-hardening-and-adr-sync`.







