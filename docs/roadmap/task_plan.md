# Task Plan: Fix Explorer Remote Scoping Default Lock

## Goal
Ensure Explorer Remote Scoping defaults to locked to the active profile's remote (`LockExplorerRemote: true`) and persists across daemon/server restarts, instead of resetting to unlocked (`false`).

## Tasks

- [x] Task 1: Configure Default Locked Explorer Remote Scoping in Backend & Env Files
  - **Scope**:
    - `internal/config/config.go`
    - `internal/config/config_test.go`
    - `bisync.env`
    - `config/bisync.env.example`
    - `docs/TECHNICAL_REFERENCE.md`
  - **Verification**: `go test -v -count=1 ./internal/config/... -run TestLoadConfig && MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`

## Status Updates

- 2026-12-13: Completed Task 1. Populated `LockExplorerRemote: getEnvBool("GLOBAL_LOCK_EXPLORER_REMOTE", true)` in `cfg.GlobalDefaults` during `LoadConfig()`, defaulted `GLOBAL_LOCK_EXPLORER_REMOTE=true` in `bisync.env` and `config/bisync.env.example`, updated documentation in `docs/TECHNICAL_REFERENCE.md`, and added unit tests in `internal/config/config_test.go` asserting default lock status and explicit override support. Verified with all 8 stages of `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`.
- 2026-12-13: Initialized task plan from implementation_plan.md to fix explorer remote scoping default lock.













