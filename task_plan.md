# Task Plan: Universal os.OpenRoot Capability Confinement for Remaining CodeQL Alerts

## Goal
Migrate all 15 remaining open `go/path-injection` sinks across `internal/services/` and `internal/profiles/` from raw string-path `os.*` / `filepath.Walk` calls to `os.OpenRoot` (`*os.Root`) and `io/fs` capability handles on branch `fix/codeql-openroot-confinement`.

## Tasks

- [x] Task 1: Explorer Read, Stream, Compare, Preview & Browse Services (`explorer_jail.go`, `explorer_service.go`, `explorer_preview.go`, `explorer_download.go`, `explorer_compare.go`)
  - **Scope**: Add `openJailedRoot` helper; migrate `ListDirectory` (alerts #75-#78), `previewLocalFile` (alerts #73, #74), `DownloadStream` (alerts #69, #70), `hashLocalFile` (alerts #67, #68).
  - **Verification**: `go test -count=1 ./internal/services/...`

- [x] Task 2: Move, Filter Simulator & Profiles Validation (`explorer_move.go`, `filter_simulator.go`, `internal/profiles/validation.go`)
  - **Scope**: Migrate `MoveItem` (alerts #27, #71, #72), `simulateLocal` (alert #38), `resolveAndEnsureLocalPath` (alert #42).
  - **Verification**: `MIN_COVERAGE=85.0 ./scripts/check.sh all`

## Status Updates
- 2026-12-16: Initialized branch `fix/codeql-openroot-confinement` and task plan from implementation_plan.md.
- 2026-12-16: Completed Task 1 (migrated Explorer Read, Stream, Compare, Preview & Browse to `os.OpenRoot` / `fs.ReadDir`, eliminating sinks for alerts #67-#78). All unit tests passed with `-race`.
- 2026-12-16: Completed Task 2 (migrated `MoveItem`, `simulateLocal`, and `resolveAndEnsureLocalPath` to `os.OpenRoot` / `fs.WalkDir`, eliminating sinks for alerts #27, #38, #42). Verified 8/8 quality gates.

