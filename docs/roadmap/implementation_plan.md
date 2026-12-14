# Implementation Plan: Decompose Near-Ceiling Core Go Files & Fix Linked Issues (#144, #147–#152)

[Overview]
Decompose the eight near-ceiling production Go files into focused, single-responsibility modules under 350 LOC (Issue #144) and resolve all linked correctness, concurrency, security, and lifecycle bugs across the runner, DI container, remote wizard, filter simulator, RC HTTP client, and configuration API (Issues #147, #148, #149, #150, #151, and #152).

The codebase enforces a strict 400-LOC ceiling via `./scripts/check-loc.sh 400` (`cmd/check`). Eight core files currently sit between 390 and 399 LOC (`scheduler.go`, `runner.go`, `container.go`, `remote_wizard_service.go`, `runner_handlers.go`, `client.go`, `filter_simulator.go`, and `handlers_config.go`). Attempting to apply the bug fixes in Issues #147–#152 directly inside the unsplit files would immediately breach the 400-LOC quality gate. Conversely, mixing structural file moves with semantic bug fixes makes diffs hard to audit.

To solve both problems cleanly and deterministically:
1. **Phase 1 (Characterization & Behavior-Neutral Decomposition — Issue #144)**: Write characterization tests pinning existing behavior, extract pure duplicate-reduction helpers (`recordAbort` / `entry`), and execute the exact behavior-neutral file splits recommended in the Issue #144 architectural review comments so every resulting file lands well under 300–350 LOC with zero API or behavioral drift.
2. **Phase 2 (Targeted Bug & Security Remediation — Issues #147–#152 + Scheduler review items)**: Resolve each linked bug suite in its newly modularized files, accompanied by unit, concurrency (`-race`), and fuzz tests, plus AST TypeScript contract regeneration (`cmd/gendocs`).

[Types]
Type system additions and modifications across packages to enforce explicit retry policies, unified state schemas, partial JSON patch semantics, and structured error/truncation reporting.

### 1. `internal/core/client` (Issue #151 & Comment 7)
- `CallPolicy`:
  ```go
  type CallPolicy struct {
      Idempotent bool
      Timeout    time.Duration
      MaxBody    int64
      UseGrace   bool
  }
  ```
- `RCError`:
  ```go
  type RCError struct {
      Status   int
      Endpoint string
      Message  string
  }
  func (e *RCError) Error() string
  ```
- `RcloneClient` additions:
  - Unexported `mu sync.RWMutex` guarding `ReconnectGracePeriod`.
  - Unexported injectable clock/sleep hooks for deterministic testing:
    `sleepFn func(ctx context.Context, d time.Duration) error`
    `nowFn func() time.Time`
  - Implement `String() string` and `GoString() string` on `*RcloneClient` masking `Password`.

### 2. `internal/core/state` & `internal/engine/runner` (Issue #147 & Comment 3)
- Unified `PendingDeletionsData` schema in `internal/core/state/state.go` (resolving B-8 two-schema collision on `PendingDeletionsFile`):
  ```go
  type PendingDeletionsData struct {
      Condition         string   `json:"condition,omitempty"`          // "TOO_MANY_DELETES" | "CONFLICT" | "RESYNC_BASELINE"
      ErrorType         string   `json:"error_type,omitempty"`
      AbortedAt         float64  `json:"aborted_at,omitempty"`
      Timestamp         float64  `json:"timestamp,omitempty"`
      HasDeletions      bool     `json:"has_deletions"`
      TotalCount        int      `json:"total_count"`
      Source            string   `json:"source,omitempty"`
      TargetAction      string   `json:"target_action,omitempty"`
      Error             string   `json:"error,omitempty"`
      Message           string   `json:"message"`
      Files             []string `json:"files"`
      ProfileID         string   `json:"profile_id,omitempty"`
      ZeroDelta         bool     `json:"zero_delta,omitempty"`
      ConfirmationToken string   `json:"confirmation_token,omitempty"`
      ExpiresAt         string   `json:"expires_at,omitempty"`
  }
  ```

### 3. `internal/services` & `internal/models` — Filter Simulator (Issue #150 & Comment 6)
- `CompiledRule` in `internal/services/filter_rules.go`:
  ```go
  type CompiledRule struct {
      Raw      string
      Operator string
      Pattern  string
      DirOnly  bool
      Regex    *regexp.Regexp
      Line     int
      Valid    bool
      Error    string
  }
  ```
- `FilterSimulationResponse` in `internal/models/integrity.go`:
  ```go
  type FilterSimulationResponse struct {
      Status        string               `json:"status"`
      Valid         bool                 `json:"valid"`
      ParsedRules   []FilterRuleEntry    `json:"parsed_rules"`
      Items         []SimulatedFileEntry `json:"items"`
      IncludedCount int                  `json:"included_count"`
      ExcludedCount int                  `json:"excluded_count"`
      SkippedCount  int                  `json:"skipped_count"`
      Truncated     bool                 `json:"truncated,omitempty"`
      Partial       bool                 `json:"partial,omitempty"`
      ScopeNote     string               `json:"scope_note,omitempty"`
      Warnings      []string             `json:"warnings,omitempty"`
      Error         string               `json:"error,omitempty"`
  }
  ```

### 4. `internal/audit` & `internal/services` — Remote Wizard & Config Auditing (Issues #149, #152)
- Add audit taxonomy constants in `internal/audit/taxonomy.go`:
  ```go
  ActionRemoteCreated Action = "REMOTE_CREATED"
  ActionRemoteDeleted Action = "REMOTE_DELETED"
  ```
- Add optional `Audit *AuditService` field and `SetAuditService(*AuditService)` setter to `RemoteWizardService`, plus per-remote-name serialization mutex map (`opMu sync.Mutex`, `inFlight map[string]*sync.Mutex`).

### 5. `internal/models` & `internal/server` — Config Partial Update Patch Types (Issue #152 & Comment 8)
- Pointer-backed partial update structs in `internal/models/` ensuring omitted fields are not reset to zero-values:
  ```go
  type GlobalDefaultsPatch struct {
      MaxDelete          *int    `json:"max_delete,omitempty"`
      CanaryValidation   *bool   `json:"canary_validation,omitempty"`
      ConflictResolve    *string `json:"conflict_resolve,omitempty"`
      CompareMode        *string `json:"compare_mode,omitempty"`
      RemoveEmptyDirs    *bool   `json:"remove_empty_dirs,omitempty"`
      CreateEmptyDirs    *bool   `json:"create_empty_dirs,omitempty"`
      LockExplorerRemote *bool   `json:"lock_explorer_remote,omitempty"`
      CustomFlags        *string `json:"custom_flags,omitempty"`
      DefaultLocalPath   *string `json:"default_local_path,omitempty"`
      DefaultRemotePath  *string `json:"default_remote_path,omitempty"`
  }
  ```
  (And corresponding pointer-field patch structs for daemon, logging, cleanup, telemetry, notification, and feature settings).
- Generic pointer helpers in `internal/models/`: `Ptr[T any](v T) *T`.
- Add `configMu sync.RWMutex` on `Server` to synchronize reads and atomic copy-on-write swaps of `s.Config`.

[Files]
Detailed breakdown of all new files created by splitting the 8 near-ceiling files and existing files modified:

### 1. `internal/profiles` (`scheduler.go`: 399 LOC -> 4 files, each <160 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/profiles/scheduler.go` (~125 LOC): Retain error vars, `SyncOptions`, `SyncExecutor`, `Scheduler` struct, `NewScheduler`, `Start` (preserving `#nosec G118`, fixing idempotency guard and moving `GetMainOptions` outside `s.mu`), and `Stop`.
- **New** `/home/csaba/repos/rclone-bisync/internal/profiles/scheduler_admission.go` (~115 LOC): `TriggerSync`, `TriggerSyncWithOptions`, `CancelQueued`, `ClearQueue`.
- **New** `/home/csaba/repos/rclone-bisync/internal/profiles/scheduler_query.go` (~95 LOC): `IsProfileRunning`, `IsProfileQueued`, `IsAnyRunning`, `GetActiveSignature`, `GetQueueLength`, `GetQueuedProfileIDs`, `PauseDispatcher`, `ResumeDispatcher`, `IsDispatcherPaused`.
- **New** `/home/csaba/repos/rclone-bisync/internal/profiles/scheduler_exec.go` (~85 LOC): `runJob`, `executeJob`.
- **Modify** `/home/csaba/repos/rclone-bisync/internal/profiles/worker.go`: Respect `StatusPaused` in `enqueueScheduledSync` or document/test behavior.

### 2. `internal/engine/runner` (`runner.go`: 399 LOC & `runner_handlers.go`: 397 LOC -> 9 cohesive files, each <180 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner.go` (~135 LOC): `AuditRecorder`, `IntegrityVerifier`, `SyncRunner` struct (with `mu sync.Mutex`), constructors, `Run`, `RunWithError` top-level orchestrator.
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_run.go` (~160 LOC): Stage methods `prepareRun`, `acquireLockStage`, `preflightStage`, `dispatchStage`, and `monitorStage` (ensuring detached `StopJob` is called before lock release when `MonitorJob` exits on context cancellation).
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_entries.go` (~95 LOC): Shared `profileIdentity()`, `actionLabel(dryRun, resync)`, `profileLabel()`, `formatLogMsg()`, `notificationTitle()`, `recordAbort(...)`, and `entry(...)` builder.
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_success.go` (~110 LOC): `handleSyncSuccess` orchestrator, bounded log reading filtered by job/run, and safe post-sync integrity verification hook.
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_success_log.go` (~75 LOC): `logSuccessEntries` and unified overflow entry logging (`total := max(monitorRes.FilesSynced, len(fileOps))`).
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_failure.go` (~115 LOC): `handleSyncFailure` orchestrator, configurable rate-limit backoff duration (`r.Config.RateLimitBackoffHours`), bounded log tailing (64 KB), and desktop error notifications.
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_review_session.go` (~130 LOC): `buildAndSaveReviewSession`, pure `mergeExistingSession(sess, existing)` (never overwriting an `APPLYING` session), and unified `PendingDeletionsData` atomic write.
- **New** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_resync_preview.go` (~85 LOC): `handleResyncPreviewOutcome` (transitioning FSM to `REVIEW_REQUIRED` before `COMPLETED`, and accurate token logging when `r.Tickets == nil`).
- **Delete** `/home/csaba/repos/rclone-bisync/internal/engine/runner/runner_handlers.go` (replaced by `runner_success.go`, `runner_success_log.go`, `runner_failure.go`, `runner_review_session.go`, `runner_resync_preview.go`).

### 3. `internal/app` (`container.go`: 398 LOC -> 4 files, each <180 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/app/container.go` (~165 LOC): `Container` struct (with `DegradedSubsystems map[string]string`), `Option` functions, `NewContainer` ordered step calls, `Start` (only setting `c.started = true` after scheduler start succeeds), and `Close` (flagging `c.closing = true` and `c.stopped = true` under `c.mu`, unlocking `c.mu` before `ProfileScheduler.Stop()`, using `errors.Join`).
- **New** `/home/csaba/repos/rclone-bisync/internal/app/container_executor.go` (~105 LOC): `DefaultProfileExecutor`, `NewProfileExecutor`, `NewProfileExecutorWithVerifier` (capturing dependencies by value and guarding against typed-nil `IntegrityVerifier`).
- **New** `/home/csaba/repos/rclone-bisync/internal/app/container_profiles.go` (~75 LOC): `initProfilesSubsystem` (logging/recording `NewStore` and `BootstrapDefault` errors, only constructing `UploadDock` when `ProfileService != nil`).
- **New** `/home/csaba/repos/rclone-bisync/internal/app/container_services.go` (~115 LOC): `initCoreServices`, `initAuditAndAuthServices`, `initOverlayAndIntegrityServices`.

### 4. `internal/services` — Remote Wizard (`remote_wizard_service.go`: 397 LOC -> 4 files, each <160 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/services/remote_wizard_service.go` (~150 LOC): `RemoteWizardService` struct, constructor, setters, `GetProvidersCatalog`, `DeleteRemote` (with dependent overlay chain inspection `crypt`/`hasher`/`alias` and audit recording).
- **New** `/home/csaba/repos/rclone-bisync/internal/services/remote_wizard_providers.go` (~75 LOC): `PopularProviders`, `CategorizeProvider`, `isBucketBased`, `isBisyncIncompatible`, `validateProviderType`.
- **New** `/home/csaba/repos/rclone-bisync/internal/services/remote_wizard_create.go` (~145 LOC): `CreateRemote` orchestrator, per-remote lock acquisition, `validateCreateRequest` (fail-closed overlay checks, segment-based `..` validation, absolute local path checks), profile creation with rollback/compensation on failure, and secret-redacted RC error wrapping.
- **New** `/home/csaba/repos/rclone-bisync/internal/services/remote_wizard_overlays.go` (~115 LOC): `applyCryptOverlay`, `applyHasherOverlay`, and `findDependentOverlays`.

### 5. `internal/services` — Filter Simulator (`filter_simulator.go`: 392 LOC -> 3 files, each <180 LOC)
- **New** `/home/csaba/repos/rclone-bisync/internal/services/filter_glob.go` (~120 LOC): `GlobToRegex` (tracking `{...}` brace depth for commas, preserving literal `*`/`?`/`{`/`}` inside `[...]` character classes, translating `[!...]` to `[^...]`, and returning `isDirOnly` metadata).
- **New** `/home/csaba/repos/rclone-bisync/internal/services/filter_rules.go` (~125 LOC): `CompiledRule`, `ParseFilterRules` (strict directive prefix parsing requiring `+ ` / `- ` or Rclone filter syntax), `EvaluateItem` (enforcing `rule.DirOnly` against `isDir`).
- **Modify** `/home/csaba/repos/rclone-bisync/internal/services/filter_simulator.go` (~175 LOC): `FilterSimulatorService`, `NewFilterSimulatorService`, `Simulate` (returning error on unknown `ProfileID`, resolving symlinks via `filepath.EvalSymlinks`, segment-based `..` check, stopping walk with `filepath.SkipAll` at `maxSimulatedItems` and setting `Truncated: true`, recording walk errors into `Warnings` with `Partial: true`, and labeling remote listing scope).

### 6. `internal/core/client` (`client.go`: 394 LOC -> 4 files, each <180 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/core/client/client.go` (~115 LOC): `RcloneClient` struct, `NewRcloneClient` (setting `HTTPClient.Timeout: 0` in favor of mandatory fallback per-call context timeouts, configuring transport timeouts), `SetReconnectGracePeriod` (thread-safe), `String()`, `GoString()`, `ValidateCredentials()`.
- **New** `/home/csaba/repos/rclone-bisync/internal/core/client/client_http.go` (~175 LOC): `CallPolicy`, `RCError`, `post`, `postWithPolicy`, `callJSON`, `buildRequest`, `doOnce`, pure `retryDecision`, `backoffWithJitter` (plain function with overflow guard and floor), `parseRetryAfter` (capped, supporting seconds and HTTP-date), and `io.LimitReader` bounded response reads.
- **New** `/home/csaba/repos/rclone-bisync/internal/core/client/client_health.go` (~95 LOC): `CheckHealth` (single-attempt round-trip measurement without grace-period multiplication, context-aware wait), `WaitForHealthy`, `GetCoreStats`, `Quit` (single-attempt, no grace retry, treating connection drop after send as success and HTTP 4xx/5xx as error).
- **New** `/home/csaba/repos/rclone-bisync/internal/core/client/client_options.go` (~125 LOC): `MainOptions`, pointer helpers, getters, `GetMainOptions`, `SetMainOptions`, `SetOptions` (with allow-listed option sections and redacted error bodies).

### 7. `internal/server` (`handlers_config.go`: 390 LOC -> 4 files, each <170 LOC)
- **Modify** `/home/csaba/repos/rclone-bisync/internal/server/handlers_config.go` (~95 LOC): Type aliases, `handleGetConfig`, and thin `handleUpdateConfig` (acquiring `s.configMu`, persisting `envUpdates` via `config.UpdateEnvKeys` *before* swapping `s.Config` in memory, recording `CONFIG_UPDATED` in `audit.db`).
- **New** `/home/csaba/repos/rclone-bisync/internal/server/config_view.go` (~115 LOC): Pure `buildConfigResponse(cfg *config.Config, globals config.GlobalDefaults) GlobalConfigResponse` (masking `WebhookURL` and `WatchdogPingURL` with `"********"` when non-empty).
- **New** `/home/csaba/repos/rclone-bisync/internal/server/config_update.go` (~150 LOC): `parseConfigUpdate(r *http.Request)` (with `http.MaxBytesReader`, `DisallowUnknownFields()`, trailing token check), `validateConfigUpdate`, `buildConfigPatch` (working on a deep copy of `config.Config`), and `applyGlobalDefaultsPatch` (supporting partial updates, normalized lowercase enum storage, comma-separated `compare_mode` validation, and `profiles.ValidateCustomFlags`).
- **New** `/home/csaba/repos/rclone-bisync/internal/server/config_update_sections.go` (~165 LOC): `applyDaemonPatch`, `applyLoggingPatch`, `applyCleanupPatch`, `applyTelemetryPatch`, `applyNotificationsPatch`, `applyFeaturesPatch` (only mutating non-nil pointer fields, enforcing numeric ranges/relationships, validating URL schemes and file paths, and supporting clearing strings).

[Functions]
Key new, modified, and removed functions across the refactored packages:

- **`internal/profiles`**:
  - Modify `(*Scheduler).Start(ctx context.Context) error` in `internal/profiles/scheduler.go`: Guard against double-start (`if !s.stopped && s.ctx != nil { return nil }`), fetch `GetMainOptions` before acquiring `s.mu` so slow RC calls never block queries/triggers.
- **`internal/engine/runner`**:
  - New `(*SyncRunner).profileIdentity() (id, name string)` in `internal/engine/runner/runner_entries.go`: Single canonical resolver returning `"default"` when `ProfileID` is empty.
  - New `(*SyncRunner).recordAbort(...)` in `internal/engine/runner/runner_entries.go`: Replaces duplicate 18-line abort log blocks in `runner.go`.
  - New `mergeExistingSession(sess, existing *models.ReviewSession)` in `internal/engine/runner/runner_review_session.go`: Pure function that merges prior resolved decisions only when `existing.Status` is `REVIEWING` or `FAILED` (never overwriting `APPLYING`).
  - Modify `(*SyncRunner).handleSyncSuccess` & `(*SyncRunner).handleSyncFailure`: Change return signature to `void` (removing unused `bool` returns) and guard all `r.Config` and `r.Notifier` accesses against `nil`.
- **`internal/app`**:
  - New `(*Container).initProfilesSubsystem()` in `internal/app/container_profiles.go`.
  - New `(*Container).initCoreServices()`, `(*Container).initAuditAndAuthServices()`, `(*Container).initOverlayAndIntegrityServices()` in `internal/app/container_services.go`.
  - Modify `(*Container).Close() error` in `internal/app/container.go`: Flag `c.closing = true` and `c.stopped = true` under `c.mu`, unlock `c.mu` before calling `ProfileScheduler.Stop()`, and aggregate errors via `errors.Join`.
- **`internal/services`**:
  - New `(*RemoteWizardService).validateCreateRequest(ctx context.Context, req models.CreateRemoteBridgeRequest) error` in `internal/services/remote_wizard_create.go`.
  - New `(*RemoteWizardService).applyCryptOverlay(...)` and `(*RemoteWizardService).applyHasherOverlay(...)` in `internal/services/remote_wizard_overlays.go`.
  - Modify `GlobToRegex(pattern string) (*regexp.Regexp, error)` in `internal/services/filter_glob.go`: Fix comma-outside-braces, character-class escaping, and `[!...]` negation.
- **`internal/core/client`**:
  - New `backoffWithJitter(attempt int, baseDelay time.Duration) time.Duration` in `internal/core/client/client_http.go`.
  - New `retryDecision(...)` in `internal/core/client/client_http.go`.
  - New `(*RcloneClient).postWithPolicy(ctx context.Context, endpoint string, payload any, policy CallPolicy) (*http.Response, []byte, error)` in `internal/core/client/client_http.go` (applying fallback timeout when unset).
- **`internal/server`**:
  - New `buildConfigResponse(cfg *config.Config, globals config.GlobalDefaults) GlobalConfigResponse` in `internal/server/config_view.go`.
  - New `parseConfigUpdate(r *http.Request) (UpdateConfigRequest, error)` and `buildConfigPatch(cur *config.Config, req UpdateConfigRequest) (*config.Config, map[string]string, error)` in `internal/server/config_update.go`.

[Classes]
Go struct modifications:
- `Scheduler` (`internal/profiles/scheduler.go`): Methods partitioned across `scheduler.go`, `scheduler_admission.go`, `scheduler_query.go`, and `scheduler_exec.go`.
- `SyncRunner` (`internal/engine/runner/runner.go`): Add `mu sync.Mutex` guarding in-process concurrent `RunWithError` calls; methods partitioned across 8 runner modules.
- `Container` (`internal/app/container.go`): Add `closing bool` and `DegradedSubsystems map[string]string`; partitioned across 4 container modules.
- `RemoteWizardService` (`internal/services/remote_wizard_service.go`): Add `Audit *AuditService` and per-remote-name mutex map.
- `FilterSimulatorService` (`internal/services/filter_simulator.go`): Partitioned into `filter_glob.go`, `filter_rules.go`, and `filter_simulator.go`.
- `RcloneClient` (`internal/core/client/client.go`): Add `mu sync.RWMutex`, injectable `sleepFn` and `nowFn`, `String()`/`GoString()` password redaction, and `CallPolicy`.
- `Server` (`internal/server/server.go`): Add `configMu sync.RWMutex` protecting `s.Config` reads and copy-on-write updates.

[Dependencies]
No new external third-party packages are required. Standard Go libraries (`errors`, `sync`, `math/rand/v2`, `net/http`, `path/filepath`, `regexp`) and existing internal packages are used throughout. TypeScript AST contracts will be regenerated via `go run ./cmd/gendocs --ts-out dashboard/frontend/src/types/models.gen.ts`.

[Testing]
- Characterization, unit, race, and fuzz tests across all 8 modules.
- Fast micro-task tests: `go test -count=1 ./internal/...`
- Quality gate enforcement: `./scripts/check.sh loc 350`, `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`.

[Implementation Order]
1. Task 1: `internal/profiles/scheduler.go` split and characterization tests (#144).
2. Task 2: `internal/engine/runner` split (#144).
3. Task 3: Runner correctness & safety fixes (#147).
4. Task 4: `internal/app/container.go` split (#144).
5. Task 5: App container lifecycle & nil-propagation fixes (#148).
6. Task 6: `internal/services/remote_wizard_service.go` split (#144).
7. Task 7: Remote wizard security & fail-closed fixes (#149).
8. Task 8: `internal/services/filter_simulator.go` split + glob/walk fixes (#144, #150).
9. Task 9: `internal/core/client/client.go` split (#144).
10. Task 10: RC client retry policy, `Quit`, and bounding fixes (#151).
11. Task 11: `internal/server/handlers_config.go` split (#144).
12. Task 12: Config API partial updates, atomic persistence, locking & validation (#152).
13. Task 13: Contract & Frontend Synchronization (`cmd/gendocs`, `npm run build`).
14. Task 14: Final Quality Gate Verification (`check.sh loc 350`, `check.sh all`).
