# Implementation Plan: Wave 2 — Core UX & Safety

## Proposed Changes

Implement Wave 2 on branch `feat/wave-2-core-ux-safety` (branched from `origin/main` @ `e0088b1`), with one commit per issue and a single PR at the end:

1. **`#136` — Session-Level Scope Lock / Cross-Remote Toggle** *(Completed: `e997c9a`)*
   - Non-persistent `sessionCrossRemoteUnlocked` ref in `useExplorerPanes.ts`, lock/unlock toggle in `ExplorerToolbar.vue`, amber warning banner in `ViewExplorer.vue`.
2. **`#192` — Generic HTTP Webhook & Apprise-Compatible Notifier** *(Completed: `1a45cc1`)*
   - Apprise API preset and JSON-escaped `text/template` custom webhook engine in `internal/core/notifier/webhook.go`.
   - Secret masking, config validation, `POST /api/notifications/test`, runner dispatch hooks, and `SettingsAlertsTab.vue` UI.
3. **`#138` — Guided Profile Onboarding & Canary Auto-Initializer Stepper**
   - Pre-flight, mkdir, and dual-endpoint canary seeding endpoints in `internal/server/handlers_onboarding.go` reusing `CanaryService`, `RcloneClient`, and existing `POST /api/profiles/{id}/resync/preview`.
   - Cohesive `ProfileOnboardingStepper.vue` integrated into `ProfileManagerModal.vue` (shown automatically after creating a profile, and accessible from the profile list via a Setup button).
4. **`#102` (Part A Only) — Read-Only Remote Quota Visualization**
   - Capability check (`operations/fsinfo`) before `operations/about` with 5-min TTL cache (30–60s for errors), stale-while-revalidate, bounded concurrency, and singleflight coalescing.
   - Read-only capacity bar, conditional trash badge, `Quota: Unmetered` state, and subtle error indicator in `RemoteCard.vue` / `ViewRemotes.vue`.
5. **`#191` (Full) — Automated MCP Protocol Compliance & Sandbox Smoke Test**
   - `internal/mcp/protocol_test.go` covering `initialize`, `tools/list` schemas, malformed JSON-RPC, path jails, confirmation ticket gates, secret redaction, and SSE transport hardening.
   - `cmd/mcpsmoke/main.go` and `scripts/run-sandbox.sh --smoke-mcp`.

### Affected Components & Packages

- `internal/server/handlers_onboarding.go`, `internal/server/handlers_onboarding_test.go`, `internal/server/routes.go`
- `dashboard/frontend/src/components/profiles/ProfileOnboardingStepper.vue`, `ProfileOnboardingStepper.test.ts`, `ProfileManagerModal.vue`, `ProfileListTab.vue`
- `internal/services/telemetry_remotes.go`, `internal/core/client/remotes.go`, `dashboard/frontend/src/components/remotes/RemoteCard.vue` (`#102` Part A)
- `internal/mcp/protocol_test.go`, `cmd/mcpsmoke/main.go`, `scripts/run-sandbox.sh` (`#191`)

### Technical Strategy & Data Flow

- Reuse `ProfileService.Get(id)`, `CanaryService.CanaryExists`, `CanaryService.CreateCanary`, `RcloneClient.ListDirectory`, `RcloneClient.Mkdir`, and existing `POST /api/profiles/{id}/resync/preview`.
- Expand `~` cleanly for local paths and enforce `os.OpenRoot` / `IsLocalPathJailed` confinement for local existence/canary checks.
- Keep Go backend files under ~400–500 LOC.

### Safety & Error Handling

- Local directory creation and canary seeding respect path confinement and never overwrite existing `RCLONE_TEST` files.
- Errors are returned as structured `models.ErrorResponse` payloads with appropriate HTTP status codes (`400`, `404`, `503`).
- `POST /api/profiles/{id}/resync/preview` remains dry-run only; baseline approval stays gated in the review workflow.

## Verification Plan

- Task 3 (`#138`): `go test -count=1 ./internal/server/... -run TestOnboarding && cd dashboard/frontend && npx vitest run src/components/profiles/ProfileOnboardingStepper.test.ts`
- Final Wave 2 verification: `go test -count=1 -race ./internal/...`, `cd dashboard/frontend && npm test && npm run build`, `./scripts/run-sandbox.sh --smoke-mcp`, and `./scripts/check.sh`.
