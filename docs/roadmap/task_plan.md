# Task Plan: Wave 4 — Multi-Arch Container Stack & Unified Async Transfer Engine (#99, #137, #101)

## Goal
Ship Track A (`#99` official multi-arch container stack without `shoutrrr` or `fuse3`, with NAS ACL/OAuth hardening), then Track B (`#137` unified async transfer & job dock in Phases 0 → 1A → 1B → 2 → 3), and finally close `#101`.

## Tasks

### Track A: `#99` Official Multi-Arch Container Stack
- [x] Task 1: Headless desktop notification auto-suppression (`IsHeadless()`)
  - **Scope**: `internal/core/notifier/headless.go`, `internal/core/notifier/notifier.go`, `internal/core/notifier/notifier_test.go`
  - **Verification**: `go test -count=1 -race ./internal/core/notifier/...`

- [x] Task 2: Unprivileged multi-stage `Dockerfile` & NAS-safe `entrypoint.sh`
  - **Scope**: `deploy/docker/Dockerfile`, `deploy/docker/entrypoint.sh`
  - **Verification**: `bash -n deploy/docker/entrypoint.sh` (+ `shellcheck` / `docker build` if installed)

- [x] Task 3: Reference Compose stack, `.env.example`, and NAS/Notification `README.md`
  - **Scope**: `deploy/docker/docker-compose.yml`, `deploy/docker/.env.example`, `deploy/docker/README.md`
  - **Verification**: `docker compose -f deploy/docker/docker-compose.yml config` (if installed) + doc review

- [x] Task 4: Multi-arch GHCR Buildx + Trivy CI workflow
  - **Scope**: `.github/workflows/docker.yml`
  - **Verification**: YAML syntax validation + `./scripts/check.sh`

### Track B: `#137` Unified Asynchronous Transfer & Job Dock
- [x] Task 5: Phase 0 — Pinned rclone RC spike (`_async`, `_group`, `core/stats`, `job/stop`, `DryRun`)
  - **Scope**: `docs/roadmap/transfer-rc-spike.md`
  - **Verification**: Documented request/response shapes against pinned rclone version

- [x] Task 6: Phase 1A — Shared `pathguard` package & deterministic `PathLockManager`
  - **Scope**: `internal/core/pathguard/`
  - **Verification**: `go test -count=1 -race ./internal/core/pathguard/...`

- [x] Task 7: Phase 1A — `internal/transfer/` store (`transfers.db`), `rc_ops.go`, `dryrun.go`, `orchestrator.go` (`copy` + dry-run-gated `sync`)
  - **Scope**: `internal/transfer/`, `internal/audit/taxonomy.go`, `internal/models/transfer.go`
  - **Verification**: `go test -count=1 -race ./internal/transfer/... ./internal/audit/...`

- [x] Task 8: Phase 1A — Wire scheduler path locks, profile fault fail-fast on `waiting_for_sync`, and HTTP API handlers
  - **Scope**: `internal/profiles/scheduler_*.go`, `internal/server/handlers_transfer.go`, `internal/server/routes.go`
  - **Verification**: `go test -count=1 -race ./internal/profiles/... ./internal/server/...`

- [x] Task 9: Phase 1B — Dry-run-gated `move` operation + consistency notes & tests
  - **Scope**: `internal/transfer/rc_ops.go`, `internal/transfer/dryrun.go`, `internal/transfer/*_test.go`
  - **Verification**: `go test -count=1 -race ./internal/transfer/...`

- [x] Task 10: Phase 2 — Cockpit Transfer & Job Dock UI + Dry-Run Preview Modal
  - **Scope**: `dashboard/frontend/src/stores/transfers.ts`, `dashboard/frontend/src/components/transfers/`, generated TS models, rebuilt `dist/`
  - **Verification**: `cd dashboard/frontend && npm test && npm run build`

- [x] Task 11: Phase 3 — Upload staging unification & retire `ModalUploadDock.vue`
  - **Scope**: `internal/transfer/`, `internal/services/upload_dock.go`, `dashboard/frontend/src/components/ModalUploadDock.vue`
  - **Verification**: `cd dashboard/frontend && npm test && npm run build && ./scripts/check.sh`

### Track C: Close `#101`
- [ ] Task 12: Reconcile and close umbrella epic `#101`
  - **Scope**: GitHub issue `#101`
  - **Verification**: Confirmed closed on GitHub

## Status Updates
- 2026-12-23: Initialized Wave 4 plan on `feat/wave-4-container-stack`.
- 2026-12-23: Completed Task 1 (`IsHeadless()` auto-suppression in `internal/core/notifier/`).
- 2026-12-23: Completed Task 2 (unprivileged multi-stage `Dockerfile` without `fuse3` + NAS-safe `entrypoint.sh`).
- 2026-12-23: Completed Task 3 (reference Compose stack, `.env.example`, and NAS/notification `README.md`).
- 2026-12-23: Completed Task 4 (multi-arch GHCR Buildx + Trivy CI workflow in `.github/workflows/docker.yml`; `./scripts/check.sh` 8/8 passed).
- 2026-12-23: Completed Task 5 (`docs/roadmap/transfer-rc-spike.md` verified live against pinned `rclone v1.76.1` `rcd`).
- 2026-12-23: Completed Task 6 (`internal/core/pathguard/` — `overlap.go`, `lock.go`, `pathguard_test.go`; `-race` passed, 86.1% coverage).
- 2026-12-23: Completed Task 7 (`internal/models/transfer.go`, `internal/audit/taxonomy.go`, `internal/transfer/` — `transfers.db` store, `rc_ops.go`, `dryrun.go`, `orchestrator.go`; `-race` passed).
- 2026-12-23: Completed Task 8 (wired `PathLockManager` + `WithStateChangeHook` into `profiles.Scheduler`, aligned `ticket_id` JSON tag with `security.RedactSecrets`, and added `/api/transfers*` REST handlers; `-race` passed across `pathguard`, `transfer`, `profiles`, `server`).
- 2026-12-23: Completed Task 9 (enabled Phase 1B `sync/move` and `operations/movefile` with mandatory dry-run barrier including `TransferOpMoveFile`; `-race` passed, 71.0% coverage).
- 2026-12-23: Completed Task 10 (added typed `transfer.ts`, Pinia `useTransfersStore`, `ModalTransferDryRun.vue`, `ModalTransferDock.vue`, Vitest unit tests, and rebuilt `dashboard/frontend/dist/`; `vue-tsc` + `vite build` passed).
- 2026-12-23: Completed Task 11 (retired `ModalUploadDock.vue`, rewired `ExplorerToolbar.vue` to unified `useTransfersStore().openDock()`, made `GET /api/transfers` return empty list when uninitialized, updated E2E smoke test, and regenerated `models.gen.ts`; all 134 Vitest tests and full `tests/e2e` passed).
