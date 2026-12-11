# Implementation Plan: Pre-v1.0 Security Hardening & Zero-Config Local Naming

## Proposed Changes

Implement security hardening across the 4 key vectors identified for the web control plane and MCP agent interfaces, plus RFC 6761 zero-config local naming (`*.localhost`):

1. **Host Header Validation, DNS Rebinding Protection & `Sec-Fetch-Site` Guard**:
   - Subsystem: `internal/server/server.go`.
   - Validate `r.Host` against trusted host patterns (`localhost`, `*.localhost` including `bisync.localhost`, `*.local`, `*.lan`, loopback `127.0.0.0/8`, `::1`, RFC1918 private IPs, CGNAT/Tailscale `100.64.0.0/10`, and configured server bind address).
   - Check `Sec-Fetch-Site`: reject `cross-site` requests targeting `/api/*` unless authorized with `DASHBOARD_API_KEY`.
   - Expand `isAllowedOrigin` and `isAllowedHost` to support `*.localhost`.

2. **File Preview & Download Hardening (Stored XSS & Sniffing Protection)**:
   - Subsystem: `internal/server/handlers_preview.go`.
   - Set `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox` on file download/preview responses.
   - Enforce strict inline MIME allowlist for `/api/explorer/download?inline=true` (`application/pdf`, `image/png`, `image/jpeg`, `image/gif`, `image/webp`). Force `Content-Disposition: attachment` for executable/active document formats (`.html`, `.htm`, `.svg`, `.xml`, `.xhtml`, `.js`).
   - Sanitize `filename` parameter in `Content-Disposition` header to prevent header injection.

3. **Path Jail Dangling Symlink Escape Hardening**:
   - Subsystem: `internal/services/explorer_jail.go`.
   - Inspect intermediate path components during ancestor traversal when `filepath.EvalSymlinks` returns `os.ErrNotExist`.
   - If an intermediate path component exists as a dangling symlink (detected via `os.Lstat`), reject traversal or resolve its target safely against `realBase`, preventing jail escape via dangling symlink creation.

4. **MCP Indirect Prompt Injection (IPI) Defense & Remote Path Confinement**:
   - Subsystem: `internal/mcp/`.
   - Wrap untrusted file contents, directory listings, conflict candidates, and log streams with passive data framing / delimiters (`<untrusted_filesystem_data>...</untrusted_filesystem_data>`) and prompt-injection advisory warnings.
   - For remote targets, enforce profile-level path confinement when `profile_id` is supplied.

### Affected Components & Packages

- `internal/server/server.go`: `ServeHTTP`, `isAllowedHost`, `isAllowedOrigin`, `isAllowedSecFetchSite`.
- `internal/server/server_test.go`: Comprehensive unit tests for `Host`, `Origin`, and `Sec-Fetch-Site`.
- `internal/server/handlers_preview.go`: Security headers, inline MIME allowlist, filename sanitization.
- `internal/server/handlers_preview_test.go`: Test download/preview security headers and attachment enforcement.
- `internal/services/explorer_jail.go`: `IsLocalPathJailed` symlink handling and ancestor inspection.
- `internal/services/explorer_jail_test.go`: Unit tests for dangling symlink jail escape attempts.
- `internal/mcp/tools_read_explorer.go`, `internal/mcp/tools_explorer_ops.go`, `internal/mcp/tools_read.go`: IPI framing and remote scoping.
- `internal/mcp/tools_read_test.go`: Unit tests for MCP untrusted data framing.

### Technical Strategy & Data Flow

- Server middleware intercepts requests at the earliest point in `ServeHTTP`, validating `r.Host` before any routing or parsing.
- Browser preview responses receive sandboxed CSP preventing any script execution even on the same origin.
- Jail evaluation ensures that no path component can traverse outside the jail root regardless of symlink existence or dangling state.
- MCP tools frame dynamic filesystem output with clear isolation delimiters to guide LLM parsers.

### Safety & Error Handling

- All security rejections emit structured HTTP 403 Forbidden responses with standardized error envelopes.
- No disruption to legitimate localhost/LAN/Tailscale access or existing test suites.

## Verification Plan

- `go test -count=1 ./internal/server/...`
- `go test -count=1 ./internal/services/... -run "TestJail|TestExplorer"`
- `go test -count=1 ./internal/mcp/...`
- `./scripts/check.sh`


