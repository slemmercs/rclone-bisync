# Task Plan: Core Security, Concurrency & Audit Hardening (#153-#158)

## Goal
Implement verified fixes for issues #158, #155, #157, #154, #156, and #153, adhering to strict one-task-per-turn execution rules.

## Tasks

- [x] Task 1: Harden `internal/core/lock` (#158)
  - **Scope**: `internal/core/lock/lock.go`, `lock_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/core/lock/...`

- [x] Task 2: Harden `internal/core/classifier` & `BackendCommand` (#155)
  - **Scope**: `internal/core/classifier/classifier.go`, `internal/core/client/backend.go`, `classifier_test.go`, `backend_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/core/classifier/... ./internal/core/client/... -run "TestClassify|TestBackendCommand"`

- [x] Task 3: Fail-Closed CLI Flag Compiler (#157)
  - **Scope**: `internal/core/compiler/compiler.go`, `compiler_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/core/compiler/...`

- [x] Task 4: Harden `.env` Parsing, Escaping & Permissions (#154)
  - **Scope**: `internal/config/env.go`, `env_writer.go`, `env_migrator.go`, `secrets.go`, `config.go`, `dto.go`, `config_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/config/...`

- [x] Task 5: Make Rclone RC Client Safe (#156)
  - **Scope**: `internal/core/client/*.go`, `internal/core/client/*_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/core/client/...`

- [x] Task 6: Harden Hash-Chained Audit Ledger, SQLite Setup & CLI (#153)
  - **Scope**: `internal/audit/db.go`, `ledger.go`, `cli.go`, `migrations.go`, `migrations/00002_audit_hardening.sql`, `*_test.go`
  - **Verification**: `go test -v -count=1 -race ./internal/audit/... ./internal/services/... ./internal/server/...`

- [x] Task 7: Full Quality Gate Verification & Contract Sync
  - **Scope**: Full repository
  - **Verification**: `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`

## Status Updates
- 2026-12-14: Initialized plan from implementation_plan.md for #153-#158.
