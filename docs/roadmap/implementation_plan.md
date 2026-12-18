# Implementation Plan: Wave 3 Remediation — Deduplication, Formatting & Architectural Polish

## Proposed Changes

Remediate the findings categorized under Wave 3 in `docs/architecture/frontend-code-review.md`. Following the Test-First Regression Protocol, introduce unit tests in `dashboard/frontend/src/**/*.test.ts` to verify functionality before applying fixes, and ensure all tests pass cleanly.

### Affected Components & Packages

1. **Number, Duration, Latency & Fractional Byte Formatting Robustness (`FINDING-FE-19`, `FINDING-FE-30`, `FINDING-FE-06`)**:
   - `dashboard/frontend/src/composables/useFormatters.ts`
   - `dashboard/frontend/src/composables/useFormatters.test.ts` (new)
   - `dashboard/frontend/src/views/ViewFleet.vue`
   - `dashboard/frontend/src/views/ViewTelemetryLedger.vue`
   - `dashboard/frontend/src/utils/logClustering.ts`
2. **Explorer Module Interface Deduplication (`FINDING-FE-20`)**:
   - `dashboard/frontend/src/types/explorer.ts`
   - `dashboard/frontend/src/composables/useExplorerPanes.ts`
3. **Brace Expansion in Comma-Delimited Excludes Input (`FINDING-FE-25`)**:
   - `dashboard/frontend/src/utils/globUtils.ts` (new)
   - `dashboard/frontend/src/utils/globUtils.test.ts` (new)
   - `dashboard/frontend/src/components/profiles/ProfileFormTab.vue`
4. **FSM State Cleanliness on Review Modal Dismissal (`FINDING-FE-26`)**:
   - `dashboard/frontend/src/components/ConflictReviewModal.vue`
   - `dashboard/frontend/src/components/ConflictReviewModal.test.ts`
   - `dashboard/frontend/src/stores/fsm.ts`

### Technical Strategy & Data Flow

- **Safe Number, Latency & Byte Formatting (`FINDING-FE-19`, `FINDING-FE-30`, `FINDING-FE-06`)**:
   - In `useFormatters.ts`, update `formatBytes`:
     - Guard against non-numeric or `<= 0` values returning `'0 B'`.
     - Bound unit index calculation with `Math.max(0, Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024))))` to eliminate negative index underflow when `0 < bytes < 1`.
   - Add `formatLatencyMs(ms: number | undefined | null): string` in `useFormatters.ts` checking `Number.isFinite(ms)` before `.toFixed(1)`, returning `'--'` for nil/NaN/infinite inputs.
   - Replace raw `.toFixed(1)` calls on uninitialized durations in `ViewFleet.vue`, `ViewTelemetryLedger.vue`, and `logClustering.ts` with `formatLatencyMs`.
- **Interface Single Source of Truth (`FINDING-FE-20`)**:
   - Consolidate `BreadcrumbItem`, `CompareSelectItem`, and related explorer pane interfaces into `types/explorer.ts`.
   - Re-export or import them in `useExplorerPanes.ts` rather than redefining redundant identical interfaces.
- **Brace-Aware Glob Splitter (`FINDING-FE-25`)**:
   - Implement `splitExcludePatterns(input: string): string[]` in `src/utils/globUtils.ts`.
   - Track brace depth (`{` and `}`) so commas enclosed in braces (e.g. `*.{jpg,png}`) are NOT treated as pattern delimiters.
   - Wire `splitExcludePatterns` into `ProfileFormTab.vue`.
- **FSM State Synchronization on Modal Dismissal (`FINDING-FE-26`)**:
   - In `ConflictReviewModal.vue`, when dismissing the modal while in `REVIEW_REQUIRED`, invoke a state sync/refresh action or dispatch an explicit transition so that the UI state does not dangle out of sync with backend review progress.

### Safety & Error Handling

- **Pure Unit Testing**: All utility and formatting logic tested in pure in-memory Vitest suites without side effects.
- **Backwards Compatibility**: All existing formatters preserve signature and expected string outputs for normal inputs.
- **Zero Runtime Dependencies**: All additions use vanilla TypeScript.

## Verification Plan

- Unit Tests: `npm --prefix dashboard/frontend test`
- Build & Type Check: `npm --prefix dashboard/frontend run build && npm --prefix dashboard/frontend run type-check`
- Full Quality Gate: `./scripts/check.sh all`
