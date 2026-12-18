# Implementation Plan: Wave 2 Remediation — Polling Storms, Connection Resilience & Event Safety

## Proposed Changes

Remediate the 7 medium-priority findings categorized under Wave 2 in `docs/architecture/frontend-code-review.md`. Following the Test-First Regression Protocol, introduce unit tests in `dashboard/frontend/src/**/*.test.ts` to reproduce flaws before applying fixes, and ensure all tests pass cleanly.

### Affected Components & Packages

1. **In-Flight Overlap Guards on Polling Loops (`FINDING-FE-09`)**:
   - `dashboard/frontend/src/stores/telemetry.ts`
   - `dashboard/frontend/src/stores/queue.ts`
   - `dashboard/frontend/src/stores/bandwidth.ts`
   - `dashboard/frontend/src/stores/telemetry.test.ts` (new)
2. **Duplicate Visibility Listeners (`FINDING-FE-10`)**:
   - `dashboard/frontend/src/stores/app.ts`
   - `dashboard/frontend/src/stores/app.test.ts` (new)
3. **API Client Request Timeout & AbortSignal Support (`FINDING-FE-04`)**:
   - `dashboard/frontend/src/api/client.ts`
   - `dashboard/frontend/src/api/client.test.ts`
4. **Drag-and-Drop Safety & Origin Validation (`FINDING-FE-17`)**:
   - `dashboard/frontend/src/components/explorer/ExplorerPane.vue`
   - `dashboard/frontend/src/components/explorer/ExplorerTable.vue`
   - `dashboard/frontend/src/components/explorer/ExplorerPane.test.ts` (new)
5. **Single Source of Truth for Modal Visibility (`FINDING-FE-28`)**:
   - `dashboard/frontend/src/App.vue`
   - `dashboard/frontend/src/stores/review.ts`
   - `dashboard/frontend/src/stores/profiles.ts`
6. **Remote Deletion Active Profile Safeguards (`FINDING-FE-24`)**:
   - `dashboard/frontend/src/components/ModalRemoteDelete.vue`
   - `dashboard/frontend/src/components/ModalRemoteDelete.test.ts` (new)
7. **Safe & Authenticated Audit Export Downloads (`FINDING-FE-29`)**:
   - `dashboard/frontend/src/views/ViewAudit.vue`
   - `dashboard/frontend/src/api/client.ts`
   - `dashboard/frontend/src/views/ViewAudit.test.ts` (new)

### Technical Strategy & Data Flow

- **Sequential & Guarded Polling (`FINDING-FE-09`)**:
  - Introduce an `inFlight` boolean ref in `telemetry.ts`, `queue.ts`, and `bandwidth.ts`.
  - In each polling cycle, check `if (inFlight.value) return;`.
  - Wrap fetch invocations in `try ... finally { inFlight.value = false }`.
- **Visibility Listener Lifecycle (`FINDING-FE-10`)**:
  - In `app.ts`, maintain an internal flag or remove existing listeners prior to attaching on `document.addEventListener('visibilitychange')`.
- **API Request Timeouts (`FINDING-FE-04`)**:
  - In `api/client.ts`, accept an optional `signal?: AbortSignal` or timeout duration. Default to 15s timeout with `AbortSignal.timeout(15000)` or fallback `AbortController` timeout if combined with user-provided signals.
- **Drag-and-Drop Origin Check (`FINDING-FE-17`)**:
  - Explorer operations must rely strictly on `explorerStore.draggedPayload` or require an explicit internal session secret / origin signature when reading `e.dataTransfer.getData('application/json')`, dropping untrusted external drag events.
- **Root Modal Visibility State (`FINDING-FE-28`)**:
  - Bind modal components in `App.vue` directly to the corresponding Pinia store property (e.g. `reviewStore.modalOpen`, `profilesStore.modalOpen`) instead of maintaining split dual refs.
- **Cascade Remote Reference Verification (`FINDING-FE-24`)**:
  - Query `profilesStore.profiles` for profiles referencing the target remote. Display a blocking warning listing the bound profiles, disabling deletion until detached.
- **Authenticated Blob Download Stream (`FINDING-FE-29`)**:
  - Expose `downloadBlob(url: string, filename: string)` in `api/client.ts` fetching through the standard wrapper, creating an ephemeral object URL and revoking it immediately after triggering anchor download.

### Safety & Error Handling

- **Circuit Breakers**: Prevent unbounded network request floods when the daemon is slow or offline.
- **Path Confinement & Data Validation**: Reject unvetted external drag-and-drop payloads.
- **Cascade Deletion Protection**: Prevent deletion of active sync backends.
- **Test-First Regression Protocol**: Every micro-task includes automated unit tests verifying the fix.

## Verification Plan

- Unit Tests: `npm --prefix dashboard/frontend test`
- Build & Type Check: `npm --prefix dashboard/frontend run build && npm --prefix dashboard/frontend run type-check`
- Full Quality Gate: `./scripts/check.sh all`


