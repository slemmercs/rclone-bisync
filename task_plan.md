# Task Plan: Decompose Near-Ceiling Core Go Files & Fix Linked Issues (#144, #147–#152)

## Goal
Decompose the 8 near-ceiling production Go backend files below 350 LOC (Issue #144) and resolve all correctness, concurrency, security, and lifecycle bugs in Issues #147 through #152.

## Tasks

- [x] Task 1: Decompose `internal/profiles/scheduler.go` & Characterization Tests (#144)
  - **Scope**: `internal/profiles/scheduler.go`, `scheduler_admission.go`, `scheduler_query.go`, `scheduler_exec.go`, `scheduler_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/profiles/...` and `wc -l internal/profiles/scheduler*.go`

- [x] Task 2: Decompose `internal/engine/runner` Core & Handlers (#144)
  - **Scope**: `internal/engine/runner/runner.go`, `runner_run.go`, `runner_entries.go`, `runner_success.go`, `runner_success_log.go`, `runner_failure.go`, `runner_review_session.go`, `runner_resync_preview.go`
  - **Verification**: `go test -v -count=1 -race ./internal/engine/runner/...` and `wc -l internal/engine/runner/runner*.go`

- [x] Task 3: Fix Runner Correctness, Safety & Schema Collision Bugs (#147)
  - **Scope**: `internal/engine/runner/*`, `internal/core/state/state.go`
  - **Verification**: `go test -v -count=1 -race ./internal/engine/...`

- [x] Task 4: Decompose `internal/app/container.go` (#144)
  - **Scope**: `internal/app/container.go`, `container_executor.go`, `container_profiles.go`, `container_services.go`
  - **Verification**: `go test -v -count=1 -race ./internal/app/...` and `wc -l internal/app/container*.go`

- [x] Task 5: Fix App Container Lifecycle, Shutdown & Nil Propagation (#148)
  - **Scope**: `internal/app/*`
  - **Verification**: `go test -v -count=1 -race ./internal/app/...`

- [x] Task 6: Decompose `internal/services/remote_wizard_service.go` (#144)
  - **Scope**: `internal/services/remote_wizard_service.go`, `remote_wizard_providers.go`, `remote_wizard_create.go`, `remote_wizard_overlays.go`
  - **Verification**: `go test -v -count=1 -race ./internal/services/... -run TestRemoteWizard` and `wc -l internal/services/remote_wizard*.go`

- [x] Task 7: Fix Remote Wizard Security, Fail-Closed Overlays & Collision Checks (#149)
  - **Scope**: `internal/services/remote_wizard_*.go`, `internal/audit/taxonomy.go`
  - **Verification**: `go test -v -count=1 -race ./internal/services/... -run TestRemoteWizard`

- [x] Task 8: Decompose `internal/services/filter_simulator.go` & Fix Glob/Walk Bugs (#144, #150)
  - **Scope**: `internal/services/filter_glob.go`, `filter_rules.go`, `filter_simulator.go`, `filter_simulator_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/services/... -run "TestFilter|Fuzz"` and `wc -l internal/services/filter_*.go`

- [x] Task 9: Decompose `internal/core/client/client.go` (#144)
  - **Scope**: `internal/core/client/client.go`, `client_http.go`, `client_health.go`, `client_options.go`
  - **Verification**: `go test -v -count=1 -race ./internal/core/client/...` and `wc -l internal/core/client/client*.go`

- [x] Task 10: Fix RC Client Retry Policies, Mutating Retries & Unbounded Calls (#151)
  - **Scope**: `internal/core/client/*`
  - **Verification**: `go test -v -count=1 -race ./internal/core/client/...`

- [x] Task 11: Decompose `internal/server/handlers_config.go` (#144)
  - **Scope**: `internal/server/handlers_config.go`, `config_view.go`, `config_update.go`, `config_update_sections.go`
  - **Verification**: `go test -v -count=1 -race ./internal/server/... -run TestConfig` and `wc -l internal/server/*config*.go`

- [x] Task 12: Fix Config API Partial Updates, Locking, Persistence & Validation (#152)
  - **Scope**: `internal/models/api.go`, `internal/server/config_*.go`, `internal/server/handlers_config_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/server/... -run TestConfig`

- [x] Task 13: Synchronize TypeScript Contracts & Frontend Build
  - **Scope**: `dashboard/frontend/src/types/models.gen.ts`, `cmd/gendocs/`
  - **Verification**: `go run ./cmd/gendocs --ts-out dashboard/frontend/src/types/models.gen.ts` and `npm run build`

- [x] Task 14: Final Quality Gate Verification Across Repository
  - **Scope**: Full repository
  - **Verification**: `./scripts/check.sh loc` and `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`

## Status Updates
- 2026-12-14: Initialized plan from approved implementation_plan.md.
- 2026-12-14: Completed all 14 tasks in the refactoring and decomposition plan (#144, #152). All quality gates, race detection, coverage (>85%), LOC limits, and contract validations pass.
