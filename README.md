# Bisync Hub

> **Review. Decide. Sync.**

**A safe, self-hosted web UI and scheduler for `rclone bisync` with visual conflict resolution, deletion circuit breakers, and guided recovery.**

![Sync Review and Resolution](site/assets/images/screenshots/bisync-hub_sync-review-resolution.png)

`rclone bisync` is one of the most powerful two-way synchronization engines available, but running it unattended via cron means silent lock failures, scary `--resync` prompts, and accidental mass deletions.

**Bisync Hub lets you inspect and approve risky outcomes before changes touch your files.** Built as a zero-dependency single Go binary with an embedded web cockpit (`http://localhost:8080`), it integrates directly with Rclone to turn raw CLI aborts into clear, human-in-the-loop decisions.

---

## Why Bisync Hub?

When two-way sync goes wrong, raw logs leave you guessing:
- *Why is this file in conflict, and which version is newer?*
- *Why is Rclone proposing to delete 400 files?*
- *Is it safe to run `--resync` right now without data loss?*

Most tools just execute a sync. **Bisync Hub helps you understand and control it.**

| Capability | Cron / Scripts | Standard File Managers | **Bisync Hub** |
| :--- | :---: | :---: | :---: |
| **Visual conflict & `max-delete` review** | ❌ Manual CLI | ⚠️ Basic | ✅ Side-by-side diff & approval modal |
| **Crash-safe rollback & `.review_backups`** | ❌ | ❌ | ✅ Write-Ahead Log (WAL) & atomic commit |
| **Multi-profile scheduling & lock isolation** | ⚠️ DIY `flock` | ❌ | ✅ Built-in queue & per-profile isolation |
| **Canary mount protection (`RCLONE_TEST`)** | ⚠️ Manual flags | ❌ | ✅ Automatic pre-flight circuit breakers |
| **Deployment footprint** | Shell scripts | Desktop app | Single static binary (embedded web UI) |

---

## 60-Second Quickstart

**Prerequisites:** A Linux host with `rclone` installed in `PATH` and your remotes configured (`rclone config`).

### Option A: Download Pre-Built Static Binary (Recommended)
```bash
# Download the latest release (linux-amd64; also available for arm64, armv7, riscv64)
curl -Lo bisync-hub https://github.com/slemmercs/rclone-bisync/releases/latest/download/bisync-hub-linux-amd64
chmod +x bisync-hub

# Start the web cockpit on http://localhost:8080
./bisync-hub dashboard
```

### Option B: Build & Install Systemd Service from Source
```bash
git clone https://github.com/slemmercs/rclone-bisync.git
cd rclone-bisync

# Uses existing Rclone on PATH (pass --install-rclone to install Rclone automatically)
sudo bash deploy/install.sh
```
*(Run `sudo bash deploy/install.sh --help` to view custom port, target directory, and dry-run flags.)*

---

## Core Capabilities

- **🛡️ Human-in-the-Loop Conflict & Deletion Review:** Pauses syncs that breach deletion thresholds (`MaxDeletePercentage` / `MaxDeleteCount`) or hit file collisions, staging backups in `.review_backups/` so you can resolve files individually (`keep-local`, `keep-remote`, `keep-both`, `newest`, `oldest`) with atomic rollback ([ADR-008](docs/architecture/adr/ADR-008-WAL-Resilient-Interactive-Conflict-Review.md)).
- **🔒 Multi-Layered Safety Circuit Breakers:** Verifies `RCLONE_TEST` canary files before running to prevent catastrophic deletions on unmounted drives, and confines local operations to configured root paths ([ADR-006](docs/architecture/adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)).
- **🧭 Deterministic Multi-Profile Scheduler:** Isolates independent sync profiles in a fair-queue state machine (`idle` → `validating` → `running` → `review_required`) with cooperative job cancellation—no overlapping runs or stale lock thrashing ([ADR-001](docs/architecture/adr/ADR-001-Profiles-As-Primary-User-Object.md)).
- **🗂️ Dual-Pane Explorer & Deduplication Workspace:** Browse local and remote storage side-by-side, manage `crypt` / `hasher` overlays, preview files, and clean up duplicates via SHA-256/MD5 or name/size matching.
- **📜 Tamper-Evident Audit Ledger:** Records every mutation in an append-only SQLite ledger with SHA-256 hash chaining and CSV/JSONL compliance exports ([ADR-004](docs/architecture/adr/ADR-004-Immutable-Audit-Ledger.md)).
- **🤖 Native MCP Server for AI Agents:** Expose 10 operational tools and 5 resources over `stdio` or `sse` (`./bisync-hub mcp`) with cryptographic confirmation tickets for destructive actions.

---

## Cockpit Tour

<details open>
<summary><b>Multi-Profile Fleet Overview & Engine Telemetry</b></summary>

![Fleet Overview](site/assets/images/screenshots/bisync-hub_fleet-overview.png)
![Engine Telemetry](site/assets/images/screenshots/bisync-hub_engine-telemetry.png)
</details>

<details>
<summary><b>Profile Settings, Storage Remotes & Cryptographic Audit Ledger</b></summary>

![Profile Settings](site/assets/images/screenshots/bisync-hub_profile-settings.png)
![Storage Remotes](site/assets/images/screenshots/bisync-hub_storage-remotes.png)
![Audit Ledger](site/assets/images/screenshots/bisync-hub_audit-ledger.png)
</details>

---

## Documentation & Architecture

- **[Architecture Decision Records (ADRs)](docs/architecture/adr/README.md)** — Core invariants, state machine design, and security model.
- **[Design Specifications](docs/design/README.md)** — Operational flags, review engine rules, and safety policies.
- **[AI-Assisted Development Disclosure](./AI_DISCLOSURE.md)** — How AI tooling is used alongside human review and release control.

---

## Contributing & Quality Gate

Bisync Hub is compiled as a single self-contained binary with embedded Vue 3 + PrimeVue 4 assets (`//go:embed`). Contributors do not need Node.js installed unless modifying frontend source files.

Before submitting a pull request, run the 8-stage validation suite (formatting, license audit, TypeScript contract drift check, Vitest, `staticcheck`, secret scan, `go test -race`, and cross-platform build checks):

```bash
./scripts/check.sh all
```

---

## What Bisync Hub Is Not

Bisync Hub is a focused operational and safety layer for `rclone bisync`—it is **not** a replacement for Rclone, a hosted SaaS platform, or a general-purpose cloud file manager.

## Acknowledgements

Bisync Hub integrates with and builds upon **[Rclone](https://rclone.org/)**, created by Nick Craig-Wood and maintained by the Rclone community (MIT License). Bisync Hub is an independent project and is not affiliated with or endorsed by the Rclone project.
