# Implementation Plan: Batch B — Engine, Review & Runner Hardening (#161, #162, #163)

## Proposed Changes

Batch B resolves all 24 verified bugs across `internal/engine`, `internal/engine/heuristics`, `internal/engine/review`, and `internal/engine/runner` (Issues #161, #162, and #163), establishing rock-solid core sync engine behavior, memory-bounded log processing, data-loss-free review backup/rollback, and strictly coordinated state machine lifecycle transitions.

---

### Affected Components & Packages

#### 1. `internal/engine` & `internal/engine/heuristics` (Issue #161)
- **`state_machine.go`**:
  - Disallow self-transitions (`RUNNING -> RUNNING`) in `CanTransition` to eliminate concurrency duplicate hook firings.
  - Fix TOCTOU race in `SyncFSM.Reset()` by holding lock continuously or doing atomic state transition.
  - Default zero-initialized `SyncFSM{}` safely to `StateIdle`.
  - Serialize `OnTransition` listener execution, deliver in FIFO order, and wrap listeners in `defer func() { recover() }()` to prevent panic crashes.
- **`analyzers_ext.go` & `engine.go`**:
  - `ClockSkewAnalyzer`: Check `c.Local.Hash != "" && c.Remote.Hash != ""` and compare hashes. If hashes diverge, do not emit `ActionKeepLocal` with `RiskLow`! Prevent matching when `0 < delta <= 1.0s` overlaps with `TimestampRecencyAnalyzer`.
- **`analyzers.go`**:
  - `TempLockAnalyzer`: Do NOT treat `.bak` and `.old` backup files as ephemeral locks.
  - `TruncationAnalyzer`: Guard against negative sentinel sizes (`Size: -1`) immediately at start of `Analyze`.
- **`engine.go`**:
  - `EvaluateBatch`: Bound goroutines using semaphore channel *before* spawning goroutines, and respect `ctx.Done()`.
  - Guard `Evaluate` against `ctx == nil` and nil analyzer entries.
  - When `SizeDivergenceAnalyzer` flags `RiskHigh` and `ActionManual`, do not dilute or overwrite with `SuggestedAction: keep-both/keep-local`.
  - Guard against `NaN` and `Inf` floating point weights/scores prior to JSON serialization.

#### 2. `internal/engine/review` (Issue #162)
- **`backup.go` & `rollback.go`**:
  - BUG-1: Directory backup recursion — `LocalBackup` must recursively copy directory tree contents, not just `os.MkdirAll` before `os.RemoveAll` deletion!
  - BUG-1: In `RollbackSession`, rolling back `DecisionRestoreItem` must ONLY remove the newly created restored copy, NEVER deleting the original surviving source file.
  - BUG-2: `ResolveSafePath` must evaluate symlinks and verify the resolved real target path is enclosed within `LocalRoot`. Validate `sessionID` with `IsValidSessionID`.
  - BUG-3: For remote deletions/conflict backups, if `RemoteBackup` fails with a non-404 error, fail immediately instead of silently continuing without a backup.
  - BUG-4: In `RollbackSession`, if backup restore fails or backup is missing, record error and do NOT mark status as `"rolled_back"` or log `ROLLBACK_COMPLETED`.
  - BUG-5: In `journal.go`, record `BackupPath` and `IsDir` in `WALEntry`. Use robust collision-free action ID generation.
  - BUG-6: `ClassifyError`: Strictly parse HTTP status codes or match word boundaries, never raw substring `"404"` / `"409"` matching in filenames/paths!
  - BUG-7: In `discovery.go`, validate path confinement before `os.Stat(filepath.Join(localRoot, path))`. Skip `.review_backups` and bound directory traversal. Normalize `.conflict1` and `.sync-conflict-...`.
  - BUG-8: Validate `IsValidSessionID(session.ID)` in `ArchiveSession`. In `ReadWAL`, configure 1 MiB scanner buffer and segment-based path traversal validation.
  - BUG-9: Fix `stat.Bsize <= 0` in `CheckFreeDiskSpace`.

#### 3. `internal/engine/runner` (Issue #163)
- **`runner.go`**:
  - BUG-1: Match both `TIMEOUT` and `JOB_TIMEOUT` (and handle `MONITOR_ERROR`) for stopping rclone jobs. Poll `GetJobStatus` with detached context after `StopJob` until confirmed terminated before releasing profile flock.
  - BUG-5: Add `Close()` to `SyncRunner` or safely clean up logger/audit resources created by `NewSyncRunner`.
- **`runner_failure.go` & `runner_success.go`**:
  - BUG-2: Avoid unbounded `os.ReadFile` OOM on daemon logs. Tail the last 64KB, slice on valid UTF-8 line boundaries, and filter lines by `runID` / `jobID` / `profileID` to eliminate cross-profile pollution.
- **`runner_review_session.go` & `runner_success.go`**:
  - BUG-3: Do not overwrite an existing review session if it is in `APPLYING` state. Ensure `existing.ProfileID == sess.ProfileID` before clearing or merging review/pending deletions files.
- **`runner_run.go` & `runner_success.go`**:
  - BUG-4: If previous run left `r.FSM` in `StateReviewRequired`, allow clean transition or reset to `StateQueued` when a new run begins, avoiding stuck `REVIEW_REQUIRED` state.
  - BUG-6: In `handleSyncSuccess`, add bounded context timeout for `StartIntegrityCheck` and guard against typed-nil `IntegrityVerifier`.
  - BUG-7: Update `notificationState` and save to disk when `TriggerBisync` fails in `dispatchStage`.
- **`runner_audit.go`**:
  - BUG-8: Uniformly use `r.profileIdentity()` across audit and review session logic.

---

## Verification Plan

- `go test -race -count=1 ./internal/engine/...`
- `go test -race -count=1 ./internal/engine/heuristics/...`
- `go test -race -count=1 ./internal/engine/review/...`
- `go test -race -count=1 ./internal/engine/runner/...`
- `go test -count=1 ./...`
- `go vet ./...`
- `./scripts/check.sh all`

