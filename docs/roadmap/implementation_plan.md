# Implementation Plan: Batch D Hardening (Domain Services — Issues #166, #167)

## Proposed Changes

Harden the domain service layer (`internal/services/*`, with supporting recursive listing in `internal/core/client/fs_ops.go`, model cloning in `internal/models/integrity.go`, and profile DI wiring in `internal/app/container_profiles.go`) against all 17 verified adversarial audit findings across Issues **#166** (Pass 7 — 8 findings) and **#167** (Pass 8 — 9 findings), delivering regression tests (`-race`) and a mandatory line-by-line adversarial code audit at the end of each subtask.

The work is structured into two sequential, atomic tasks:
1. **Task 1 (Issue #166 — Explorer, Canary, Path Jail, Binary/UTF-8 Preview & UploadDock)**
2. **Task 2 (Issue #167 — Log Redaction, Integrity Concurrency, Filter Simulator, Review Scoping/Archive Safety, Config Encryption & Telemetry)**

### Affected Components & Packages

- `internal/core/client/`: `fs_ops.go` (recursive listing `operations/list` with canary detection).
- `internal/services/`:
  - `canary_service.go`: Fail-closed recursive canary check and jailed local exists.
  - `explorer_jail.go`: Segment-aware traversal check, fail-closed symlink evaluation.
  - `explorer_copy.go`: Canary protection (direct file copy block + symmetric local walk & RC filter exclusion).
  - `explorer_ops.go`: Canary check in `DeleteItem`, safe uploads with size limit & jailed dest.
  - `explorer_purge.go`: Canary check in `PurgeDir`, nil response guard in `GetPublicLink`.
  - `explorer_move.go`: Segment-aware traversal, canary check on directory moves.
  - `explorer_compare.go`: Segment-aware traversal, explicit client-unconfigured error on remote stat.
  - `mime_types.go`: Early NUL and UTF-8 validation before extension trust, `truncateUTF8`.
  - `explorer_preview.go`: Safe rune truncation and full-buffer binary sniffing.
  - `upload_dock.go`: Profile-scoped sync checks and bounded history eviction.
- `internal/models/`: `integrity.go` (`Clone()` method).
- `internal/app/`: `container_profiles.go` (`ReviewService.Profiles` wiring).

### Technical Strategy & Data Flow

- **Canary Exclusion in Copy**: In `CopyItemWithOptions`:
  1. Direct file copies from/to `RCLONE_TEST` are blocked.
  2. For directory copies (`isDir == true`), directory-copy exclusion is enforced symmetrically on both storage paths:
     - Local directory walk: skip any entry where `d.Name() == CanaryFilename`.
     - Remote RC sync/copy: pass `_filter: {"ExcludeRule": [..., "RCLONE_TEST", "**/RCLONE_TEST"]}` so server-side copies also skip nested `RCLONE_TEST` files.
- **Fail-Closed Remote Canary Check**: Remote `CanaryInDir` uses `operations/list` (`recurse: true`) via `RcloneClient.ListDirectoryRecursive` and `CanaryService.CheckCanaryInDir`, failing closed on listing errors across `CanaryInDir`, `DeleteItem`, `PurgeDir`, and `MoveItem`.
- **Path Confinement**: Replace substring `".."` checks with segment-based `hasPathTraversal` to allow legitimate filenames like `report..pdf`. Harden `IsLocalPathJailed` so non-existent bases with external ancestor symlinks or dangling symlinks fail closed (`false`).

### Safety & Error Handling

- Zero fail-open assumptions: canary listing failures and symlink resolution failures halt destructive or copy operations immediately.
- 64 MB ceiling on file uploads via `io.LimitReader`.
- All Go backend files remain strictly within the ~400–500 LOC budget.

## Verification Plan

- Task 1: `go test -race -count=1 ./internal/services/... ./internal/core/client/... ./internal/server/...`
- Task 2: `go test -race -count=1 ./internal/services/... ./internal/config/... ./internal/app/...`
- Full pre-flight check: `./scripts/check.sh all`
