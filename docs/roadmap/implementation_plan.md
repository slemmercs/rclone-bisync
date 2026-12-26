# Implementation Plan: Filter Presets & `--resync`-Invalidation Warning

**Issue**: #221

## Proposed Changes

Add curated, editable filter preset templates to `FilterSimulatorPanel.vue` and display a pre-save `--resync` invalidation warning banner whenever exclude patterns are modified on a profile with existing bisync history. Link the warning directly to the existing `reviewStore.openModal(profileId, 'resync')` preview flow.

### Affected Components & Packages

- `dashboard/frontend/src/data/filter-presets.ts`: Pure TypeScript preset definitions (**Office / Temp Lockfiles**, **OS Metadata**, **Git / Build Artifacts**) and helper functions (`mergeExcludePatterns`, `removeExcludePatterns`, `hasAllPatterns`, `hasExcludeChanges`, `profileHasSyncBaseline`).
- `dashboard/frontend/src/data/filter-presets.test.ts`: Vitest unit tests covering preset insertion, deduplication, removal, exclude diff detection, and baseline detection.
- `dashboard/frontend/src/components/profiles/FilterSimulatorPanel.vue`: Add one-click preset toggle chips that insert/remove editable rules without duplicates, offer/run simulation, emit `@apply-excludes` back to the form, and show the `--resync` impact warning when `hasSyncBaseline` and rules differ from `baselineExcludes`.
- `dashboard/frontend/src/components/profiles/FilterSimulatorPanel.test.ts`: Component tests for preset insertion, deduplication, toggle off, and warning visibility + `--resync` preview action.
- `dashboard/frontend/src/components/profiles/ProfileFormTab.vue`: Display an amber `--resync` invalidation warning banner (matching `isSwitchingEncryption`) when editing excludes on a profile with sync history, pass baseline props to `FilterSimulatorPanel`, and wire the `--resync` preview link.
- `dashboard/frontend/dist/`: Rebuilt embedded static bundle (committed per Go-dev build-artifact independence invariant).

### Technical Strategy & Data Flow

- **Presets as Transparent Editable Rules**: Clicking a preset merges or removes its exact glob patterns from `excludeInput` using `splitExcludePatterns` + `mergeExcludePatterns` (never hidden server-side rules).
- **Baseline Change Detection**: `profileHasSyncBaseline(profile)` checks `state.last_sync`, `state.last_run_time`, or `state.last_run_id`. `hasExcludeChanges(original, current)` compares trimmed, non-empty, deduplicated sets in a stable order-independent manner so whitespace/reordering alone does not trigger false warnings.
- **Direct Preview Link**: Both banners invoke `reviewStore.openModal(profileId, 'resync')` to reuse the existing safe `--resync` preview modal.

### Safety & Error Handling

- Zero backend API or schema changes; zero changes to sync execution, locks, or `RCLONE_TEST` canary handling.
- Preserve existing `splitExcludePatterns` brace-expansion safety (e.g., `*.{jpg,png}`).
- Preset simulation failures surface cleanly in the existing inline error box without discarding edited rules.

## Verification Plan

- Task 1: `npm run test:run -- src/data/filter-presets.test.ts`
- Task 2: `npm run test:run -- src/components/profiles/FilterSimulatorPanel.test.ts`
- Task 3: `npm run type-check && npm run test:run`
- Task 4: `npm run build` and `./scripts/check.sh`
