# Task Plan: Batch A — Core, Config & CLI Hardening (#160, #171)

## Goal
Resolve all 20 verified bugs across `internal/core/state`, `internal/core/security`, `internal/core/logger`, `internal/core/notifier`, `internal/config`, `internal/core/compiler`, `main.go`, and `internal/core/client`.

## Tasks

- [x] Task 1: Harden `internal/core/state` & `internal/core/security` (Issue #160 BUG-1, BUG-2, BUG-3, BUG-4, BUG-6, BUG-7)
  - **Scope**: `internal/core/state/state.go`, `internal/core/state/state_test.go`, `internal/core/security/security.go`, `internal/core/security/security_test.go`, `internal/core/security/ticket.go`, `internal/core/security/ticket_test.go`
  - **Verification**: `go test -race -count=1 ./internal/core/state/... ./internal/core/security/...`

- [x] Task 2: Harden `internal/core/logger` & `internal/core/notifier` (Issue #160 BUG-5, BUG-8, BUG-9, BUG-10)
  - **Scope**: `internal/core/logger/rotator.go`, `internal/core/logger/rotator_test.go`, `internal/core/logger/logger.go`, `internal/core/logger/logger_test.go`, `internal/core/logger/redact.go`, `internal/core/logger/redact_test.go`, `internal/core/notifier/notifier.go`, `internal/core/notifier/notifier_test.go`
  - **Verification**: `go test -race -count=1 ./internal/core/logger/... ./internal/core/notifier/...`

- [x] Task 3: Harden `internal/config`, `internal/core/compiler` & `main.go` (Issue #171 BUG-5, BUG-6, BUG-7, BUG-8, BUG-9, BUG-10)
  - **Scope**: `internal/config/config.go`, `internal/config/config_test.go`, `internal/config/env.go`, `internal/config/env_migrator.go`, `internal/config/env_writer.go`, `internal/config/env_writer_test.go`, `internal/config/secrets.go`, `internal/config/secrets_test.go`, `internal/core/compiler/compiler.go`, `internal/core/compiler/compiler_test.go`, `main.go`, `main_test.go`
  - **Verification**: `go test -race -count=1 ./internal/config/... ./internal/core/compiler/... .`

- [x] Task 4: Harden `internal/core/client` & Full Batch A Quality Gate Verification (Issue #171 BUG-1, BUG-2, BUG-3, BUG-4)
  - **Scope**: `internal/core/client/client_http.go`, `internal/core/client/fs_read.go`, `internal/core/client/fs_ops.go`, `internal/core/client/jobs.go`, `internal/core/client/operations.go`, `internal/core/client/remotes.go`, `internal/core/client/bandwidth.go`, `internal/core/client/client_options.go`, `internal/core/client/*_test.go`
  - **Verification**: `go test -race -count=1 ./internal/core/client/... && ./scripts/check.sh all`

## Status Updates
- 2026-12-14: Initialized Batch A plan for issues #160 and #171.
- 2026-12-14: Completed Task 1 (state, security), Task 2 (logger, notifier), Task 3 (config, compiler, main.go), and Task 4 (client hardening & full quality gate). Batch A complete.
