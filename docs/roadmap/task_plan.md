# Task Plan: Cockpit UI/UX Polish & Ergonomics (v1.1.0)

## Goal
Implement the v1.1.0 Cockpit UI/UX Polish across the Vue 3 frontend and Go profile state hydration layer per the approved 4-task roadmap.

## Tasks

- [x] Task 1: Two-Tier Header & Unified Bottom Status/Log Bar
  - **Scope**:
    - `dashboard/frontend/src/components/AppHeader.vue`
    - `dashboard/frontend/src/components/header/HeaderProfileControl.vue`
    - `dashboard/frontend/src/components/header/HeaderActionToolbar.vue`
    - `dashboard/frontend/src/App.vue`
    - `dashboard/frontend/src/stores/logs.ts`
    - `dashboard/frontend/src/components/LogDock.vue`
  - **Verification**: `npm --prefix dashboard/frontend run build && go test -count=1 ./internal/server/...`

- [x] Task 2: Fleet KPI Label, Audit-Hydrated Last Run, & Direct Card Edit
  - **Scope**:
    - `internal/server/handlers_profiles.go`
    - `internal/server/handlers_profiles_test.go`
    - `dashboard/frontend/src/types/models.ts`
    - `dashboard/frontend/src/components/fleet/FleetKpiRibbon.vue`
    - `dashboard/frontend/src/components/fleet/FleetProfileCard.vue`
    - `dashboard/frontend/src/views/ViewFleet.vue`
    - `dashboard/frontend/src/components/ProfileManagerModal.vue`
  - **Verification**: `go test -v -count=1 ./internal/server/... -run TestHandleListProfiles && npm --prefix dashboard/frontend run build`

- [x] Task 3: More Actions Split Menu in Engine & Telemetry
  - **Scope**:
    - `dashboard/frontend/src/views/ViewTelemetry.vue`
  - **Verification**: `npm --prefix dashboard/frontend run build`

- [x] Task 4: Unified 3-Tab Safety & Conflict Review Modal & Pre-Flight Quality Gate
  - **Scope**:
    - `dashboard/frontend/src/components/ConflictReviewModal.vue`
    - `dashboard/frontend/src/components/header/HeaderActionToolbar.vue`
    - `dashboard/frontend/dist/*`
  - **Verification**: `npm --prefix dashboard/frontend run build && ./scripts/check.sh all`

## Status Updates

- 2026-12-13: Completed v1.1.0 release preparation. Merged PR #133 into main, updated roadmap documentation, elevated test coverage to 85.3% to satisfy the nightly CI threshold, and prepared v1.1.0 release tag.
- 2026-12-13: Completed Task 4. Consolidated `ConflictReviewModal.vue` into a unified 3-tab Safety & Sync Conflict Review cockpit (`Conflicts (N)`, `Pending Deletions (N)`, `Resync Diff Preview (N)`) with multi-select checkboxes, per-tab batch actions, and search filtering. Unified the review alert badge in `HeaderActionToolbar.vue` into a single prioritized safety review trigger that routes directly into the relevant tab. Rebuilt the frontend distribution and verified via `npm run build`, `go test -v -count=1 ./tests/e2e/...`, and the complete pre-flight suite `./scripts/check.sh all` (all 8 quality stages passing).
- 2026-12-13: Completed Task 3. Grouped `Resync (Baseline)` and `Force Sync` actions in `ViewTelemetry.vue` into a `More Actions ▾` split dropdown with 1-line guidance explanations and distinct color treatments. Added click-outside dismissal and mounted auto-collapse for the LogDock stream on entry. Verified via `npm run build`.
- 2026-12-13: Completed Task 2. Implemented `hydrateProfilesFromAudit` in `internal/server/handlers_profiles.go` (verified by unit test `TestHandleListProfiles_HydrationFromAudit`), updated `FleetKpiRibbon.vue` to label "Enabled Profiles", enhanced `FleetProfileCard.vue` with relative time + duration formatting for Last Run, whole-card selection, right-aligned action buttons, and direct `[✎ Edit]` integration routed via `profilesStore` to `ProfileManagerModal.vue`. Verified via frontend build and Go test suite.
- 2026-12-13: Completed Task 1. Converted `AppHeader.vue` to two-tier layout, replaced duplicate profile cog with `pi-sliders-h`, removed redundant `Logs` toggle button, added dynamic `Sync: <Profile Name>` label, integrated engine status telemetry into `LogDock.vue` header, eliminated duplicate `<footer>` from `App.vue`, and added auto-collapse on the telemetry tab. Verified via frontend build and backend tests.
- 2026-12-13: Initialized task plan from implementation_plan.md for Cockpit UI/UX Polish (v1.1.0).












