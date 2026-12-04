# Implementation Plan: Frontend Utility Deduplication

## Proposed Changes

Consolidate duplicate utility functions identified by static analysis across the Vue dashboard frontend:
1. **Consolidate `formatBytes()`**:
   - Replace redundant, local implementations of `formatBytes` in 5 components (`ModalCompare.vue`, `ModalFilePreview.vue`, `ModalUploadDock.vue`, `RemoteCard.vue`, `RemotesKpiRibbon.vue`) with the centralized, robust implementation exported from `dashboard/frontend/src/composables/useFormatters.ts`.
2. **Consolidate `getActionBadgeClass()`**:
   - Extract the 100% duplicate 16-line action badge CSS mapping block from `ModalAuditDetails.vue` and `ViewAudit.vue` into a shared utility module `dashboard/frontend/src/utils/auditBadge.ts`.

### Affected Components & Packages

- `dashboard/frontend/src/components/ModalCompare.vue`
- `dashboard/frontend/src/components/ModalFilePreview.vue`
- `dashboard/frontend/src/components/ModalUploadDock.vue`
- `dashboard/frontend/src/components/remotes/RemoteCard.vue`
- `dashboard/frontend/src/components/remotes/RemotesKpiRibbon.vue`
- `dashboard/frontend/src/utils/auditBadge.ts` (new shared utility)
- `dashboard/frontend/src/components/ModalAuditDetails.vue`
- `dashboard/frontend/src/views/ViewAudit.vue`

### Technical Strategy & Data Flow

- `useFormatters.ts` already provides a standardized, bounds-checked `formatBytes` function supporting configurable decimal precision. All components will import `formatBytes` from `../composables/useFormatters` or `../../composables/useFormatters`.
- `getActionBadgeClass` will be exported as a pure function from `src/utils/auditBadge.ts` and consumed by both audit views, maintaining exact UI badge styling and class contracts.

### Safety & Error Handling

- Zero backend impact; builds must produce identical bundle semantics.
- Pre-built frontend bundle (`dashboard/frontend/dist/*`) will be regenerated via `npm run build` and tested.

## Verification Plan

- `npm --prefix dashboard/frontend run build`: Verifies TypeScript compilation (`vue-tsc --noEmit`) and Vite bundle build.
- `go test -count=1 ./...`: Verifies Go unit test suites and embedded frontend asset validation.
- `./scripts/check.sh all`: Pre-commit full quality gate check across all stages.
