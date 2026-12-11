# Task Plan: Pre-v1.0 Security Hardening & Zero-Config Local Naming

## Goal

Harden Bisync Hub against browser-mediated CSRF/DNS rebinding, preview-based XSS, dangling symlink jail escapes, and indirect prompt injection across MCP inspection tools, while enabling RFC 6761 `*.localhost` (`bisync.localhost`) zero-config local naming.

## Tasks

- [x] Task 1: Server Middleware Hardening (Host header allowlisting, DNS rebinding protection, Sec-Fetch-Site guard, and `*.localhost` support)
  - **Scope**: `internal/server/server.go`, `internal/server/server_test.go`
  - **Verification**: `go test -count=1 ./internal/server/... -run "TestServer_HostAndOriginSecurity|TestServerAdditionalBranches"`

- [x] Task 2: File Preview & Download Security Hardening (CSP sandbox, nosniff, strict inline MIME allowlist, and filename sanitization)
  - **Scope**: `internal/server/handlers_preview.go`, `internal/server/handlers_preview_test.go`
  - **Verification**: `go test -count=1 ./internal/server/... -run "TestHandleDownload|TestHandleExplorerPreview"`

- [x] Task 3: Path Jail Dangling Symlink Hardening (Ancestor loop intermediate symlink verification)
  - **Scope**: `internal/services/explorer_jail.go`, `internal/services/explorer_jail_test.go`
  - **Verification**: `go test -count=1 ./internal/services/... -run "TestIsLocalPathJailed"`

- [x] Task 4: MCP Indirect Prompt Injection (IPI) Passive Data Framing & Remote Path Confinement
  - **Scope**: `internal/mcp/tools_read_explorer.go`, `internal/mcp/tools_explorer_ops.go`, `internal/mcp/tools_read.go`, `internal/mcp/tools_read_test.go`
  - **Verification**: `go test -count=1 ./internal/mcp/...`

- [x] Task 5: Full Quality Gate Verification & Pre-Commit Audit
  - **Scope**: Repository-wide pre-flight checks
  - **Verification**: `./scripts/check.sh`

## Status Updates

- 2026-12-11: Completed Task 5. Ran repository-wide quality gate verification via `./scripts/check.sh` (all 7 quality stages passed: code formatting, vet/staticcheck, unit and race tests, frontend check, audit leak scan, and LOC audit). Formatted `internal/mcp/tools_read_test.go` with `gofmt`.
- 2026-12-11: Completed Task 4. Implemented MCP Indirect Prompt Injection (IPI) passive data framing (`<untrusted_filesystem_data>...</untrusted_filesystem_data>`) with delimiter escape sanitization and prompt injection advisory notices across file preview, directory browsing, log retrieval, and conflict session inspection. Enforced profile-level remote path scoping and remote name verification in `validateRemoteScope`. Added unit tests in `internal/mcp/tools_read_test.go`. Verified with `go test -count=1 -race ./internal/mcp/...`.
- 2026-12-11: Completed Task 3. Hardened `IsLocalPathJailed` in `internal/services/explorer_jail.go` to iterate and inspect all intermediate path segments between the base jail and target, resolving symlinks and verifying that dangling symlinks (and their existing ancestors) cannot point outside the jail boundary. Created comprehensive test suite in `internal/services/explorer_jail_test.go`. Verified with `go test -count=1 -race ./internal/services/... -run "TestIsLocalPathJailed"`.
- 2026-12-11: Completed Task 2. Added `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox` to file download streams, enforced strict inline MIME allowlist to defeat Stored XSS from active formats (.html, .svg, .js), and added header filename sanitization in `internal/server/handlers_preview.go`. Verified with `go test -count=1 -race ./internal/server/... -run "TestHandleDownload|TestHandleExplorerPreview"`.
- 2026-12-11: Completed Task 1. Implemented Host header allowlisting (`isAllowedHost`), DNS rebinding mitigation, `Sec-Fetch-Site: cross-site` API rejection, and RFC 6761 `*.localhost` (`bisync.localhost`) zero-config local naming support in `internal/server/server.go`. Verified with `go test -count=1 -race ./internal/server/...`.
- 2026-12-11: Initialized implementation plan and task execution plan for Pre-v1.0 Security Hardening.




