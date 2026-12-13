# Implementation Plan: Fix Explorer Remote Scoping Default Lock

## Proposed Changes

Ensure Explorer Remote Scoping defaults to locked to the active profile's remote (`LockExplorerRemote: true`) and persists across daemon/server restarts, instead of inadvertently resetting to unlocked (`false`).

### Affected Components & Packages

- `internal/config/config.go`: Populate `LockExplorerRemote: getEnvBool("GLOBAL_LOCK_EXPLORER_REMOTE", true)` in `cfg.GlobalDefaults` during `LoadConfig()`.
- `internal/config/config_test.go`: Add unit tests asserting default `LockExplorerRemote` is `true` and respects explicit `GLOBAL_LOCK_EXPLORER_REMOTE` overrides.
- `bisync.env`: Update `GLOBAL_LOCK_EXPLORER_REMOTE=true`.
- `config/bisync.env.example`: Update `GLOBAL_LOCK_EXPLORER_REMOTE=true`.
- `docs/TECHNICAL_REFERENCE.md`: Reflect `true` as the default for `lock_explorer_remote`.

### Technical Strategy & Data Flow

1. `config.LoadConfig()` reads `bisync.env` and environment variables. Previously, `LockExplorerRemote` was omitted in `GlobalDefaults{...}`, defaulting to Go's zero-value (`false`).
2. Frontend `settingsStore.fetchConfig()` fetches `GET /api/config` which returns `global_defaults.lock_explorer_remote`.
3. `useExplorerPanes.ts` computes `isRemoteLocked = computed(() => !!settingsStore.globalDefaults.lock_explorer_remote)`.
4. When `isRemoteLocked` is `true`, `ExplorerPane.vue` renders the locked pill (`pi-lock` + active profile remote) rather than the multi-remote selection `<select>` dropdown.
5. Operators can still explicitly configure `GLOBAL_LOCK_EXPLORER_REMOTE=false` in `bisync.env` or via Settings UI when multi-remote exploration is desired.

### Safety & Error Handling

- Respects explicit environment override (`GLOBAL_LOCK_EXPLORER_REMOTE=false`) without breaking backward compatibility.
- Zero risk to sync engine operations or file transfers; improves security posture by restricting default dual-pane browsing strictly to the active profile's target remote.

## Verification Plan

- Unit test verification: `go test -v -count=1 ./internal/config/... -run TestLoadConfig`
- Full pre-flight verification: `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`




