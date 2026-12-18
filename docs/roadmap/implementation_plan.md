# Implementation Plan: Explorer Subfolder Canary Inheritance & Dual-Pane Jump Scroll

## Proposed Changes

Fix false "No Canary" display when navigating into subfolders in the dual-pane Explorer, and fix the dual-pane jump-to-file scroll desynchronization where only the left pane scrolled to matched files.

### Affected Components & Packages

- `internal/services/explorer_service.go`:
  - Extend `BrowseOptions` with `RemoteRoot string`.
  - In `BrowsePathWithOptions` (remote storage path), when `listing.Error == ""` and `!listing.HasCanary` and `cleanPath != cleanRemoteRoot` and `listing.Path != cleanRemoteRoot`, probe root canary presence via `e.Canary.CanaryExists(ctx, remoteClean, cleanRemoteRoot)` (or `e.Client.ListDirectory` fallback).
  - Ensures remote subfolders inherit sync root canary presence just like local subfolders already do via `root.Stat("RCLONE_TEST")`.
- `internal/server/handlers_explorer.go`:
  - In `handleBrowse`, when resolving a profile (`prof != nil`), compare normalized remote (`strings.TrimSuffix(req.Remote, ":") == strings.TrimSuffix(prof.Remote, ":")`). If matching, set `opts.RemoteRoot = prof.RemotePath`.
- `internal/mcp/tools_read_explorer.go`:
  - In `handleExplorePath`, populate `opts.RemoteRoot = prof.RemotePath` when exploring the profile's configured remote.
- `dashboard/frontend/src/stores/explorer.ts`:
  - Unconditionally update `hasCanary.value = !!data?.has_canary` in `browse()` regardless of subpath depth.
- `dashboard/frontend/src/composables/useExplorerPanes.ts`:
  - In `refreshPane(pane)`, unconditionally update `leftCanary.value` and `rightCanary.value` from `data?.has_canary`.
  - Add request sequence guards (`leftReqSeq`, `rightReqSeq`) in `refreshPane` to prevent out-of-order concurrent responses from clobbering pane state.
  - In `touchCanary(pane)`, pass `activeProfile.value?.remote_path || ''` when provisioning a canary on the profile's remote.
- `dashboard/frontend/src/components/explorer/ExplorerTable.vue`:
  - Attach `ref="listContainerRef"` to the scrollable table items container (`div.overflow-y-auto`).
  - Replace `document.querySelector(...)` with `listContainerRef.value.querySelector(...)` scoped to the component's container.
  - Replace `scrollIntoView` with pane-container-scoped `container.scrollTo({ top, behavior: 'smooth' })` to avoid browser cross-pane smooth scroll interruption.

### Technical Strategy & Data Flow

1. **Remote Canary Root Inheritance**:
   - Rclone bisync places `RCLONE_TEST` exclusively at the sync base path (`localBase` and `remoteBase`).
   - For local filesystem browsing, `BrowsePathWithOptions` already validates `root.Stat("RCLONE_TEST")` on the jailed root, returning `HasCanary: true` across all descendant directories.
   - For remote browsing, `BrowsePathWithOptions` now accepts `opts.RemoteRoot`. If browsing a subdirectory (`cleanPath != cleanRemoteRoot`), it queries the canary service at `cleanRemoteRoot`. If canary exists at root, `listing.HasCanary` is set to `true`.
   - When browsing the root itself (`cleanPath == cleanRemoteRoot`), the single existing `ListDirectory` call checks for `RCLONE_TEST` directly with zero additional RC requests.

2. **Frontend State & DOM Scoping**:
   - `browse()` and `refreshPane()` currently omit canary updates if `path` is truthy. Removing `if (!path)` guarantees that direct links, subfolder jumps, and refreshes always present the true sync root canary status.
   - Scoping DOM queries to `listContainerRef.value` guarantees that both `<ExplorerTable>` instances independently locate their respective target rows and smoothly scroll their inner viewports to center the row.

### Safety & Error Handling

- Canary queries for `RemoteRoot` use read-only operations (`operations/list` via `CanaryService.CanaryExists`). No file mutations occur during browsing.
- If `CanaryService` or `Client` is unavailable or errors out, `HasCanary` safely remains `false` without failing the directory listing.
- Local jail path confinement remains strictly enforced via `*os.Root` capability checks.
- Container scrolling in `ExplorerTable.vue` safely guards against null container elements and uses bounded integer offsets (`Math.max(0, ...)`).

## Verification Plan

- Unit tests in `internal/services/explorer_service_test.go`:
  - Remote browse at root with canary returns `HasCanary: true`.
  - Remote browse at subfolder with root canary returns `HasCanary: true`.
  - Remote browse at subfolder with profile `RemotePath` root canary returns `HasCanary: true`.
  - Remote browse at subfolder with missing root canary returns `HasCanary: false`.
- Server handler tests in `internal/server/handlers_explorer_test.go`:
  - `/api/browse` on remote subfolder inherits profile's root canary status.
- Frontend type check & build:
  - `npm --prefix dashboard/frontend run type-check`
  - `npm --prefix dashboard/frontend run build`
- Full test and script suites:
  - `go test -race -count=1 ./...`
  - `./scripts/check.sh all`
