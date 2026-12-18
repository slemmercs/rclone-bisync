# Implementation Plan: Wave 4 Remediation — Reconnect Dismissal, Clipboard Safety, API FormData & Audit Closeout

## Proposed Changes

Remediate the remaining findings from `docs/architecture/frontend-code-review.md` across Wave 4 (Safe OAuth Reconnect Dismissal, Resilient Clipboard Operations, Provider Catalog Contract Alignment, Client FormData Support, Cache Bounds & Timer Cleanup) and close out the frontend code review documentation. Following the Test-First Regression Protocol, ensure automated unit tests verify fixes before committing.

### Affected Components & Packages

1. **OAuth Reconnect Dismissal & Resilient Clipboard Handling (`FINDING-FE-23`, `FINDING-FE-18`, `FINDING-FE-13`)**:
   - `dashboard/frontend/src/components/ModalRemoteReconnect.vue`
   - `dashboard/frontend/src/components/ModalRemoteReconnect.test.ts` (new)
   - `dashboard/frontend/src/composables/useExplorerModals.ts`
   - `dashboard/frontend/src/components/explorer/ExplorerPane.vue`
   - `dashboard/frontend/src/stores/audit.ts`
   - `dashboard/frontend/src/components/ModalAuditDetails.vue`
2. **Provider Catalog Schema Alignment & FormData API Client Support (`FINDING-FE-03`, `FINDING-FE-11`)**:
   - `dashboard/frontend/src/types/remotes.ts`
   - `dashboard/frontend/src/api/client.ts`
   - `dashboard/frontend/src/api/client.test.ts`
   - `dashboard/frontend/src/stores/explorer.ts`
3. **Cache Eviction & Store Feedback Timer Cleanup (`FINDING-FE-12`, `FINDING-FE-14`)**:
   - `dashboard/frontend/src/stores/logs.ts`
   - `dashboard/frontend/src/stores/remotes.ts`
   - `dashboard/frontend/src/stores/explorer.ts`
4. **Documentation Closeout & Master Ledger Verification**:
   - `docs/architecture/frontend-code-review.md`

### Technical Strategy & Data Flow

- **OAuth Reconnect Dismissal (`FINDING-FE-23`)**:
  - In `ModalRemoteReconnect.vue`, ensure `handleCancel` executes `remotesStore.reconnectModal.show = false` inside a `finally` block so cancellation requests never leave the modal stuck in a hanging authorization state.
- **Resilient Clipboard Operations (`FINDING-FE-18`, `FINDING-FE-13`)**:
  - In `useExplorerModals.ts`, route `case 'copy_path'` through `useClipboard()` rather than calling raw unhandled `navigator.clipboard.writeText`.
  - In `ExplorerPane.vue`, route `handleCopyPath` through `useClipboard()`.
  - In `stores/audit.ts` and `ModalAuditDetails.vue`, wrap clipboard writes in try/catch or `.catch(...)` with graceful degradation.
- **Provider Catalog Contract Alignment (`FINDING-FE-03`)**:
  - In `types/remotes.ts`, align `ProviderCatalogResponse` with Go `internal/models/provider.go:ProviderCatalogResponse`: `categories: string[]` and remove `popular: string[]`.
- **API Client FormData Compatibility (`FINDING-FE-11`)**:
  - In `api/client.ts`, detect `body instanceof FormData`. When `body instanceof FormData`, omit `Content-Type: application/json` so the browser generates the multipart boundary header automatically, and pass the `FormData` directly to `fetch()` without `JSON.stringify()`.
  - Refactor `uploadFile` in `stores/explorer.ts` to use `api.post()` instead of a raw native `fetch()` bypass.
- **Cache Eviction & Feedback Timer Cleanup (`FINDING-FE-12`, `FINDING-FE-14`)**:
  - In `stores/logs.ts`, bound `expandedClusters` size with LRU/max-count eviction.
  - In `stores/remotes.ts` and `stores/explorer.ts`, store timeout handles and clear any pending timers on subsequent operations or reset.

### Safety & Error Handling

- **Test-First Regression Protocol**: Ensure unit tests cover cancellation dismissals, clipboard fallbacks, and FormData upload serialization.
- **Zero-Node Go Invariant**: Rebuild `dist/` bundle so pre-commit checks pass cleanly with or without Node.

## Verification Plan

- Unit Tests: `npm --prefix dashboard/frontend test`
- Build & Type Check: `npm --prefix dashboard/frontend run build && npm --prefix dashboard/frontend run type-check`
- Full Quality Gate: `./scripts/check.sh all`

