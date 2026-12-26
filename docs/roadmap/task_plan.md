# Task Plan: Filter Presets & `--resync`-Invalidation Warning

**Issue**: #221

## Goal
Implement one-click composable filter presets in `FilterSimulatorPanel.vue` and a pre-save `--resync` invalidation warning linking to the existing `--resync` preview flow.

## Tasks

- [x] Task 1: Add filter preset definitions, pure helper utilities, and unit tests
  - **Scope**: `dashboard/frontend/src/data/filter-presets.ts`, `dashboard/frontend/src/data/filter-presets.test.ts`
  - **Verification**: `npm --prefix dashboard/frontend run test:run -- src/data/filter-presets.test.ts`

- [x] Task 2: Add preset toggle chips & `--resync` warning to `FilterSimulatorPanel.vue` with component tests
  - **Scope**: `dashboard/frontend/src/components/profiles/FilterSimulatorPanel.vue`, `dashboard/frontend/src/components/profiles/FilterSimulatorPanel.test.ts`
  - **Verification**: `npm --prefix dashboard/frontend run test:run -- src/components/profiles/FilterSimulatorPanel.test.ts`

- [x] Task 3: Wire `--resync` invalidation banner & baseline props in `ProfileFormTab.vue`
  - **Scope**: `dashboard/frontend/src/components/profiles/ProfileFormTab.vue`
  - **Verification**: `npm --prefix dashboard/frontend run type-check && npm --prefix dashboard/frontend run test:run`

- [x] Task 4: Rebuild `dashboard/frontend/dist/` and run full quality gate
  - **Scope**: `dashboard/frontend/dist/`, full repository check
  - **Verification**: `npm --prefix dashboard/frontend run build && ./scripts/check.sh`

## Status Updates

- 2026-12-26: Created branch `feat/221-filter-presets-resync-warning` and initialized plan for issue #221.
- 2026-12-26: Completed Task 1 (`filter-presets.ts` + `filter-presets.test.ts`); 6/6 tests passed (`3d99095`).
- 2026-12-26: Completed Task 2 (`FilterSimulatorPanel.vue` + `FilterSimulatorPanel.test.ts`); 4/4 tests passed (`d2c6078`).
- 2026-12-26: Completed Task 3 (`ProfileFormTab.vue`); `type-check` passed, 32/32 test files (166/166 tests) passed (`9414cb1`).
- 2026-12-26: Completed Task 4 (rebuilt `dashboard/frontend/dist/`); `./scripts/check.sh` passed 8/8 quality gate checks.
