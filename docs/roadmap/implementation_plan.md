# Implementation Plan: Invert Explorer Log Dock to Newest-First Order

## Proposed Changes

Display log entries in the File Explorer Live Sync Log Dock (`LogDock.vue`) in reverse chronological order (newest to oldest) so operators see the most recent sync operations immediately at the top without needing to scroll or paginate to the end.

### Affected Components & Packages

- `dashboard/frontend/src/stores/logs.ts`:
  - Update `fetchLogs()` to reverse the chronologically ordered entries returned from `/api/logs/bisync` prior to assigning `dockEntries.value` and `logs.value`.
- `dashboard/frontend/src/components/LogDock.vue`:
  - Align auto-scroll behavior to pin the top (`scrollTop = 0`) instead of the bottom (`scrollHeight`) on new entries when `autoScroll` is active.
  - Reset pagination to page 1 and scroll to top when category or level filters change.
  - Automatically fetch logs and scroll to top when the dock transitions to open (`isDockOpen`).
- `dashboard/frontend/dist/*`:
  - Recompile production frontend bundle to maintain Go developer zero-Node build invariant.

### Technical Strategy & Data Flow

- The backend endpoint `GET /api/logs/bisync` provides chronological logs (oldest first).
- Slicing and reversing in `fetchLogs()` (`rawLogs.slice().reverse()`) brings `fetchLogs` into consistency with `fetchBisyncLogs` in the same store.
- `dockEntries[0]` becomes the newest log event, placing the latest sync executions on Page 1 at the top of the dock table.
- Autoscroll pins `scrollTop = 0` so incoming lines or newly refreshed data remain focused on the latest events.

### Safety & Error Handling

- Non-destructive display transformation.
- Defensive handling preserves existing array shapes and fallbacks in `unwrapAndParseLogLines`.
- Adheres to frontend standards: scoped component styles, typed store contracts, zero global state leakage.

## Verification Plan

- Build frontend: `npm --prefix dashboard/frontend run build`
- Unit & Quality Checks: `./scripts/check.sh`
- Component audit & AST checks.




