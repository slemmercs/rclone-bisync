# Task Plan: Batch D Hardening (Domain Services — Issues #166, #167)

## Goal
Harden `internal/services` and supporting components against all 17 verified adversarial audit findings in Issues #166 and #167, with unit tests, race detection, adversarial review passes, and pre-commit check verification.

## Tasks

- [x] Task 1: Batch D Hardening Pass 7 (Issue #166 — Explorer, Canary, Path Jail, Binary/UTF-8 Preview & UploadDock)
  - **Scope**: `internal/core/client/fs_ops.go`, `internal/services/canary_service.go`, `internal/services/explorer_jail.go`, `internal/services/explorer_copy.go`, `internal/services/explorer_ops.go`, `internal/services/explorer_purge.go`, `internal/services/explorer_move.go`, `internal/services/explorer_compare.go`, `internal/services/mime_types.go`, `internal/services/explorer_preview.go`, `internal/services/upload_dock.go`, `internal/server/handlers_explorer_test.go`, plus regression tests.
  - **Verification**: `go test -race -count=1 ./internal/services/... ./internal/core/client/... ./internal/server/...` and `./scripts/check.sh all`

- [x] Task 2: Batch D Hardening Pass 8 (Issue #167 — Log Redaction, Integrity Concurrency, Filter Simulator, Review Scoping/Archive Safety, Config Encryption & Telemetry)
  - **Scope**: `internal/services/log_service.go`, `internal/services/filetail.go`, `internal/models/integrity.go`, `internal/services/integrity_service.go`, `internal/services/filter_simulator.go`, `internal/services/filter_glob.go`, `internal/services/review_service.go`, `internal/services/review_execution.go`, `internal/services/review_recommendations.go`, `internal/app/container_profiles.go`, `internal/services/config_encryption_service.go`, `internal/config/secrets.go`, `internal/services/telemetry_service.go`, plus regression tests.
  - **Verification**: `go test -race -count=1 ./internal/services/... ./internal/config/... ./internal/app/...` and `./scripts/check.sh all`

- [x] Task 3: Resolve CodeQL `go/path-injection` on PR #176 via `os.DirFS` & `os.OpenRoot` Capability Confinement
  - **Scope**: `internal/services/canary_service.go`, `internal/services/explorer_copy.go`, `internal/server/handlers_explorer.go`, `internal/server/handlers_operations.go`.
  - **Verification**: `MIN_COVERAGE=85.0 ./scripts/check.sh all`, GitHub Actions CI and CodeQL scanning analysis pass green (0 open alerts).

## Status Updates
- 2026-12-15: Initialized branch `fix/batch-d-domain-services` and task plan from implementation_plan.md.
- 2026-12-15: Completed Task 1 (Issue #166 — Pass 7 Explorer, Canary, Path Jail, UploadDock hardening). Verified 8/8 quality gates. Checkpoint committed in 22db748.
- 2026-12-15: Completed Task 2 (Issue #167 — Pass 8 Log Redaction, Integrity Concurrency, Filter Simulator, Review Scoping, Config Encryption & Telemetry caching). Verified 8/8 quality gates and `-race` test suites.
- 2026-12-15: Completed Task 3 (Resolved all CodeQL `go/path-injection` alerts using Go capability-based directory handles `os.OpenRoot` and `fs.WalkDir(os.DirFS)`). Verified 0 open alerts and all 12 GitHub checks green.
