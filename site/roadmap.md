---
layout: default
title: Roadmap
nav_order: 4
description: "Bisync Hub strategic priorities, upcoming milestones, and core shipped capabilities."
---

# Project Roadmap

Bisync Hub is built through test-driven micro-iterations (>80% test coverage target) to turn `rclone bisync` into a safe, observable, zero-dependency synchronization control plane.

| Status | Focus Area | Key Deliverables |
| :--- | :--- | :--- |
| **In Progress** | **Onboarding, Alerts & Reliability** | Watchdog dead-man's-switch pings (#204), CI headless Chrome smoke test (#206), guided canary onboarding (#138), Apprise/webhook alerts (#192), and read-only quota bars (#102). |
| **Up Next** | **Async Transfers & Homelab Ops** | Official multi-arch Docker/GHCR stack (#99), encrypted backup/restore archive (#145), and unified async RC transfer & job dock with shared `pathguard` (#137). |
| **Deferred** | **Edge Auth, OTel & One-Way Modes** | Full `X-Forwarded-*` normalization, `AUTH_MODE` gateways, and OTel/OTLP (ADR-020); scheduled `one_way_copy` backup mode (#135). |
| **Shipped** | **Core v1.0 Foundation (`beta.1`–`beta.27`)** | FSM queue orchestrator, 4-analyzer conflict engine, cryptographic audit ledger, `TRUSTED_PROXIES` actor attribution, native MCP server, and embedded Vue 3 cockpit. |

---

## 🟡 Near-Term Strategic Priorities

### 1. Homelab Reliability, Onboarding & Alerting
Remove silent-failure traps and streamline first-run Linux setup without enterprise bloat:
* **Watchdog & Outbound Alerts:** Wire `WATCHDOG_PING_URL` dead-man's-switch pings (#204) and add generic HTTP webhook / Apprise-compatible notifications (#192).
* **Guided First Run:** Automated directory pre-flight, 1-click `RCLONE_TEST` canary seeding, and dry-run baseline approval (#138).
* **Visibility & Safety Nets:** Read-only storage quota bars (#102 Part A), CI headless Chrome smoke testing (#206), and MCP protocol/confirmation-gate suite (#191).

### 2. Async Transfers, Packaging & Portability
* **Unified Async Transfer & Job Dock (#137):** Run ad-hoc Explorer copy/move/sync operations via `_async` Rclone RC jobs with persisted job state and shared bidirectional `pathguard` checks.
* **Official Container Stack (#99) & Encrypted Backups (#145):** Multi-arch Docker/GHCR stack (`PUID`/`PGID`) and single-file encrypted `backup`/`restore` archives (Argon2id + AES-256-GCM + SHA-256 manifest).

> *Note on VFS Mounts & Local Watchers:* Standalone FUSE VFS mount management (#140) and `fsnotify` watching (#139) were intentionally closed as `not planned` to keep Bisync Hub focused on rock-solid, predictable `rclone bisync` workflows.

---

## 🔮 Future Vision & Research

* **Peer-to-Peer State Coordination:** Multi-node cluster coordination for synchronizing across distributed homelab nodes or branch offices without central lock bottlenecks.
* **Encrypted Remote Telemetry:** Zero-knowledge status reporting that monitors multi-device sync health without exposing file paths or metadata.

---

## 🟢 Shipped Foundation (Available Now)

All core capabilities below are implemented, verified by automated Chromium E2E and real-Rclone sandbox suites, and shipped in the single-binary release:

### Safety, Conflict Resolution & Rollback
* **Interactive Deletion & Diff Review:** Dry-run mutation inspection (`+ CREATE`, `~ MODIFY`, `- DELETE`) that halts execution when deletion thresholds trip, backed by write-ahead log (WAL) rollback staging.
* **4-Analyzer Heuristic Conflict Engine:** Parallel evaluation of file size divergence, binary magic-byte signatures, provider clock skew (e.g., OneDrive 2-second windows), and edit velocity—auto-resolving high-confidence changes ($\ge 85\%$) and quarantining risky collisions ($< 60\%$).
* **Profile Configuration Snapshots:** Automated version history with 1-click rollback via the Web UI, REST API, or MCP tools.

### Control Plane & Multi-Profile Orchestration
* **FSM Lifecycle & Queue Manager:** Deterministic state machine (`idle` → `validating` → `running` → `review_required` / `completed`) with bounded worker concurrency and live SSE/WebSocket progress streaming.
* **3-Tier Operational Flags & Curated Cloud Toggles:** Inherited flag hierarchy (`Execution > Profile > Global > Default`) with guided CLI-to-RC compilation, rename tracking, and one-click presets for Google Drive, OneDrive, S3, and Dropbox.
* **Remote MD5 Deduplication:** Safe duplicate cleanup (`oldest`, `newest`, `list`) with automated baseline resyncing to prevent false deletion barriers.

<div class="screenshot-grid">
  <div class="screenshot-frame">
    <img src="{{ '/assets/images/screenshots/bisync-hub_google-drive-oauth-configuration.png' | relative_url }}" alt="Google Drive OAuth Configuration" />
    <div class="caption">
      <span class="title">Google Drive OAuth</span>
      <span>Guided provider setup & curated flags</span>
    </div>
  </div>
  <div class="screenshot-frame">
    <img src="{{ '/assets/images/screenshots/bisync-hub_microsoft-onedrive-oauth-configuration.png' | relative_url }}" alt="Microsoft OneDrive OAuth Configuration" />
    <div class="caption">
      <span class="title">Microsoft OneDrive OAuth</span>
      <span>Personal & Business Graph API integration</span>
    </div>
  </div>
</div>

### Native AI / MCP Integration & Cockpit UI
* **Embedded Dual-Transport MCP Server:** Pure-Go Model Context Protocol server (`stdio` and HTTP `sse`) exposing 11 token-optimized tools, read-only mode, structured abort diagnostics, and cryptographic confirmation tickets for destructive operations.
* **Single-Binary Vue 3 Cockpit:** Zero-dependency Go binary embedding a PrimeVue/Tailwind fleet dashboard, live MCP Inspector modal, and built-in diagnostic runbooks.

### Auditability & Security Hardening
* **Cryptographic Immutable Audit Ledger:** Append-only SQLite ledger protected by `BEFORE UPDATE/DELETE` triggers and SHA-256 hash chaining, complete with recursive secret redaction and CSV/JSONL compliance export.
* **Process & Path Isolation:** Advisory POSIX file locking (`flock`), local path traversal jails, and hardened input validation.
