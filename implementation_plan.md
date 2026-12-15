# Implementation Plan: Universal os.OpenRoot Capability Confinement for Remaining CodeQL Alerts

## Proposed Changes

Migrate all 15 remaining open `go/path-injection` sinks across `internal/services/` and `internal/profiles/` from raw string-path `os.*` / `filepath.Walk` calls to `os.OpenRoot` (`*os.Root`) and `io/fs` (`fs.ReadDir`, `fs.WalkDir`) capability handles on branch `fix/codeql-openroot-confinement`.

### Affected Components & Packages

- `internal/services/explorer_jail.go`:
  - Add helper `openJailedRoot(rawBaseDir, relPath string) (root *os.Root, cleanBase string, relSlash string, ok bool)` that runs `IsLocalPathJailed`, computes `filepath.Rel(cleanBase, targetAbs)`, normalizes empty/root relative paths to `"."`, converts separators via `filepath.ToSlash`, and opens `os.OpenRoot(cleanBase)`.
- `internal/services/explorer_service.go` (Alerts #75, #76, #77, #78):
  - Replace `os.Stat` and `os.ReadDir` in `ListDirectory` (including whitespace folder auto-recovery) with `root.Stat(relSlash)` and `fs.ReadDir(root.FS(), relSlash)`.
- `internal/services/explorer_preview.go` (Alerts #73, #74):
  - Replace `os.Stat(targetAbs)` and `os.Open(targetAbs)` in `previewLocalFile` with `root.Stat(relSlash)` and `root.Open(relSlash)`.
- `internal/services/explorer_download.go` (Alerts #69, #70):
  - Replace `os.Stat(targetAbs)` and `os.Open(targetAbs)` in `DownloadStream` with `root.Stat(relSlash)` and `root.Open(relSlash)`.
  - Return a `rootFileReadCloser` wrapper implementing `io.ReadCloser` that closes both `*os.File` and `*os.Root` on stream completion to prevent descriptor leaks across platforms.
- `internal/services/explorer_compare.go` (Alerts #67, #68):
  - Replace `os.Stat(targetFile)` and `os.Open(targetFile)` in `hashLocalFile` with `root.Stat(relSlash)` and `root.Open(relSlash)`.
- `internal/services/explorer_move.go` (Alerts #27, #71, #72):
  - Replace `os.Stat(tSrc)` (L90), `os.Stat(targetDst)` (L132), `os.MkdirAll(cleanDstDir, 0750)` (L238), and `os.Rename(cleanTargetSrc, cleanTargetDst)` (L241) with `root.Stat`, `root.MkdirAll`, and `root.Rename` on the confined `*os.Root` handle.
- `internal/services/filter_simulator.go` (Alert #38):
  - Replace `os.Stat(cleanTarget)` and `filepath.Walk(cleanTarget, ...)` in `simulateLocal` with `root.Stat(relSlash)` and `fs.WalkDir(root.FS(), relSlash, ...)`.
- `internal/profiles/validation.go` (Alert #42):
  - In `resolveAndEnsureLocalPath`, open `root, err := os.OpenRoot(matchedRoot)` and call `root.MkdirAll(filepath.ToSlash(rel), 0750)` when `rel != "."` instead of `os.MkdirAll(safePath, 0750)`.

### Technical Strategy & Data Flow

- **Root Directory Normalization (`"."` vs `""`)**: Normalize `rel == ""` or `rel == "/"` to `"."` before calling `root.Stat`, `fs.ReadDir(root.FS(), ...)`, or `fs.WalkDir(root.FS(), ...)` to avoid `fs.ErrInvalid`.
- **Slash Normalization**: Convert all `os.Root` and `io/fs` relative arguments with `filepath.ToSlash(rel)` for cross-platform `io/fs` validity.
- **Symlink & Parent Root Behavior**: Preserve `IsLocalPathJailed` lexical + symlink checks ahead of `os.OpenRoot(cleanBase)`. If `cleanBase` itself does not exist on disk, handle `os.IsNotExist` gracefully with existing error messages (`Directory does not exist`, etc.).

### Safety & Error Handling

- Zero relaxation of canary (`RCLONE_TEST`) protections or `.review_backups` filtering.
- Keep all modified Go files strictly under the 400–500 LOC budget.
- Maintain statement test coverage ≥ 85.0%.

## Verification Plan

- Fast micro-task tests: `go test -count=1 ./internal/services/... ./internal/profiles/...`
- Quality gate pre-commit validation: `MIN_COVERAGE=85.0 ./scripts/check.sh all`
- Final push to GitHub, opening PR and verifying all GitHub CI checks + CodeQL scanning pass with 0 open alerts.
