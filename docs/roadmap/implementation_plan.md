# Implementation Plan: Wave 1 Remediation — Critical Safety, State Loss & Security

## Proposed Changes

Remediate the 8 critical findings categorized under Wave 1 in `docs/architecture/frontend-code-review.md`. Every remediation adheres to the Test-First Regression Protocol, introducing automated unit tests in `dashboard/frontend/src/**/*.test.ts` to reproduce the flaw prior to remediation.

### Affected Components & Packages

- `dashboard/frontend/src/stores/review.ts` & `src/stores/review.test.ts`: Prevent review session destruction on transient network errors (`FINDING-FE-08`).
- `dashboard/frontend/src/components/ConflictReviewModal.vue`: Guard against synthesized candidate IDs (`resync-file-X`) triggering broken backend action calls (`FINDING-FE-21`).
- `dashboard/frontend/src/composables/useKeyboardShortcuts.ts` & test: Prevent global hotkeys from intercepting inputs inside custom dropdowns/contenteditable elements (`FINDING-FE-15`).
- `dashboard/frontend/src/composables/useExplorerModals.ts` & test: Enforce client-side path confinement forbidding traversal sequences (`FINDING-FE-16`).
- `dashboard/frontend/src/components/LogDock.vue`: Decouple log row click/step from involuntary explorer tab navigation (`FINDING-FE-27`).
- `dashboard/frontend/src/components/remotes/ModalRemoteWizard.vue` & `ModalCryptWrap.vue`: Clear plaintext passwords/tokens from state upon component dismount (`FINDING-FE-22`).
- `internal/models/review.go` & `dashboard/frontend/src/types/models.ts`: Realign contract drift on candidate review models (`FINDING-FE-01`, `FINDING-FE-07`).
- `dashboard/frontend/src/utils/logClustering.ts` & test: Fix whitespace truncation in log path extraction regex (`FINDING-FE-02`).

### Technical Strategy & Data Flow

1. **Non-Destructive Polling & Review State**:
   - In `stores/review.ts`, retain existing in-memory `session` when `fetchActiveReview()` catches a network failure or 504 gateway timeout. Only nullify `session` when the server explicitly returns `{ active: false }` or after `applyDecisions()` resolves.
2. **Resync Candidates Guard**:
   - In `ConflictReviewModal.vue`, disable individual triage actions or validate candidate IDs against server session before dispatching `stageDecision()`.
3. **Form Control Guard for Hotkeys**:
   - In `useKeyboardShortcuts.ts`, check `isContentEditable` and form control roles (`role="combobox"`, `role="searchbox"`, `role="textbox"`) to prevent hotkeys from overriding user typing.
4. **Traversal Sanitization**:
   - In `useExplorerModals.ts`, validate folder paths against `..`, leading `/`, and invalid characters before dispatching remote mkdir requests.

### Safety & Error Handling

- **Test-First Protocol**: Every fix is preceded by a failing unit test in `src/**/*.test.ts`.
- **Zero Regression**: Complete verification with `./scripts/check.sh frontend -v` and `./scripts/check.sh all`.

## Verification Plan

- Targeted Vitest suite per micro-task: `npm --prefix dashboard/frontend run test:run`
- Quality gate validation: `./scripts/check.sh all`

