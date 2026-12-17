# Implementation Plan: v1.2.1 Audit & Defense-in-Depth Polish (BUG-1 through BUG-5)

## Proposed Changes

Eliminate the 5 residual Medium/Low audit findings uncovered in the post-v1.2.0 adversarial review:
1. Enforce fail-closed remote name validation (`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`) directly inside the `internal/profiles` domain layer so MCP, wizard bridges, and offline-daemon states cannot persist malformed remote names (`BUG-1`).
2. Standardize cross-platform (`/` and `\`) segment-based `hasPathTraversal` across HTTP handlers, MCP tools, and overlay services so legitimate daily-use filenames containing consecutive dots (e.g., `report..v2.pdf`, `2026..archive`) are no longer falsely rejected while `../` and `..\` remain blocked (`BUG-2`).
3. Make `CanaryService.CheckCanaryInDir` fail closed on non-`os.ErrNotExist` filesystem errors (such as `EACCES`), and migrate local `ExplorerService.DeleteItem` and `PurgeDir` from raw `os.RemoveAll(target)` to capability-confined `os.Root` (`root.Remove` / `root.RemoveAll`) (`BUG-3`).
4. Harden `SyncService.HandleAction` with `s.Config` / `s.Client` nil guards, enforce `HasBlockingReview` on `"force_sync"`, and propagate `context.Context` via `exec.CommandContext` to `systemctl` / `systemd-run` invocations (`BUG-4`).
5. Eliminate unlocked `s.container.Config` reads in `internal/mcp` via `s.container.GetConfig()`, enforce strict `decodeJSONBody` (`DisallowUnknownFields` + trailing-token rejection) on remote/virtual-remote POST endpoints, and document `# DASHBOARD_API_KEY=` in `config/rc-secrets.env.example` (`BUG-5`).

### Affected Components & Packages

- `internal/profiles/`:
  - `model.go`: Enforce `remoteauth.ValidateRemoteName(p.Remote)` (wrapping `ErrInvalidRemote`) inside `Profile.Validate()` for non-`"local"` remotes.
  - `validation.go`: Normalize trailing colons with `strings.TrimRight` and enforce `remoteauth.ValidateRemoteName(cleanRemote)` at the top of `ValidateRemote` before `checker == nil` / `ListRemotes` early returns.
- `internal/server/`:
  - `security_middleware.go`: Update `hasPathTraversal` to split on both `'/'` and `'\\'` so backslash traversal segments are rejected on Linux as well as Windows.
  - `handlers_explorer.go`, `handlers_operations.go`, `handlers_integrity.go`, `config_update.go`: Replace substring `strings.Contains(..., "..")` checks on file/directory paths with `hasPathTraversal(...)` (and preserve `\` rejection in `sanitizeSubPath` and filename separator rejection on uploads).
  - `handlers_remotes_mgmt.go`, `handlers_virtual_remotes.go`: Replace raw `json.NewDecoder(r.Body).Decode(&req)` with `decodeJSONBody(w, r, &req)`.
- `internal/mcp/`:
  - `output.go`: Update `hasPathTraversal` to split on both `'/'` and `'\\'`.
  - `tools_profile.go`, `tools_explorer_ops.go`, `tools_explorer_delete.go`: Replace substring `strings.Contains(..., "..")` with `hasPathTraversal(...)` and reject leading `-` on `local_path` / `remote_path`.
  - `server.go`, `tools_explorer_ops.go`, `tools_read_compiler.go`, `tools_read_explorer.go`: Replace direct `s.container.Config` field reads with `s.container.GetConfig()`.
- `internal/services/`:
  - `crypt_service.go`, `hasher_service.go`, `dedupe_service.go`: Replace substring `strings.Contains(..., "..")` on paths with segment-aware `hasPathTraversal(...)`.
  - `canary_service.go`: In `CheckCanaryInDir`, return `false, nil` only when target path fails with `os.ErrNotExist`; return `true, err` (fail-closed) on `EACCES` or unexpected `OpenRoot` / `Stat` errors.
  - `explorer_ops.go`, `explorer_purge.go`: Switch local directory `DeleteItem` canary check to `CheckCanaryInDir`, and perform local removals via `OpenJailedRoot` (`root.Remove(normRel)` / `root.RemoveAll(normRel)`), refusing `normRel == "."`.
  - `sync_actions.go`: Guard nil `s.Config` and `s.Client`, enforce `s.Review.HasBlockingReview(profileID)` on `"force_sync"`, and use `exec.CommandContext(ctx, ...)` in `"stop_sync"` and `runBisyncSystemd(ctx, ...)`.
- `config/`:
  - `rc-secrets.env.example`: Document optional `# DASHBOARD_API_KEY=` placeholder and reverse-proxy / headless API usage note.

### Technical Strategy & Data Flow

- **Zero Import Cycles**: `internal/remoteauth` does not import `internal/profiles`, allowing `internal/profiles` to directly reuse `remoteauth.ValidateRemoteName` as the single source of truth.
- **Capability-Confined Local Deletion**: Go 1.26's `*os.Root` natively supports `root.Remove(name)` and `root.RemoveAll(name)`, keeping symlink confinement enforced inside the kernel `openat2` / directory-fd boundary throughout recursive deletion.
- **LOC Budget Compliance**: Every modified Go file remains well below the 400 LOC ceiling (largest touched file is `config_update.go` / `handlers_telemetry.go` at ~150–358 LOC).

### Safety & Error Handling

- **Fail-Closed Canary Protection**: Permission-denied (`0000`) subdirectories inside a local folder will abort directory deletion/purge rather than silently reporting "no canary found".
- **Root-Purge Guard**: `DeleteItem` and `PurgeDir` explicitly reject `normRel == ""` or `normRel == "."` before invoking `root.Remove` / `root.RemoveAll`.
- **Race-Free Config Access**: All MCP reads of `Config` go through `Container.GetConfig()` (`c.mu.Lock()`), matching `Container.UpdateConfig()`.

## Verification Plan

- **Task 1**: `go test -race -count=1 ./internal/profiles/... ./internal/server/... ./internal/mcp/... ./internal/services/...`
- **Task 2**: `go test -race -count=1 ./internal/services/...`
- **Task 3**: `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all` (all 8 quality gates: formatting, static analysis, `govulncheck`, `gosec`, `betterleaks`, LOC `< 400`, race tests + coverage >= 85%, cross-builds).
