# Task Plan: Wave 3 — Guarded Trash Cleanup & Encrypted Backup/Restore

## Goal
Implement Wave 3 on `feat/wave-3-ux-portability-modes`: keep `#102` Part B (`ccd4da5`), defer `#142` & `#135` per owner comments, and implement simplified `#145` (Encrypted Backup/Restore).

## Tasks

- [x] Task 1: `#102` (Part B) — Guarded Empty Trash Controls (`ccd4da5`)
  - **Scope**: `internal/core/client/remotes.go`, `internal/services/telemetry_remotes.go`, `internal/server/handlers_remotes_cleanup.go`, `internal/server/routes.go`, `dashboard/frontend/src/components/remotes/`
  - **Verification**: Passed (`go test -count=1 -race ./internal/server/... -run TestHandleRemoteCleanup && npx vitest run src/components/remotes/`)

- [x] Task 2: `#145` — Simplified Encrypted Backup/Restore (`e9a4769`)
  - **Scope**: `internal/portability/`, `internal/audit/taxonomy.go`, `internal/server/handlers_backup.go`, `internal/server/routes.go`, `cli_backup.go`, `main.go`, `dashboard/frontend/src/components/settings/SettingsBackupTab.vue`, `dashboard/frontend/src/components/ModalGlobalSettings.vue`
  - **Verification**: Passed (`go test -count=1 -race ./internal/portability/... ./internal/server/... -run 'TestBackup|TestHandleBackup' && npx vitest run src/components/settings/`)

- [x] Task 3: Final Wave 3 Build, Pre-Flight Check & PR
  - **Scope**: `dashboard/frontend/dist/`, git push, Wave 3 PR
  - **Verification**: `cd dashboard/frontend && npm run build && npm test && ./scripts/check.sh`

## Status Updates

- 2026-12-23: Completed Task 1 (`#102` Part B, `ccd4da5`).
- 2026-12-23: Checked issue comments — `#142` and `#135` deferred, `#145` simplified to Encrypted Backup/Restore. Completed Task 2 (`#145`, `e9a4769`).
- 2026-12-23: Completed frontend build (`npm run build`), full Vitest suite (`25 files / 131 tests passed`), and running `./scripts/check.sh`.
