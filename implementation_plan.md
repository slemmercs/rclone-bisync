# Implementation Plan: Unified Batch A & Batch B Post-Audit Hardening

## Overview
Resolve all 18 verified adversarial code audit findings across Batch A (`internal/core/client`, `internal/core/security`, `internal/core/compiler`, `internal/config`, `main.go`) and Batch B (`internal/engine/review`, `internal/engine/runner`, `internal/models`), eliminating destructive root-wipe paths, secret reflection in RC errors, `*string` redaction bypasses, fail-open compiler boolean flags, symlink escapes during backup/restore, remote directory backup/restore loss, and runner state/session race conditions.

## Types

1. **`internal/models/review.go` — `ResolutionAction`**:
   - Add `TargetSide SyncSide` (`json:"target_side,omitempty"`) to `models.ResolutionAction` so `DecisionRestoreItem` and `DecisionAcceptDelete` explicitly record which side (`local` vs `remote`) was mutated, even if the candidate list is absent during WAL-recovered rollback.
2. **`internal/engine/review/journal.go` — `WALEntry`**:
   - Add `TargetSide models.SyncSide` (`json:"target_side,omitempty"`) to `WALEntry` and include it in `RecoverInterruptedActions` when reconstructing `models.ResolutionAction`.
3. **`internal/engine/review/backup.go` — `RemoteDirCopier` (optional extension interface)**:
   - Define an optional interface:
     ```go
     type RemoteDirCopier interface {
         CopyDir(ctx context.Context, srcFs, dstFs string, excludeRules ...[]string) (bool, error)
     }
     ```
     Implemented automatically by `*client.RcloneClient`. When `RemoteBackup` or `RestoreRemoteBackup` operates on a directory (`isDir == true`) and `client` implements `RemoteDirCopier`, it uses `CopyDir(ctx, joinRemoteFs(remoteName, srcPath), joinRemoteFs(remoteName, dstPath))` so purged remote directories can be backed up and restored recursively without breaking existing `RemoteClient` mocks.

## Files

### Task 1 Files (Batch A)
- `internal/core/client/fs_ops.go`: ValidateDestructivePath in DeleteFile/PurgeDir; ExtractRCError on non-200.
- `internal/core/client/operations.go`: ValidateDestructivePath in Purge/MoveFile/MoveDir; ExtractRCError.
- `internal/core/client/fs_read.go`: ExtractRCError on non-200; early 404 in DownloadStream; reject `[`/`]`.
- `internal/core/client/jobs.go`: Non-idempotent StopJob policy; ExtractRCError in GetJobStatus.
- `internal/core/client/remotes.go`: Non-idempotent OAuthStop/Obscure.
- `internal/core/client/client.go`: ExtractRCError in ValidateCredentials.
- `internal/core/client/client_http.go`: Respect c.sleep(ctx, ...) cancel errors.
- `internal/core/security/security.go`: Unwrap pointer/interface in isRedactableValue.
- `internal/core/compiler/compiler.go`: Strict boolean parsing; fail-closed empty flags; regular file canary check.
- `internal/config/env_writer.go`: Quote escaping round-trip in FormatEnvValue.
- `internal/config/env_migrator.go`: Resolve symlinks and acquire file lock in MigrateEnvFile.
- `main.go`: Ensure syncRunner.Close() before os.Exit in runSync.

### Task 2 Files (Batch B — `internal/engine/review`)
- `internal/models/review.go`: Add TargetSide to ResolutionAction.
- `internal/engine/review/journal.go`: Add TargetSide to WALEntry and RecoverInterruptedActions.
- `internal/engine/review/backup.go`: Symlink confinement in copyRecursive; RemoteBackupItem for directories.
- `internal/engine/review/executor.go`: Record TargetSide; fail-closed on non-404 RemoteBackup error.
- `internal/engine/review/rollback.go`: Detached rbCtx; restore directories with CopyDir; rollback via TargetSide.

### Task 2b Files (Batch B Audit Remediation & Batch A/B Regression Tests)
- `internal/engine/review/executor_conflict.go`: Capture remote backup on `DecisionKeepBoth` before overwriting remote; record `altRemotePath`.
- `internal/engine/review/rollback.go`: Revert `DecisionKeepBoth` by restoring primary path and deleting `altRemotePath`; fail closed when `fullLocal == ""` on local rollback.
- `internal/engine/review/backup_remote.go`: Fix `FormatRemoteFs` subpath handling; enforce forward-slash joining in `joinRemoteFs`.
- `internal/engine/review/journal.go`: Track in-flight `MUTATION_STARTED` entries as `Status: "interrupted"` in `RecoverInterruptedActions`.
- `internal/engine/review/backup_test.go`: Add `TestFormatRemoteFs_Subpaths` and `TestJoinRemoteFs_Conventions`.
- `internal/engine/review/executor_test.go`: Add `TestExecutor_RollbackKeepBoth` and `TestRollbackSession_UnsafePathFailsClosed`.
- `internal/engine/review/journal_test.go`: Add `TestRecoverInterruptedActions_InFlightCrash`.
- `internal/core/client/operations_test.go`: Add `TestOperations_ValidateDestructivePath_PreventsCalls`.
- `internal/config/config_test.go`: Add `TestMigrateEnvFile_ConcurrentLocking`.

### Task 3 Files (Batch B — `internal/engine/runner`)
- `internal/engine/runner/runner_run.go`: Reset non-IDLE FSM states (COMPLETED, FAILED, ABORTED, REVIEW_REQUIRED).
- `internal/engine/runner/runner_review_session.go`: File lock around activeReviewFile; preserve RESOLVED status.
- `internal/engine/runner/runner_success.go`: Always clear pending deletions/session & log audit on sync success.
- `internal/engine/runner/runner.go`: Guard waitForJobTermination on nil Client.

## Testing Plan
- `go test -race -count=1 ./internal/core/... ./internal/config/...`
- `go test -race -count=1 ./internal/engine/review/... ./tests/integration -run TestRcloneSandbox_Idempotent404Handling`
- `go test -race -count=1 ./internal/engine/...`
- `./scripts/check.sh all`

## Implementation Order
1. Task 1: Batch A Hardening (Core Client, Security, Compiler, Config, main.go) + tests.
2. Task 2: Batch B Review Engine Hardening (Review models, WAL, Backup, Executor, Rollback) + tests.
3. Task 2b: Batch B Audit Remediation & Batch A/B Regression Tests.
4. Task 3: Batch B SyncRunner Hardening (FSM reset, Session lock, Success cleanup) + tests.
