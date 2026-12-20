# Task Plan: Full-Stack Workflow Parity Remediation (UX-01 to UX-06)

## Goal
Resolve broken confirmation handshakes, missing domain model controls, silent error swallows, and orphaned endpoints across frontend and backend for full UX workflow parity.

## Tasks

- [x] Task 1 (UX-01): Pass `profile_id` in `dedupeStore.runDedupe()` Payload
  - **Scope**: `dashboard/frontend/src/stores/dedupe.ts`, `dashboard/frontend/src/stores/timersAndCache.test.ts`
  - **Verification**: `cd dashboard/frontend && npx vitest run src/stores/timersAndCache.test.ts`

- [x] Task 2 (UX-02): Add Safety & Notification Controls to Profile Form with Backwards-Compatible Hydration
  - **Scope**: `dashboard/frontend/src/components/profiles/ProfileFormTab.vue`, `dashboard/frontend/src/components/ProfileManagerModal.vue`
  - **Verification**: `cd dashboard/frontend && npm run build && npx vitest run`

- [x] Task 3 (UX-03): Add `remove_empty_dirs` and `create_empty_dirs` Controls to `SettingsDefaultsTab.vue`
  - **Scope**: `dashboard/frontend/src/components/settings/SettingsDefaultsTab.vue`
  - **Verification**: Already implemented and wired end-to-end (`SettingsDefaultsTab.vue:104-111`, `settings.ts:35-36`, `ModalGlobalSettings.vue:53-55,196`).

- [x] Task 4 (UX-04): Add Rollback Button with PrimeVue Confirmation Dialog to `ConflictReviewModal.vue`
  - **Scope**: `dashboard/frontend/src/components/ConflictReviewModal.vue`, `dashboard/frontend/src/components/ConflictReviewModal.test.ts`
  - **Verification**: `cd dashboard/frontend && npx vitest run src/components/ConflictReviewModal.test.ts`

- [x] Task 5 (UX-05): Surface `profilesStore.triggerSync` Errors via Toast in `HeaderActionToolbar.vue`
  - **Scope**: `dashboard/frontend/src/components/header/HeaderActionToolbar.vue`
  - **Verification**: `cd dashboard/frontend && npm run build && npx vitest run`

- [x] Task 6 (UX-06): Add Informative Scan Toast with Collision Metrics in `ModalDedupe.vue` & Final Verification
  - **Scope**: `dashboard/frontend/src/components/ModalDedupe.vue`, `dashboard/frontend/dist/*`
  - **Verification**: `cd dashboard/frontend && npm run build && npx vitest run` && `./scripts/check.sh`

## Status Updates

- 2026-12-20: Completed Task 6 (UX-06). Updated `handleRun` in `ModalDedupe.vue` to await `dedupeStore.runDedupe(dryRun)` and emit error/warn/success summary toasts with collision counts.
- 2026-12-20: Completed Task 5 (UX-05). Added `useToastNotification()` and `toast.error(err?.message || 'Failed to start sync', 'Sync Trigger Failed')` in `HeaderActionToolbar.vue:handleRunSync`.
- 2026-12-20: Completed Task 4 (UX-04). Added `canRollback` computed, destructive "Rollback Applied Actions" button, and nested PrimeVue confirmation `Dialog` calling `reviewStore.rollbackSession()` in `ConflictReviewModal.vue`, plus unit test coverage in `ConflictReviewModal.test.ts` (`6 passed`).
- 2026-12-20: Completed Task 3 (UX-03) as already satisfied — verified `remove_empty_dirs` and `create_empty_dirs` checkboxes are already present in `SettingsDefaultsTab.vue:104-111`, seeded in `stores/settings.ts:35-36`, and submitted via `ModalGlobalSettings.vue:196`. No edits required.
- 2026-12-20: Completed Task 2 (UX-02). Added `safety.failure_threshold`, `safety.canary_validation`, and `notification_pref` controls in `ProfileFormTab.vue`; implemented backwards-compatible `canary_validation` hydration/cleanup and defaults in `ProfileManagerModal.vue`. Verified `npm run build && npx vitest run` (21 files / 117 tests passed).
- 2026-12-20: Completed Task 1 (UX-01). Extracted `resolveProfileId()` helper in `dashboard/frontend/src/stores/dedupe.ts`, passed `profile_id` in `runDedupe()` payload, and added two unit tests in `timersAndCache.test.ts` (`10 passed`).
- 2026-12-20: Initialized plan for Full-Stack Workflow Parity Remediation (UX-01 through UX-06).
