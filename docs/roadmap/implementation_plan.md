# Implementation Plan: Cockpit UI/UX Polish & Ergonomics (v1.1.0)

## Proposed Changes

Refine the Bisync Hub Vue 3 cockpit and Go profile-hydration layer for `v1.1.0` to decongest the top header into a deliberate two-tier bar, merge the floating status footer into the pinned `LogDock` with auto-collapse on the Telemetry tab, streamline `FleetProfileCard` with direct profile editing and audit-hydrated `Last Run` metrics, group destructive sync operations under a `More Actions ▾` menu, and unify `ConflictReviewModal` and `ModalPendingDeletions` into a single 3-tab **Safety & Conflict Review** modal.

### Affected Components & Packages

- `dashboard/frontend/src/components/AppHeader.vue`: Convert header into an explicit two-tier layout (Row 1: Brand/Daemon/MCP status + Navigation tabs; Row 2: Active Profile badge/selector + Action toolbar).
- `dashboard/frontend/src/components/header/HeaderProfileControl.vue`: Update profile manager trigger icon to `pi-sliders-h` (`title="Open Sync Profiles Manager"`).
- `dashboard/frontend/src/components/header/HeaderActionToolbar.vue`: Remove redundant `Logs` button, consolidate review alerts into a single pulsing `Safety Review` button, and dynamically label primary sync button `Sync: <Profile Name>`.
- `dashboard/frontend/src/App.vue`: Eliminate floating status `<footer>`, clean up bottom clearance padding on `<main>`, and forward direct profile edit events to `ProfileManagerModal`.
- `dashboard/frontend/src/stores/logs.ts`: Add `isAutoCollapsed` state and `autoCollapseForTelemetry(isTelemetryTab: boolean)`.
- `dashboard/frontend/src/components/LogDock.vue`: Merge engine activity, speed, and queue counters into the left side of the bottom bar, and position `Live Sync Log Dock` and window controls on the right.
- `dashboard/frontend/src/components/fleet/FleetKpiRibbon.vue`: Rename `Active Workloads` KPI card to `Enabled Profiles`.
- `dashboard/frontend/src/components/fleet/FleetProfileCard.vue`: Make card body clickable for profile selection, right-align action buttons, add `[✎ Edit]` button opening `ProfileManagerModal` in edit mode, and format `Last Run` as relative time + duration (`3m ago (16.3s)`).
- `internal/server/handlers_profiles.go`: Add `hydrateProfilesFromAudit` to hydrate `LastSync` and `LastDurationSec` from `SYNC_EXECUTED` audit records if nil.
- `dashboard/frontend/src/views/ViewTelemetry.vue`: Group `Resync (Baseline)` and `Force Sync` into a `More Actions ▾` split dropdown with 1-line explanations, and auto-collapse `LogDock` on entry.
- `dashboard/frontend/src/components/ConflictReviewModal.vue`: Consolidate `ConflictReviewModal` and `ModalPendingDeletions` into a unified 3-tab modal (`Conflicts (N)`, `Pending Deletions (N)`, `Resync Diff Preview (N)`) with multi-select checkboxes and action buttons.

## Verification Plan

- Go backend tests: `go test -v -count=1 ./internal/server/... -run TestHandleListProfiles`
- Frontend build & type check: `npm --prefix dashboard/frontend run build`
- Full pre-flight quality check: `./scripts/check.sh all`



