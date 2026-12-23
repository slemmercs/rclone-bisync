# Task Plan: Wave 3 — Cleanup, Scope Clarity, Portability & Engine Modes

## Goal
Implement Wave 3 (`#102` Part B → `#142` → `#145` → `#135`) on `feat/wave-3-ux-portability-modes` with one verified commit per issue and a single PR at the end.

## Tasks

- [x] Task 1: `#102` (Part B) — Guarded Empty Trash Controls (`POST /api/remotes/{name}/cleanup`)
  - **Scope**: `internal/core/client/remotes.go`, `internal/services/telemetry_remotes.go`, `internal/server/handlers_remotes_cleanup.go`, `internal/server/routes.go`, `dashboard/frontend/src/components/remotes/`
  - **Verification**: `go test -count=1 -race ./internal/services/... ./internal/server/... -run 'Test.*Cleanup' && cd dashboard/frontend && npx vitest run src/components/remotes/`

- [ ] Task 2: `#142` — Dual-Context Mental Model (Scope Vocabulary, Switcher & Server-Side Audit Filter)
  - **Scope**: `dashboard/frontend/src/router/`, `dashboard/frontend/src/components/AppHeader.vue`, `dashboard/frontend/src/views/ViewAudit.vue`, `internal/audit/`, `internal/server/handlers_audit.go`
  - **Verification**: `go test -count=1 ./internal/audit/... ./internal/server/... -run TestAudit && cd dashboard/frontend && npx vitest run src/router/ src/views/ViewAudit.test.ts`

- [ ] Task 3: `#145` — Portable Configuration Bundle (`.bhub`) Export, Import & Host Migration
  - **Scope**: `internal/portability/`, `internal/server/handlers_portability.go`, `dashboard/frontend/src/components/settings/SettingsPortabilityTab.vue`
  - **Verification**: `go test -count=1 -race ./internal/portability/... ./internal/server/... -run TestPortability && cd dashboard/frontend && npx vitest run src/components/settings/`

- [ ] Task 4: `#135` — One-Way Sync & Cloud-to-Cloud Profile Engine Modes (`bisync | one_way_sync | one_way_copy`)
  - **Scope**: `internal/profiles/`, `internal/engine/runner/`, `internal/models/`, `internal/audit/`, `dashboard/frontend/src/components/profiles/`
  - **Verification**: `go test -count=1 -race ./internal/profiles/... ./internal/engine/runner/... -run 'Test.*EngineMode|Test.*OneWay'`

- [ ] Task 5: Final Wave 3 Build, Pre-Flight Check & PR
  - **Scope**: `dashboard/frontend/dist/`, `dashboard/frontend/src/types/models.gen.ts`, git push, single Wave 3 PR
  - **Verification**: `go test -count=1 -race ./internal/... && cd dashboard/frontend && npm test && npm run build && ./scripts/check.sh`

## Status Updates

- 2026-12-23: Completed Task 1 (`#102` Part B — guarded Empty Trash endpoint, per-remote lock, sync conflict check, audit logging, quota cache invalidation, and confirmation modal). Next up: Task 2 (`#142`).
