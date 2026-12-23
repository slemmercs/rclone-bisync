# Implementation Plan: Wave 4 — Multi-Arch Container Stack & Unified Async Transfer Engine (#99, #137, #101)

## Proposed Changes

Wave 4 delivers the remaining operational and storage-engine items in three sequential tracks:

1. **Track A — `#99` Official Multi-Arch Container Stack** (independent, ships first)
   - Reuses Wave 2 `internal/core/notifier/webhook.go` (`#192`) and `SendWatchdogPing` (`#208`), plus Wave 3 encrypted backup/restore (`#145`).
   - Adds `IsHeadless()` desktop notification auto-suppression (**no `shoutrrr` dependency**).
   - Unprivileged multi-stage `Dockerfile` (`linux/amd64`, `linux/arm64`, **no `fuse3`** since `#140` is closed).
   - NAS-safe `entrypoint.sh` (`PUID`/`PGID`, soft-failed `chmod`/`chown` for Synology/TrueNAS ACLs, `:ro` warning + CRLF/BOM check on `rclone.conf`, optional `rclone rcd` supervisor, final `exec gosu`).
   - Reference `docker-compose.yml`, `.env.example`, and `README.md` with Synology (`1026:100`), TrueNAS (`568:568`), Unraid (`99:100` + cache/exclusive share note), `:rw` + local storage warning for `/config/rclone`, and Apprise/webhook + `WATCHDOG_PING_URL` docs.
   - `.github/workflows/docker.yml` Buildx multi-arch push to `ghcr.io/slemmercs/rclone-bisync` + Trivy scan.

2. **Track B — `#137` Unified Asynchronous Transfer & Job Dock** (with shared `pathguard` retained from closed `#140`)
   - Slice order: **Phase 0 (RC spike)** → **Phase 1A (`copy` + dry-run-gated `sync`)** → **Phase 1B (dry-run-gated `move`)** → **Phase 2 (Cockpit Transfer & Job Dock UI)** → **Phase 3 (upload staging unification & retiring `ModalUploadDock.vue`)**.
   - Default deferral timeout: `24h` (`TRANSFER_DEFERRAL_TIMEOUT`).
   - Immediate fail/surface of `waiting_for_sync` jobs if the blocking bisync profile transitions out of `RUNNING` into `REVIEW_REQUIRED`, `REQUIRES_RESYNC`, or `FAULT`, plus manual cancellation while waiting.

3. **Track C — Close `#101`**
   - Update checklist and close umbrella epic `#101` once `#137` merges.

## Verification Plan

- Track A (`#99`): `go test -count=1 -race ./internal/core/notifier/...`, shell/compose/workflow checks, and `./scripts/check.sh`.
- Track B (`#137`): Phase 0 RC spike doc; `go test -count=1 -race ./internal/core/pathguard/... ./internal/transfer/... ./internal/profiles/... ./internal/server/...`; `cd dashboard/frontend && npm test && npm run build`; `./scripts/check.sh`.
