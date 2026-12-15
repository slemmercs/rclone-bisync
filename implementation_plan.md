# Implementation Plan: Batch C Hardening (Profiles & Scheduler - Issues #164, #165)

## Overview
Harden the profile management, flag compilation, and job scheduling subsystems (`internal/profiles/*` and `internal/core/compiler/*`) against all 16 verified adversarial audit findings in Issues #164 and #165, eliminating `--onedrive-delta` and process-global flag compilation failures, symlink escapes in local path provisioning, shallow-copy store data races, unconfirmed live resync leaks, Rclone RC cohort option pollution, `StatusPaused` infinite retry loops, and orphaned running jobs on context cancellation.

The work is structured into two sequential, atomic tasks:
1. **Task 1 (Issue #164 — Profile Store, Service, Builder, Validation, Resync Gate & Compiler Hardening)**
2. **Task 2 (Issue #165 — Scheduler, Dispatcher, Cohort Option Restoration & Worker Lifecycle Hardening)**

Each task includes dedicated unit and `-race` regression tests and concludes with a line-by-line adversarial code review before checkpointing.

## Types

1. **`internal/profiles/model.go` — Validation Error Sentinels**:
   - Add `ErrInvalidMaxDelete = errors.New("invalid max_delete: must be a non-negative integer or percentage between 0% and 100%")`.
2. **`internal/profiles/worker.go` — Schedule Guard Constant**:
   - Add `const MinScheduleInterval = 1 * time.Minute` to reject sub-minute schedule durations from corrupt disk configurations.
3. **`internal/profiles/dispatcher.go` — `QueueItem` Job Cancellation Context**:
   - Extend `QueueItem` with per-job lifecycle cancellation fields:
     ```go
     type QueueItem struct {
         ProfileID   string
         Opts        SyncOptions
         Signature   EngineSignature
         TargetFlags ProcessGlobalFlags
         EnqueuedAt  time.Time
         StartedAt   *time.Time
         ErrCh       chan error
         ctx         context.Context
         cancel      context.CancelFunc
     }
     ```

## Files

### Task 1 Files (Issue #164)
- `internal/core/compiler/compiler.go`: Register `--onedrive-delta`, `--checkers`, `--transfers`, `--bwlimit`, `--checksum`, `--slow-hash` in `CLIToRCMap`.
- `internal/profiles/builder.go`: Strip process-global flags using `FilterProcessGlobalTokens(customTokens)` before appending to bisync arguments.
- `internal/profiles/validation.go`: Allow `"local"` remote in `ValidateRemote`; path-segment dot-dot check & ancestor symlink evaluation in `resolveAndEnsureLocalPath`.
- `internal/profiles/validator.go`: Add `--rc-web-gui`, `--daemon`, `--pid-file`, `--password-command`, `--ask-password` to `ProhibitedFlags`.
- `internal/profiles/model.go` & `internal/profiles/model_options.go`: Add `(p *Profile) Clone() *Profile` and `(m MaxDeleteValue) Validate() error`; validate `RemotePath` on local remote, validate `MaxDelete` and `CustomFlags` in `Validate()`.
- `internal/profiles/store.go` & `internal/profiles/store_history.go`: Deep copy via `p.Clone()` across `Get`, `List`, `Save`, `GetHistory`, and `Rollback`; add atomic `Create` and `Update` methods; set `Action: "ROLLED_BACK"` in `Rollback`.
- `internal/profiles/service.go` & `internal/profiles/resync_gate.go`: Validate `RemotePath` on local remotes; use atomic `Create`/`Update`; return wrapped `ErrInvalidConfirmationToken` when tickets authority is nil; fail closed and return scheduler error in `TriggerSyncWithOptions`.
- `internal/profiles/engine_signature.go`: Reject `NaN`/`Inf` in `ParseProcessGlobalFlags`; quote tokens in `StripProcessGlobalFlags`.

### Task 2 Files (Issue #165)
- `internal/profiles/engine_signature.go` & `internal/profiles/dispatcher.go`: Add `ToMainOptionsWithBaseline`; merge unset options with baseline in `switchSignatureLocked`; sort `ActiveJobs` deterministically in `GetQueueSnapshot`.
- `internal/profiles/worker.go` & `internal/profiles/scheduler_exec.go`: Filter `StatusPaused` in `enqueueScheduledSync`; re-fetch profile after sync before computing `NextSync` and threshold; no background goroutine for manual schedules; enforce `MinScheduleInterval`.
- `internal/profiles/scheduler.go`, `internal/profiles/scheduler_admission.go`, `internal/profiles/dispatcher.go`, `internal/profiles/worker.go`: Cancel active job context on caller cancellation or `StopProfile`; guard `Start()` against stopped resurrection race.

## Verification Plan
- Task 1: `go test -race -count=1 ./internal/profiles/... ./internal/core/compiler/...`
- Task 2: `go test -race -count=1 ./internal/profiles/... ./internal/app/...`
- End-to-end: `./scripts/check.sh all`
