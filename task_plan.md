# Task Plan: Batch C Hardening (Profiles & Scheduler - Issues #164, #165)

## Goal
Harden `internal/profiles` and `internal/core/compiler` against all 16 verified adversarial audit findings in Issues #164 and #165, with unit tests, race detection, adversarial review passes, and pre-commit check verification.

## Tasks

- [x] Task 1: Batch C Hardening Pass 5 (Issue #164 — Profiles Store, Service, Builder, Validation, Resync Gate & Compiler)
  - **Scope**: `internal/core/compiler/compiler.go`, `internal/profiles/builder.go`, `internal/profiles/validation.go`, `internal/profiles/validator.go`, `internal/profiles/model.go`, `internal/profiles/model_options.go`, `internal/profiles/store.go`, `internal/profiles/store_history.go`, `internal/profiles/service.go`, `internal/profiles/resync_gate.go`, `internal/profiles/engine_signature.go`, plus regression tests.
  - **Verification**: `go test -race -count=1 ./internal/profiles/... ./internal/core/compiler/...`

- [x] Task 2: Batch C Hardening Pass 6 (Issue #165 — Scheduler, Dispatcher, Cohort Option Restoration & Worker Lifecycle)
  - **Scope**: `internal/profiles/scheduler.go`, `internal/profiles/scheduler_admission.go`, `internal/profiles/scheduler_exec.go`, `internal/profiles/scheduler_query.go`, `internal/profiles/dispatcher.go`, `internal/profiles/worker.go`, `internal/profiles/engine_signature.go`, plus regression tests.
  - **Verification**: `go test -race -count=1 ./internal/profiles/... ./internal/app/...` and `./scripts/check.sh all`

## Status Updates
- 2026-12-15: Initialized branch `fix/batch-c-profiles-scheduler` and task plan from implementation_plan.md.
- 2026-12-15: Completed Task 1 (Issue #164) with full regression coverage and adversarial audit.
- 2026-12-15: Completed Task 2 (Issue #165) + AUDIT-1 remediation with full regression coverage, passing all 8 `./scripts/check.sh all` quality gates.
