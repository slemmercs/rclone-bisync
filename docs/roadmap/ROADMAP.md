# Bisync Hub Strategic Roadmap

This roadmap outlines the strategic direction, architectural horizons, and forward-looking milestones for **Bisync Hub**.

---

## Vision & Guiding Principles

**"Review. Decide. Sync."**

Bisync Hub exists to be the safest, most transparent, and most resilient way to operate Rclone Bisync across desktop and homelab environments.

### Guiding Principles

1. **User Safety & Data Loss Prevention First**: Destructive actions always require deterministic barriers, dry-run previews, or explicit operator confirmation.
2. **Crash-Resilient Atomicity**: All state mutations, telemetry writes, and review decisions use atomic file replacement and race-free POSIX advisory locking (`flock`).
3. **Operational Transparency**: System state, failure causes (`TOO_MANY_DELETES`, missing canaries, lock contention), and flag effects must be comprehensible to operators without guesswork.
4. **Zero Global Pollution**: Native Go single binary distribution with embedded assets and zero external runtime dependencies.

---

## Delivered Releases & Milestone History

All historical releases, delivered epics, and version changelogs (from initial architecture port through `v1.0.0` GA) are documented in detail in our official release notes:

👉 **[View All Delivered Releases on GitHub](https://github.com/slemmercs/rclone-bisync/releases)**

### Production Milestone: v1.1.0 Cockpit UI/UX Polish & Review Cockpit
- **Two-Tier Header & Dynamic Profile Sync Control**: Clear hierarchical separation between primary navigation tabs and active profile context, dynamic `Sync: <Profile Name>` button with responsive truncation, and streamlined quick-actions.
- **Unified 3-Tab Safety & Conflict Review Modal**: Consolidated sync conflicts, pending deletions (`--max-delete`), and resync baseline diff previews into a single high-efficiency cockpit (`ConflictReviewModal.vue`) with multi-select batch resolution, path search, and single-click execution.
- **Unified Safety Alert Routing**: Consolidated ambiguous multi-badge header alerts into a single prioritized review trigger navigating directly into the active review tab.
- **Fleet Overview Ergonomics & Audit Fallback Hydration**: Enabled profiles KPI ribbon, whole-card selection, right-aligned action buttons, humanized relative run durations (`Last Run: 3m ago (16.3s)`), direct `[✎ Edit]` routing into `ProfileManagerModal`, and backend `hydrateProfilesFromAudit` fallback for uninitialized profile states.
- **Destructive Sync Action Protection**: Isolated `Resync (Baseline)` and `Force Sync` operations under a `More Actions ▾` split dropdown with guidance descriptions and click-outside dismissal.
- **Distinctive Run & Job Ledger Badges**: Replaced static prefix truncation with `formatRunBadge` and `formatShortRunId`, prioritizing RC `job_id` or unique time/entropy identifiers.
- **Automated Sandbox Baseline Initialization**: Pre-initialized bisync baseline cache in `run-sandbox.sh` and seeded secondary profile executions to ensure zero-error initial test runs.

### Production Milestone: v1.0.0 General Availability (GA)
- **Control-Plane Safety Gates & `--resync` Diff Barrier (`#100`)**: Service-layer baseline dry-run verification gate (`internal/profiles/resync_gate.go`) with automated downgrade, cryptographically signed TTL confirmation tickets (`internal/core/security/ticket.go`), `--confirm-resync` CLI flag, zero-delta fast-tracking, and candidate extraction into `RESYNC_BASELINE` review sessions.
- **Post-Sync Deep Integrity Verification Engine (`#100`)**: Background asynchronous parity auditing (`operations/check` and `cryptcheck`), cryptographic audit ledger events (`INTEGRITY_VERIFIED` / `INTEGRITY_DRIFT_DETECTED`), and interactive verification modal (`ModalIntegrityVerify.vue`).
- **Interactive Filter & Exclude Rule Simulator (`#100`)**: Pure-Go Rclone glob-to-regex evaluator testing against live directory listings with canary skipping and safe path confinement, paired with frontend simulation panel (`FilterSimulatorPanel.vue`).
- **Security Hardening & Trusted Reverse Proxy CIDR Verification**: Reverse proxy trust boundaries (`internal/server/proxy_trust.go`, `TRUSTED_PROXIES`), CSRF protection (`X-Dashboard-Request`), RFC 6761 local address validation, and Go stdlib CVE remediation.
- **Frontend Decomposition & AST Contract Parity**: Consolidated badge and formatting utilities, AST TypeScript contract generator (`cmd/gendocs/ts_generator.go`), and strict schema synchronization (`cmd/check contracts`).
- **Per-Profile Review Session Isolation**: Multi-profile review isolation preventing cross-profile sync blocking, and automated remote `.review_backups/` lifecycle pruning.
- **Single-Binary Vue 3 Cockpit SPA**: Vite 8 + Vue 3 / PrimeVue 4 Cockpit Single-Page Application embedded directly in the static binary (`//go:embed dashboard/frontend/dist/*`) with zero external runtime dependencies.
- **21 Codified Architecture Decision Records (`ADR-001` through `ADR-021`)**: Complete architectural specifications establishing defense-in-depth security, concurrency control, and crash-resilient atomicity.

### Key Pre-v1.0 Epics (beta.28 – beta.36)
- **Legacy Frontend Sundown & Default Cockpit SPA (`v1.0.0-beta.36`)**: Promoted Vite 8 + Vue 3 / PrimeVue 4 Cockpit Single-Page Application (SPA) to the default UI served at `GET /` and `GET /cockpit`, retired ~60 legacy files (~5,000 LOC), updated license & template safety validators, and resolved race conditions in deep file path navigation across tabs and dual panes (`applyTargetJump` / #96).
- **Storage Control Plane FSM Hardening & Queued Upload Dock (`v1.0.0-beta.35`)**: Explicit finite state machine (`SyncFSM`), dynamic Rclone RC flag switcher, FIFO fair scheduler queue (`ModalQueueManager`), non-blocking asynchronous Upload Dock (`ModalUploadDock.vue`, `internal/services/upload_dock.go`), atomic `.env` lifecycle with daemon unlock, and full Vue 3 / PrimeVue 4 rewrite.
- **Deduplication Workspace Hardening & 2MB RC Protection (`v1.0.0-beta.34`)**: Dedicated dedupe modal isolation, staged candidate drawer (`DedupeStagedDrawer.vue`), strict 2MB RC limit clamping, and `ActionDedupeBatchExecuted` audit taxonomy.
- **Dual-Pane Directory Explorer Comparison & File Previews (`v1.0.0-beta.33`)**: Multi-file selection with cryptographic hash comparison (`ModalCompare.vue`), text/image file previews (`ModalFilePreview.vue`), streaming downloads, and unified run-level event folding in Log Dock.
- **Deep File Path Navigation & Pinned Log Audit Dock (`v1.0.0-beta.32`)**: Contextual path tokenizer extracting file mutations from logs, synchronized dual-pane profile switching & directory loading, transient pulse row highlight animation, and IDE-style collapsible pinned Log Audit Dock with height presets and N/P keyboard stepping.
- **FullRemoteTarget Local Path Preservation & Go 1.26.11 (`v1.0.0-beta.31`)**: Raw filesystem path handling for local destinations, Go 1.26.11 vulnerability patch (`GO-2026-6859`), and elevated test coverage (>85% under race detection).
- **Remote Cloud Web Link Navigation ("Open on Remote") (`v1.0.0-beta.30`)**: Canonical cloud URL resolution via Rclone RC `operations/publiclink` with capability filtering for Google Drive and OneDrive.
- **Unified Operational Log Ledger & Run ID Correlation (`v1.0.0-beta.29`)**: Structured high-density table view aligning `bisync.log` events with Audit Ledger records, Run ID correlation chips (`#run-...`), and daemon trace inspection.
- **Configuration Snapshot & One-Click Rollback (`v1.0.0-beta.28`)**: Automated configuration backups, SHA-256 integrity verification, timestamped JSON snapshots under `config_snapshots/`, and one-click rollback REST API.

---

## Forward-Looking Horizons

### Horizon 1: v1.1.0 Storage Expansion & Homelab Packaging

The immediate focus following the production `v1.0.0` GA release centers on containerized deployment, pure-RC storage virtualization, and standards-based observability:

#### 1. Official Multi-Arch Container Stack (Docker / Compose) (#99)
- Rootless multi-arch container images (`linux/amd64`, `linux/arm64`) with pre-packaged Rclone and Bisync Hub binaries.
- Production `docker-compose.yml` templates with persistent volume mappings, environment secret injection, and healthcheck probes.

#### 2. Pure-RC Storage Toolbox & Remote VFS Mounts (#101)
- **Remote Mount Manager**: Supervise background Rclone VFS mount lifecycles directly over Rclone RC (`/mount/*`) on Linux (FUSE) with health keepalive probes and clean unmount handlers (`fusermount -u`).
- **Storage Virtualization**: Provision stacked multi-cloud topologies (`union` + `chunker` + `crypt`) via Rclone RC `/config/create`.

#### 3. Remote Quota Visualization & Trash Management (#102)
- Visual storage capacity and usage indicators per cloud remote using `operations/about`.
- Safe remote trash inspection and purge capabilities guarded by confirmation barriers.

#### 4. Opt-In OpenTelemetry Observability (OTel/OTLP)
- Export sync run durations, transferred byte counts, lock contention wait periods, error rates, and daemon health metrics directly over standard OTLP (gRPC / HTTP) to Prometheus OTel receivers, OpenTelemetry Collectors, or Grafana Tempo/Mimir.

#### 5. Portable Configuration Bundle & Host Migration
- Multi-artifact `.bhub` bundle packaging `bisync.env`, `rc-secrets.env`, `profiles.json`, `profiles_history.json`, and remote topology definitions with SHA-256 manifests.
- Dual security export modes: Sanitized Blueprint (safe for sharing, credentials scrubbed) vs. Encrypted Full Backup (Argon2id + AES-256-GCM passphrase protection).
- 4-stage transactional import engine with pre-flight dry-run path remapping, pre-import safety snapshots, and atomic Rclone RC remote replay.
- Dedicated Cockpit UI (*Settings* $\rightarrow$ *Portability & Backup*) and CLI commands (`rclone-bisync config export/import`).
- Refer to [`docs/design/portable_configuration_bundle_design_specification.md`](../design/portable_configuration_bundle_design_specification.md).

---

### Horizon 2: Advanced Notifications & Real-Time Alerts

Expands operator alerting for unattended server environments and background sync runs.

#### 2. Native Browser Notifications & Real-Time Alerting
- HTML5 Web Notification API alerting operator when safety barriers trigger (`TOO_MANY_DELETES`), sync jobs fail, or conflict reviews are pending.
- Cockpit settings toggle with notification permission request flow.
- Window focus handlers redirecting operator directly to the relevant conflict resolution drawer or error trace when clicked.

---

### Horizon 3: Storage Expansion & Native Infrastructure

Broadens platform integration and system storage capabilities.

#### 3. Remote Mount Lifecycle Manager & Multi-Cloud Pooling
- **Stage A (Remote Mount Manager)**: Pure-Go daemon managing Rclone VFS mount lifecycles on Linux (FUSE) with health keepalive probes, background daemon supervision, and clean unmount handlers (`fusermount -u`).
- **Stage B (Pooled Storage Engine)**: Programmatic provisioning of stacked multi-cloud topologies (`union` + `chunker` + `crypt`) via Rclone RC `/config/create`. Combines disparate storage backends into a unified virtual drive guarded by Bisync Hub safety barriers.

#### 4. Local IPC via Unix Domain Sockets
- Replaces loopback TCP ports with local Unix domain sockets (`unix:///run/user/$UID/rclone.sock`) with strict `0600` permissions.
- Eliminates local port contention and unauthorized loopback snooping in multi-user and containerized environments.

#### 5. Native Desktop Application Packaging (Wails)
- Standalone native desktop application bundle with native OS system tray integration, sleep/wake network reconnect hooks, and offline desktop notifications.

---

## Long-Term Direction & Non-Goals

To maintain high code quality and focus, Bisync Hub is explicitly **not** intended to become:
- **A multi-tenant cloud SaaS platform**: It is optimized as a sovereign, self-hosted homelab and desktop hub.
- **A proprietary replacement for upstream Rclone**: Bisync Hub wraps and orchestrates official Rclone RC engines rather than re-implementing cloud storage protocols.
- **An arbitrary text/binary diff merge editor**: File content diff merges are intentionally deferred to specialized diff tools.
