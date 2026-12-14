# Implementation Plan: Core Security, Concurrency & Audit Hardening (#153-#158)

## Proposed Changes

Systematically harden core primitives, configuration management, compiler flags, error classification, RC client interactions, and the SQLite audit ledger across packages:

- `internal/core/lock` (#158): Remove unsafe stale-lock file unlinking, add `sync.Mutex` and double-acquire protection, retry on `EINTR`, discriminate `flock` errors, and support cross-platform compilation.
- `internal/core/classifier` & `internal/core/client/backend.go` (#155): Word-boundary/structured error classification, deterministic priority ordering, command allowlist and secret-safe error truncation for `BackendCommand`.
- `internal/core/compiler` (#157): Fail-closed boolean/numeric flag compilation, flag value swallowing prevention, explicit gating for safety parameters, canary regular-file validation, and backend option escaping.
- `internal/config` (#154): Key validation, newline/null byte injection rejection, double-quote unescape round-trip, unified `export` parsing, process env filtering, symlink preservation, and permission hardening (`0600`/`0700`).
- `internal/core/client` (#156): Enforce `Idempotent: false` on mutating calls, secret-safe `extractRCError` preventing reflected request inputs, fail-closed responses in `UnlockConfig`/`GetPID`/`TouchFile`/`Dedupe`, path traversal guards on destructive operations, and `MonitorJob` cleanup using detached contexts.
- `internal/audit` (#153): URL-encoded DSN, file permission enforcement, versioned v1 JSON hash encoding with v0 backward compatibility, `UNIQUE(prev_hash)` migration constraint, `ErrLedgerTampered` sentinel with last-good-seq reporting, read-only verify without migrations, and seed safety guards.

### Affected Components & Packages

- `internal/core/lock`: `lock.go`, `lock_unix.go`, `lock_windows.go`, `lock_test.go`
- `internal/core/classifier`: `classifier.go`, `classifier_test.go`
- `internal/core/client`: `backend.go`, `client_http.go`, `encryption.go`, `fs_ops.go`, `fs_read.go`, `jobs.go`, `monitor.go`, `operations.go`, `remotes.go`, `*_test.go`
- `internal/core/compiler`: `compiler.go`, `compiler_test.go`
- `internal/config`: `env.go`, `env_writer.go`, `env_migrator.go`, `secrets.go`, `config.go`, `dto.go`, `config_test.go`
- `internal/audit`: `db.go`, `ledger.go`, `cli.go`, `migrations.go`, `migrations/00002_audit_hardening.sql`, `*_test.go`

### Technical Strategy & Concurrency Safety

- POSIX `flock` release is kernel-enforced on process death. Removing `handleStaleLock` prevents inode races and lock stealing.
- Concurrency control around file pointers via `sync.Mutex` prevents GC finalizer race releases.
- Mutating RC requests explicitly declare `Idempotent: false` and `UseGrace: false`.
- Auditing ledger enforces `UNIQUE(prev_hash)` and versioned hash verification.

## Verification Plan

- Micro-task verification commands:
  - Task 1: `go test -v -count=1 -race ./internal/core/lock/...`
  - Task 2: `go test -v -count=1 -race ./internal/core/classifier/... ./internal/core/client/... -run "TestClassify|TestBackendCommand"`
  - Task 3: `go test -v -count=1 -race ./internal/core/compiler/...`
  - Task 4: `go test -v -count=1 -race ./internal/config/...`
  - Task 5: `go test -v -count=1 -race ./internal/core/client/...`
  - Task 6: `go test -v -count=1 -race ./internal/audit/... ./internal/services/... ./internal/server/...`
- Full test and quality suite:
  - `MIN_COVERAGE=85.0 RUN_RACE=true ./scripts/check.sh all`
