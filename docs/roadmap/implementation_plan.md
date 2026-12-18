# Implementation Plan: Frontend (Vue 3 / TypeScript) Adversarial Review & Vitest Architecture

## Proposed Changes

Execute an adversarial line-by-line code review across the entire Vue 3 + TypeScript frontend application (`dashboard/frontend/src/`, ~24.6k LOC across 119 files). Establish a lightweight Vitest frontend unit testing harness for pure TypeScript modules (API client, Pinia stores, utilities/parsers, composables) while preserving 100% build-artifact independence for Go backend developers. Consolidate all findings, severity classifications, and reproduction scenarios into a master architectural report (`docs/architecture/frontend-code-review.md`).

### Affected Components & Packages

- `dashboard/frontend/package.json`: Add Vitest test scripts and devDependencies (`vitest`, `@vue/test-utils`, `happy-dom`).
- `dashboard/frontend/vite.config.ts`: Configure Vitest runner with test environment and path aliases.
- `dashboard/frontend/src/**/*.test.ts`: Initial unit tests covering `api/client.ts`, pure parsers, and critical stores.
- `cmd/check/checks.go`: Implement `checkFrontendTests` with opportunistic skip logic to preserve zero-node invariant.
- `cmd/check/main.go`: Register `frontend` / `vitest` stage and add Vitest to parallel stages in `runAllStages`.
- `cmd/check/main_test.go`: Add CLI parsing and invocation tests.
- `docs/architecture/frontend-code-review.md`: Complete master audit findings report across all 5 review passes.
- `docs/roadmap/implementation_plan.md`: Technical strategy and scope.
- `docs/roadmap/task_plan.md`: Atomic sequential execution roadmap.

### Technical Strategy & Data Flow

1. **Option 1 Master Report Protocol**:
   - Audit the frontend without premature ad-hoc code mutations across 5 structured passes:
     - **Pass 1 (Batch A)**: Network Boundary, Pure Parsers & Type Contracts (`api/client.ts`, `types/`, `utils/`).
     - **Pass 2 (Batch B)**: Pinia State Stores, Polling Loops & Tab Visibility (`stores/*`).
     - **Pass 3 (Batch C)**: Dual-Pane Explorer, Dedupe & Core Composables (`views/ViewExplorer.vue`, `components/explorer/*`, `components/dedupe/*`, `composables/*`).
     - **Pass 4 (Batch D)**: High-Blast-Radius Workflows (`ConflictReviewModal.vue`, `components/profiles/*`, `components/remotes/*`, crypto/hasher modals).
     - **Pass 5 (Batch E)**: App Shell, Fleet, Telemetry, Audit & Quality Pipeline (`App.vue`, `views/*`, `components/fleet/*`, `TelemetryChart.vue`, `LogDock.vue`, `cmd/check`).
   - Every confirmed finding is graded `🔴 High`, `🟡 Medium`, or `🟢 Low` with exact line citations, blast radius, failure scenario, and remediation blueprint.

2. **Vitest Unit Test Foundation**:
   - Pure TypeScript stores, API client, and parsers tested with AAA pattern in Node/happy-dom.
   - Zero runtime dependency overhead; zero Node requirement for Go-only developers (`dashboard/frontend/dist/` remains committed).

### Safety & Error Handling

- **Read-Only Audit Phase**: Eliminates regressions during review; produces a clean ledger before executing targeted fix PRs.
- **Go Developer Independence**: Vitest runs exclusively in npm scripts; `./scripts/check.sh` remains functional in Go-only environments without npm installed.
- **XSS & Secret Sanitization**: High-severity focus on URL scheme validation, HTML escaping, and eliminating token leaks to logs or clipboard exports.

## Verification Plan

- Frontend type check: `npm --prefix dashboard/frontend run type-check`
- Frontend build: `npm --prefix dashboard/frontend run build`
- Frontend unit tests: `npm --prefix dashboard/frontend run test:run`
- Quality gate validation: `./scripts/check.sh all`

