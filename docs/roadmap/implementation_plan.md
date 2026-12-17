# Implementation Plan: CodeQL os.Root Confinement Completion & Coverage Headroom (>86.5%)

## Proposed Changes

Eliminate all 7 open High-severity CodeQL `go/path-injection` alerts by completing the migration to Go 1.26 `*os.Root` (`OpenJailedRoot`) across `canary_service.go`, `explorer_copy.go`, and `explorer_ops.go`, and expand deterministic unit test coverage across low-coverage internal modules so total statement coverage stays comfortably above `86.5%` (well clear of the `85.0%` Nightly Deep Quality threshold on headless CI runners).

### Affected Components & Packages

- `internal/services/canary_service.go`: Refactor `CreateCanary` local branch (Alert #83) to open capability root via `OpenJailedRoot(rawBase, cleanPath)` and verify directory existence via `root.Stat(normDirRel)` prior to `root.OpenFile` / `root.Chtimes`.
- `internal/services/explorer_copy.go`: Refactor `CopyItemWithOptions` local source check (Alert #84) and local destination check (Alert #85) to inspect paths exclusively via `OpenJailedRoot` and `srcRoot.Stat(normSrc)` / `dstRoot.Stat(normDst)`.
- `internal/services/explorer_ops.go`: Refactor `UploadFile` local branch (Alerts #86, #87, #88, #89) to confine all filesystem operations inside `*os.Root` (`root.Stat`, `root.Lstat`, `root.OpenFile` with CSPRNG+PID `.upload-<pid>-<randhex>.tmp` and `O_CREATE|O_EXCL|O_WRONLY`, `(*os.File).Chmod(0600)`, `root.Remove`, and `root.Rename`). Also use `os.OpenRoot(tmpDir)` for remote upload staging.
- Unit Test Suites (Coverage Headroom):
  - `internal/services/remote_wizard_overlays_test.go`: Cover `overlayTargetMatches`, `findDependentOverlays` (`DumpConfig` + `ListRemotes` fallback), and `applyCryptOverlay` / `applyHasherOverlay` rollback paths.
  - `internal/services/dedupe_service_test.go`: Cover `ExecuteDedupeBatch` (`keep`, `delete`, `rename`, canary/traversal rejection, audit logging, `TriggerResync`, and `partial_success` / `error` status aggregation).
  - `internal/server/server_test.go` & `internal/mcp/tools_profile_test.go`: Cover `propagateConfigLocked` (standalone service propagation), `getLogger`, `FormatMajorMinor`, `handleUpdateProfile` field validations, and `handleDeleteProfile` / `handleRollbackProfile` ticket confirmation flows.
  - `internal/core/client/` & `internal/remoteauth/`: Cover `parseRetryAfter` (seconds, HTTP-date, clamping, past timestamps), `ExtractRCError` truncation, and `collectSessionEnvironment` with deterministic `t.Setenv` values.

### Technical Strategy & Data Flow

- **Capability-Confined Local Upload (`UploadFile`)**:
  1. Validate `cleanFileName` and verify `destRel` via `isLocalPathJailed`.
  2. Call `root, _, normDirRel, err := OpenJailedRoot(rawBase, cleanDirPath)`:
     - Map `errors.Is(err, os.ErrPermission)` -> `"Directory traversal forbidden"`.
     - Map `os.IsNotExist(err)` -> `"Target directory does not exist: ..."`.
  3. Verify `fi, err := root.Stat(normDirRel)` is an existing directory.
  4. Guard `root.Lstat(normDestRel)` against overwriting a directory or symlink.
  5. Generate an 8-byte `crypto/rand` hex suffix and open `normTmpRel` via `root.OpenFile(normTmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)` with `defer root.Remove(normTmpRel)`.
  6. Stream bounded `io.LimitReader(reader, MaxUploadFileSize+1)`, apply `tmpFile.Chmod(0600)` on the open file descriptor (race-free `fchmod`), close `tmpFile`, and atomically commit via `root.Rename(normTmpRel, normDestRel)`.
- **Capability-Confined Copy & Canary Creation**:
  - In `CopyItemWithOptions`, use `OpenJailedRoot` + `srcRoot.Stat` for local source validation, and `OpenJailedRoot` + `dstRoot.Stat` for local destination directory detection (treating `os.IsNotExist` on `OpenRoot(cleanBase)` as non-existent destination directory when rclone will create it, preserving remote-to-local copy semantics without calling `os.Stat`).
  - In `CreateCanary`, use `OpenJailedRoot` + `root.Stat(normDirRel)` (checking `fi.IsDir()`), eliminating `os.Stat(targetDir)`.

### Safety & Error Handling

- **Zero Unconfined Path Sinks**: No `os.Stat`, `os.Lstat`, `os.CreateTemp`, `os.Remove`, `os.Chmod`, or `os.Rename` receives user-influenced local paths.
- **Canary & Symlink Invariants**: Preserves all existing `RCLONE_TEST` canary blocks, symlink-overwrite blocks, 64 MB upload stream limits, and existing error messages asserted by unit/API tests.
- **400 LOC Ceiling**: Removing duplicate manual path-prefix boilerplate reduces LOC in `canary_service.go` (~293 -> ~265 LOC) and `explorer_copy.go` (~365 -> ~335 LOC) while keeping `explorer_ops.go` (~295 LOC) well under the 400 LOC check gate.

## Verification Plan

- Targeted race tests per task:
  - `go test -race -count=1 ./internal/services/...`
  - `go test -race -count=1 ./internal/server/... ./internal/mcp/... ./internal/core/client/... ./internal/remoteauth/...`
- Full Nightly simulation gate:
  - `ENV -i` / headless-safe `RUN_RACE=true MIN_COVERAGE=85.0 ./scripts/check.sh all` verifying total statement coverage `>= 86.5%` and all 8 quality checks passing.
