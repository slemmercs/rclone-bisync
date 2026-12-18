# Task Plan: Explorer Subfolder Canary Inheritance & Dual-Pane Jump Scroll

## Goal
Restore root canary presence inheritance across remote Explorer subdirectories and ensure dual-pane jump-to-file centers matched rows synchronously in both panes.

## Tasks

- [x] Task 1: Branch Setup & Planning Docs
  - **Scope**: Create branch `fix/explorer-root-canary-and-jump-scroll`, draft `docs/roadmap/implementation_plan.md` and `docs/roadmap/task_plan.md`.
  - **Verification**: `git status -s && git branch --show-current`

- [x] Task 2: Backend Remote Root Canary Inheritance & Unit Tests
  - **Scope**: `internal/services/explorer_service.go`, `internal/server/handlers_explorer.go`, `internal/mcp/tools_read_explorer.go`, and test suites `internal/services/explorer_service_test.go`, `internal/server/handlers_explorer_test.go`.
  - **Verification**: `go test -race -count=1 ./internal/services/... ./internal/server/... ./internal/mcp/...`

- [x] Task 3: Frontend Canary State, Race Guard & Scoped Dual-Pane Auto-Scroll
  - **Scope**: `dashboard/frontend/src/stores/explorer.ts`, `dashboard/frontend/src/composables/useExplorerPanes.ts`, `dashboard/frontend/src/components/explorer/ExplorerTable.vue`, and build bundle.
  - **Verification**: `npm --prefix dashboard/frontend run type-check && npm --prefix dashboard/frontend run build && ./scripts/check.sh all`

## Status Updates

- 2026-12-18: Initialized branch `fix/explorer-root-canary-and-jump-scroll` from `main`. Drafted implementation plan and task execution plan.
- 2026-12-18: Completed Task 2. Extended `BrowseOptions` with `RemoteRoot` and implemented remote root canary inheritance in `ExplorerService.BrowsePathWithOptions`. Configured profile `RemotePath` root propagation in `handlers_explorer.go` and `tools_read_explorer.go`. Added comprehensive unit tests in `explorer_service_test.go` and `handlers_explorer_test.go`. Verified with `-race` across `internal/services`, `internal/server`, and `internal/mcp`.
- 2026-12-18: Completed Task 3. Unconditionally set `hasCanary` in `explorer.ts` and `useExplorerPanes.ts`. Added request sequence generation guards against navigation race conditions. Scoped jump-to-file row search and auto-scroll to `listContainerRef` in `ExplorerTable.vue`. Successfully verified type-check and production build.



