# Implementation Plan: Wave 3 — Cleanup, Scope Clarity, Portability & Engine Modes

## Proposed Changes

Implement Wave 3 on branch `feat/wave-3-ux-portability-modes` (branched from `feat/wave-2-core-ux-safety` @ `8d4f90d` so `#102` Part B builds cleanly on `#102` Part A), with one verified commit per issue and a single PR at the end:

1. **`#102` (Part B) — Guarded Empty Trash Controls (`POST /api/remotes/{name}/cleanup`)**
   - Validate `{name}` against configured remotes before any RC call; pass `<name>:` with no path component.
   - Enforce per-remote mutex to prevent concurrent cleanup and check active bisync runs targeting that remote.
   - Write audit ledger entries for both successful and failed cleanup attempts (operator, remote name, trash bytes before/after where available, result, error).
   - Invalidate quota cache for the remote on cleanup completion.
   - Add Empty Trash button (disabled while running) and explicit confirmation modal in `RemoteCard.vue` / `ViewRemotes.vue`.

2. **`#142` — Dual-Context Mental Model (Scope Indicators, Profile Switcher & Server-Side Audit Filter)**
   - Add `meta.scope` (`fleet` | `profile` | `remote`) to every route in `dashboard/frontend/src/router/` with a unit test failing if any route omits it.
   - Derive the scope badge in `AppHeader.vue` directly from the active route (accessible name, `aria-hidden` icon, text-not-color-only, truncation tooltip).
   - Ensure profile-scoped routes support `:id` deep links and include an inline searchable profile switcher (`>= 50` profiles, recent-first, unsaved-changes guard).
   - Label sync buttons with their explicit target (`Sync this profile (<name>)`, `Sync all profiles (<N>)`).
   - Add server-side `?profile=<id>` query filter to the Audit Ledger endpoint and UI pill without mutating records or hash-chain integrity fields.

3. **`#145` — Portable Configuration Bundle (`.bhub`) Export, Import & Host Migration**
   - Implement `.bhub` envelope, SHA-256 manifest, Sanitized Blueprint mode (`security.RedactSecrets`), and Encrypted Full Backup mode (`Argon2id` + `AES-256-GCM`) per `docs/design/portable_configuration_bundle_design_specification.md`.
   - Implement 4-stage transactional import (dry-run validation/path remap, pre-import safety snapshot, atomic disk replacement, non-destructive RC remote replay).
   - Expose API endpoints and add `SettingsPortabilityTab.vue` under Settings.

4. **`#135` — One-Way Sync & Cloud-to-Cloud Profile Engine Modes (`bisync | one_way_sync | one_way_copy`)**
   - Add `engine_mode` to profile models with migration defaulting existing profiles and legacy bundles to `bisync`.
   - Enforce `one_way_sync` safety guards: source sanity check, dry-run first-run preview bound to approval, and per-run deletion threshold (`--max-delete`).
   - Record `engine_mode` and deletion count in `audit.db`.
   - Add UI mode selector, data-path indicator (server-side vs host-streamed), and mode-transition confirmation warnings.

### Affected Components & Packages

- `#102` Part B: `internal/core/client/remotes.go`, `internal/services/telemetry_remotes.go`, `internal/server/handlers_remotes_cleanup.go`, `internal/server/routes.go`, `dashboard/frontend/src/components/remotes/`
- `#142`: `dashboard/frontend/src/router/`, `dashboard/frontend/src/components/AppHeader.vue`, `dashboard/frontend/src/views/ViewAudit.vue`, `internal/audit/`, `internal/server/handlers_audit.go`
- `#145`: `internal/portability/`, `internal/server/handlers_portability.go`, `dashboard/frontend/src/components/settings/SettingsPortabilityTab.vue`
- `#135`: `internal/profiles/`, `internal/engine/runner/`, `internal/models/`, `internal/audit/`, `dashboard/frontend/src/components/profiles/`

### Safety & Error Handling

- Cleanup endpoint strictly validates remote names, enforces auth/CSRF, uses per-remote locking, blocks active sync conflicts, and audits every attempt.
- `.bhub` export uses `security.RedactSecrets` in sanitized mode and authenticated `AES-256-GCM` with `Argon2id` (passphrase >= 12 chars) in encrypted mode.
- `one_way_sync` refuses to start on empty/failed source listings and requires preview approval before first-run deletions.

## Verification Plan

- Task 1 (`#102` Part B): `go test -count=1 -race ./internal/services/... ./internal/server/... -run 'Test.*Cleanup' && cd dashboard/frontend && npx vitest run src/components/remotes/`
- Task 2 (`#142`): `go test -count=1 ./internal/audit/... ./internal/server/... -run TestAudit && cd dashboard/frontend && npx vitest run src/router/ src/views/ViewAudit.test.ts`
- Task 3 (`#145`): `go test -count=1 -race ./internal/portability/... ./internal/server/... -run TestPortability && cd dashboard/frontend && npx vitest run src/components/settings/`
- Task 4 (`#135`): `go test -count=1 -race ./internal/profiles/... ./internal/engine/runner/... -run 'Test.*EngineMode|Test.*OneWay'`
- Final Wave 3 verification: `go test -count=1 -race ./internal/... && cd dashboard/frontend && npm test && npm run build && ./scripts/check.sh`
