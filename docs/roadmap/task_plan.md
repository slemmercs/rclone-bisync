# Task Plan: Frontend Utility Deduplication

## Goal
Consolidate redundant frontend helper implementations (`formatBytes` and `getActionBadgeClass`) into centralized, reusable modules.

## Tasks

- [x] Task 1: Deduplicate `formatBytes` across Vue components using `useFormatters.ts`
  - **Scope**: `ModalCompare.vue`, `ModalFilePreview.vue`, `ModalUploadDock.vue`, `RemoteCard.vue`, `RemotesKpiRibbon.vue`
  - **Verification**: `npm --prefix dashboard/frontend run build`

- [x] Task 2: Consolidate `getActionBadgeClass` into `dashboard/frontend/src/utils/auditBadge.ts`
  - **Scope**: `auditBadge.ts`, `ModalAuditDetails.vue`, `ViewAudit.vue`
  - **Verification**: `npm --prefix dashboard/frontend run build`

- [x] Task 3: Full quality gate verification and pre-built frontend distribution update
  - **Scope**: Entire repository (`dashboard/frontend/dist/`, `./scripts/check.sh all`)
  - **Verification**: `./scripts/check.sh all`

## Status Updates

- 2026-12-04: Completed Task 3. Re-built frontend bundle and committed updated assets in `dashboard/frontend/dist/`. Ran `./scripts/check.sh all` with 7/7 checks passing.
- 2026-12-04: Completed Task 2. Extracted identical 16-line `getActionBadgeClass` mapping to `dashboard/frontend/src/utils/auditBadge.ts` and updated `ModalAuditDetails.vue` and `ViewAudit.vue`. Verified with `npm --prefix dashboard/frontend run build`.
- 2026-12-04: Completed Task 1. Consolidated duplicate `formatBytes` implementations in `ModalCompare.vue`, `ModalFilePreview.vue`, `ModalUploadDock.vue`, `RemoteCard.vue`, and `RemotesKpiRibbon.vue` by importing the shared implementation from `useFormatters.ts`. Verified with `npm --prefix dashboard/frontend run build`.
- 2026-12-04: Initialized plan from implementation_plan.md.

