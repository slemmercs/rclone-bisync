# Task Plan: Wave 2 — Core UX & Safety

## Goal
Implement Wave 2 (`#136` → `#192` → `#138` → `#102` Part A → `#191` full) on `feat/wave-2-core-ux-safety` with strictly one task per turn, verified commits, and a single PR.

## Tasks

- [x] Task 1: `#136` — Session-Level Scope Lock / Cross-Remote Toggle in Explorer Toolbar
  - **Scope**: `useExplorerPanes.ts`, `useExplorerPanes.test.ts`, `ExplorerToolbar.vue`, `ViewExplorer.vue`
  - **Verification**: `cd dashboard/frontend && npx vitest run src/composables/useExplorerPanes.test.ts` (Passed; committed `e997c9a`)

- [x] Task 2: `#192` — Generic HTTP Webhook & Apprise-Compatible Notifier
  - **Scope**: `internal/config/`, `internal/models/`, `internal/core/notifier/`, `internal/engine/runner/`, `internal/server/`, `SettingsAlertsTab.vue`, `stores/settings.ts`, `types/models.ts`
  - **Verification**: `go test -count=1 ./internal/core/notifier/... ./internal/engine/runner/... ./internal/server/... -run 'Test.*Webhook|Test.*Notification|TestSendWatchdogPing' && go build ./...` (Passed; committed `1a45cc1`)

- [x] Task 3: `#138` — Guided Profile Onboarding & Canary Auto-Initializer Stepper
  - **Scope**: `internal/server/handlers_onboarding.go`, `internal/server/handlers_onboarding_test.go`, `internal/server/routes.go`, `dashboard/frontend/src/components/profiles/ProfileOnboardingStepper.vue`, `ProfileOnboardingStepper.test.ts`, `ProfileManagerModal.vue`, `ProfileListTab.vue`
  - **Verification**: `go test -count=1 ./internal/server/... -run TestOnboarding && cd dashboard/frontend && npx vitest run src/components/profiles/ProfileOnboardingStepper.test.ts` (Passed)

- [x] Task 4: `#102` (Part A) — Read-Only Remote Quota Visualization
  - **Scope**: `internal/services/telemetry_remotes.go`, `internal/services/telemetry_quota.go`, `internal/services/telemetry_quota_test.go`, `internal/services/telemetry_service.go`, `internal/core/client/remotes.go`, `dashboard/frontend/src/components/remotes/RemoteCard.vue`, `dashboard/frontend/src/components/remotes/RemoteCard.test.ts`
  - **Verification**: `go test -count=1 -race ./internal/services/... -run TestQuota && cd dashboard/frontend && npx vitest run src/components/remotes/RemoteCard.test.ts` (Passed)

- [x] Task 5: `#191` (Full) — MCP Protocol Compliance, Schema Integrity & Sandbox Smoke Test
  - **Scope**: `internal/mcp/protocol_test.go`, `cmd/mcpsmoke/main.go`, `scripts/run-sandbox.sh`
  - **Verification**: `go test -count=1 -v ./internal/mcp/... -run TestMCPProtocol && ./scripts/run-sandbox.sh --smoke-mcp` (Passed: `server=bisync-hub tools=28 resources=2`)

- [x] Task 6: Final Wave 2 Build, Pre-Flight Check & PR
  - **Scope**: `dashboard/frontend/dist/`, `dashboard/frontend/src/types/models.gen.ts`, gosec/gofmt fixes, git push, single Wave 2 PR
  - **Verification**: `go test -count=1 -race ./internal/... && cd dashboard/frontend && npm test && npm run build && ./scripts/check.sh` (Passed 8/8)

## Status Updates

- 2026-12-23: Completed Task 6. Rebuilt `dashboard/frontend/dist/`, regenerated `models.gen.ts`, fixed `gofmt` + 2 `gosec` findings (`G703`, `G118`), passed `go test -race`, Vitest (24/24 files, 127 tests), Vite build, and `./scripts/check.sh` (8/8). Pushing and opening Wave 2 PR.
- 2026-12-23: Completed Task 5 (`#191`). Added `internal/mcp/protocol_test.go`, `cmd/mcpsmoke/main.go`, and `scripts/run-sandbox.sh --smoke-mcp`; verified live SSE smoke test (`tools=28 resources=2`). Next: Task 6 (Final Build, Pre-Flight Check & PR).
- 2026-12-23: Completed Task 4 (`#102` Part A). Added capability-gated, TTL-cached, singleflight quota lookups with bounded concurrency and updated `RemoteCard.vue` read-only quota states + tests. Next: Task 5 (`#191`).
- 2026-12-23: Completed Task 3 (`#138`). Added onboarding preflight/mkdir/seed-canaries handlers, `ProfileOnboardingStepper.vue`, modal wiring, Go tests, and Vitest tests. Next: Task 4 (`#102` Part A).
- 2026-12-23: Replaced completed Dec 20 plan with Wave 2 plan (`#136` and `#192` already committed as `e997c9a` and `1a45cc1`). Starting Task 3 (`#138`).
