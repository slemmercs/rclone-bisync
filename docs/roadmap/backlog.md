# Bisync Hub Engineering Backlog

This backlog maintains the tactical, prioritized engineering queue for **Bisync Hub**. It details concrete epics, estimated story points (SP), file scopes, and design document references ready for sprint planning and implementation.

---

## Document Alignment

- **Strategic Horizons & Vision**: Refer to [`ROADMAP.md`](./ROADMAP.md) for architectural direction and long-term milestones.
- **Historical Delivered Features**: Refer to [GitHub Releases](https://github.com/slemmercs/rclone-bisync/releases) for complete changelogs of all released versions (`v1.0.0-beta.1` through `v1.0.0` GA).
- **Active Sprint Planning**: Active micro-tasks are tracked in [`task_plan.md`](./task_plan.md) and designed in [`implementation_plan.md`](./implementation_plan.md).

---

## Prioritized Work Queue (v1.1+ Horizons)

### 1. Official Multi-Arch Container Stack (Docker / Compose) (#99)
- **Estimate**: 4–6h | 3 SP
- **Priority**: Sprint Priority (v1.1)
- **Objective**: Provide official rootless multi-arch Docker images and production Compose stacks.
- **Scope & Architecture**:
  - Multi-arch Dockerfile (`linux/amd64`, `linux/arm64`) bundling pre-compiled static Go binary and minimal Rclone runtime.
  - Production `docker-compose.yml` with persistent configuration volumes, healthcheck probes, and unprivileged user execution.
  - Automated GitHub Actions multi-arch container build and push to GitHub Container Registry (`ghcr.io/slemmercs/bisync-hub`).

---

### 2. Pure-RC Storage Toolbox & Daemon VFS Mounts (#101)
- **Estimate**: 8–10h | 8 SP
- **Priority**: Planned (v1.1)
- **Objective**: Resilient virtual storage endpoints and storage virtualization (`internal/mount`).
- **Scope & Architecture**:
  - **Stage A (Remote Mount Manager)**: Mount, inspect, configure, and unmount individual remotes to local paths via Rclone RC `/mount/*` endpoints. Keepalive probes with automatic reconnect on transient network drops.
  - **Stage B (Pooled Storage Engine)**: Provision stacked multi-cloud topologies (`union` + `chunker` + `crypt`) over RC `/config/create`. Combines disparate storage tiers into a single encrypted virtual drive guarded by Bisync Hub's safety probes.
- **Design Reference**: [`docs/design/remote_mount_manager_design_specification.md`](../design/remote_mount_manager_design_specification.md)

---

### 3. Remote Quota Visualization & Trash Management (#102)
- **Estimate**: 3–5h | 3 SP
- **Priority**: Planned (v1.1)
- **Objective**: Real-time cloud storage quota inspection and remote trash bin management.
- **Scope & Architecture**:
  - Query remote capacity, total usage, and free space via Rclone RC `operations/about`.
  - Visual gauge components and capacity cards in Cockpit Explorer and Fleet views.
  - Trash bin lifecycle inspection (`operations/list` trash) and safe purge execution guarded by confirmation barriers.

---

### 4. Opt-In OpenTelemetry Observability (OTel/OTLP)
- **Estimate**: 4–5h | 3 SP
- **Priority**: Planned (v1.1)
- **Objective**: Production self-hosted telemetry export via standard OTLP (gRPC / HTTP).
- **Scope & Architecture**:
  - Strict opt-in OTel exporter activated only when `OTEL_EXPORTER_OTLP_ENDPOINT` is configured.
  - Zero-leak telemetry: emit sync durations, transferred bytes, lock contention times, and error counters with sensitive file names and credentials masked per ADR-020.
- **Key Files**: `internal/telemetry/otel.go`, `bisync.env`.

---

### 5. Portable Configuration Bundle & Host Migration
- **Estimate**: 6–8h | 5 SP
- **Priority**: Planned (v1.1)
- **Objective**: Full-fleet portable configuration export/import for disaster recovery, host migrations, and Docker container stacks (#99).
- **Scope & Architecture**:
  - Packaging engine compiling `bisync.env`, `rc-secrets.env`, `profiles.json`, `profiles_history.json`, and Rclone remote metadata into a unified `.bhub` envelope.
  - Dual export modes: Sanitized Blueprint (`security.RedactSecrets`) vs. Encrypted Full Backup (`Argon2id` + `AES-256-GCM`).
  - 4-stage transactional import engine with pre-flight dry-run path remapping, pre-import safety snapshots, and atomic Rclone RC remote replay.
  - Dedicated Cockpit UI (*Settings* $\rightarrow$ *Portability & Backup*) and CLI commands (`rclone-bisync config export/import`).
- **Key Files**: `internal/services/portability_service.go`, `internal/models/portability.go`, `internal/server/handlers_portability.go`, `cmd/config.go`, `dashboard/frontend/src/views/SettingsPortabilityTab.vue`.
- **Design Reference**: [`docs/design/portable_configuration_bundle_design_specification.md`](../design/portable_configuration_bundle_design_specification.md)

---

### 6. Native Browser Notifications
- **Estimate**: 3–4h | 2 SP
- **Priority**: Minor UI (v1.1)
- **Objective**: HTML5 Web Notification API alerting operator when safety barriers trigger (`TOO_MANY_DELETES`), sync jobs fail, or conflict reviews are pending.
- **Scope & Architecture**:
  - Request permission workflow with settings toggle in Cockpit.
  - Dispatch browser notifications on sync failure, barrier trips, and conflict sessions.
  - Window focus handlers to bring Bisync Hub dashboard to front when clicking notifications.
- **Key Files**: `dashboard/frontend/src/composables/useNotifications.ts`, `dashboard/frontend/src/App.vue`.

---

### 6. Local Inter-Process Communication (IPC) via Unix Domain Sockets
- **Estimate**: 4–6h | 3 SP
- **Priority**: Infrastructure
- **Objective**: Replace loopback TCP ports with local Unix domain sockets.
- **Scope & Architecture**:
  - Communicate over `unix:///run/user/$UID/rclone.sock` with strict `0600` permissions.
  - Eliminate local port contention and unauthorized loopback snooping.
  - Dual-mode support for bare-metal user sessions and containerized volume bind-mounts.

---

### 7. Native Desktop Application Packaging (Wails)
- **Estimate**: 4–6h | 3 SP
- **Priority**: Packaging
- **Objective**: Standalone native desktop application bundle without browser dependency.
- **Scope & Architecture**:
  - Wails v2 wrapper around Go backend and embedded frontend.
  - System tray icon with real-time sync status badges.
  - Native desktop notifications on conflict alerts and safety barrier trips.
