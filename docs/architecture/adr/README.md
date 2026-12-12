# Architecture Decision Records (ADRs)

## Purpose

Architecture Decision Records (ADRs) document significant technical, architectural, and governance decisions made in Bisync Hub. They capture the context, rationale, trade-offs, and consequences of key choices to maintain architectural consistency over time.

For an overarching visual representation of the current system architecture synthesized from these ADRs, see the **[Architecture Overview & System Design](../ARCHITECTURE_OVERVIEW.md)**.

---

## Registry of Decisions

| ADR | Title | Status | Date | Primary Domain |
|:---|:---|:---|:---|:---|
| [ADR-000](ADR-000-Template.md) | Architecture Decision Record Template | Accepted | 2026-10-26 | Governance |
| [ADR-001](ADR-001-Profiles-As-Primary-User-Object.md) | Profiles As Primary User Object | Accepted | 2026-10-26 | Product & State |
| [ADR-002](ADR-002-Rclone-As-Source-Of-Truth.md) | Rclone Remote Control API As Source Of Truth | Accepted | 2026-10-26 | Architecture |
| [ADR-003](ADR-003-Human-In-The-Loop-Review.md) | Human-In-The-Loop Review Before Mutation | Accepted | 2026-10-26 | Safety & UX |
| [ADR-004](ADR-004-Immutable-Audit-Ledger.md) | Cryptographic Append-Only SQLite Audit Ledger | Accepted | 2026-10-26 | Security & Audit |
| [ADR-005](ADR-005-Local-First-Architecture.md) | Local-First Single Binary Deployment Model | Accepted | 2026-10-26 | Engineering |
| [ADR-006](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md) | Multi-Layered Safety Circuit Breakers & Path Confinement | Accepted | 2026-10-30 | Safety & Security |
| [ADR-007](ADR-007-Cascading-Operational-Flags-Hierarchy.md) | 3-Tier Cascading Operational Flags Hierarchy | Accepted | 2026-10-30 | Configuration & Operations |
| [ADR-008](ADR-008-WAL-Resilient-Interactive-Conflict-Review.md) | Write-Ahead Log (WAL) Resilient Interactive Conflict Review | Accepted | 2026-10-30 | Reliability & State |
| [ADR-009](ADR-009-Remote-Deduplication-With-Provider-Safeguards.md) | Remote Hash Deduplication with Provider Safeguards and Baseline Resynchronization | Accepted | 2026-10-30 | Storage & Providers |
| [ADR-010](ADR-010-Zero-Build-Design-System-And-Responsive-Telemetry.md) | Zero-Build Component Design System & Responsive Telemetry Architecture | Superseded | 2026-10-30 | Frontend & UX |
| [ADR-011](ADR-011-Modern-Frontend-Component-Architecture-And-Precompiled-Single-Binary.md) | Modern Frontend Component Architecture & Pre-Compiled Single Binary Embeddings | Accepted | 2026-11-15 | Frontend & Architecture |
| [ADR-012](ADR-012-MCP-Agent-Tooling-And-Blast-Radius-Governance.md) | Model Context Protocol (MCP) AI Agent Governance & Blast-Radius Circuit Breakers | Accepted | 2026-11-23 | AI Agent & Security |
| [ADR-013](ADR-013-Headless-Remote-OAuth2-Flow-And-Cloud-Credential-Orchestration.md) | Headless Remote OAuth2 Flow & Cloud Credential Orchestration | Accepted | 2026-11-23 | Auth & Cloud Providers |
| [ADR-014](ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md) | Profile Scheduler Concurrency Queue & Lifecycle Finite State Machine | Accepted | 2026-11-23 | Concurrency & Scheduling |
| [ADR-015](ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md) | Rclone RCD Supervision & Atomic Secret Lifecycle | Accepted | 2026-11-25 | Process Supervision & Security |
| [ADR-016](ADR-016-Configuration-Snapshots-And-One-Click-Rollback.md) | Configuration Snapshots & One-Click Rollback | Accepted | 2026-11-26 | Configuration & Reliability |
| [ADR-017](ADR-017-Virtual-Remote-Overlay-Topology-And-Incompatibility-Guards.md) | Virtual Remote Overlay Topology & Incompatibility Guards | Accepted | 2026-11-27 | Storage & Topology |
| [ADR-018](ADR-018-Non-Blocking-Upload-Dock-And-Explorer-Out-Of-Band-IO.md) | Non-Blocking Upload Dock & Explorer Out-of-Band I/O | Accepted | 2026-11-27 | Explorer & Concurrency |
| [ADR-019](ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md) | Go AST Contract Generation & CI Quality Gates | Accepted | 2026-11-28 | Engineering & Tooling |
| [ADR-020](ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md) | Reverse Proxy Trust Boundaries, Authentication Gateways, and OpenTelemetry Observability | Accepted | 2026-12-11 | Network Security & Observability |
| [ADR-021](ADR-021-Local-IPC-Via-Unix-Domain-Sockets-And-Daemon-Isolation.md) | Local IPC via Unix Domain Sockets and Daemon Isolation | Accepted | 2026-12-11 | Security & Process Supervision |

---

## ADR Lifecycle & Status Values

- **Proposed**: The decision is under discussion and has not yet been accepted.
- **Accepted**: The decision has been approved and represents the binding architecture.
- **Superseded**: The decision has been superseded by a newer ADR (e.g., *ADR-004 superseded by ADR-017*). Superseded records remain in the repository for historical rationale.
- **Deprecated**: The decision is no longer recommended or active, but has not been formally replaced.

---

## Authoring Guidelines & Naming Conventions

### 1. Naming Format
ADRs use sequential three-digit identifiers and hyphen-separated Title Case:

```text
ADR-XXX-Short-Decision-Name.md
```

### 2. Examples
- ✅ `ADR-001-Profiles-As-Primary-User-Object.md`
- ✅ `ADR-006-Safety-Before-Automation.md`
- ✅ `ADR-007-Advisory-Locking-For-Daemon-Isolation.md`
- ❌ `ADR-008-New-Sync-Service.md` *(Avoid code artifact/class names)*
- ❌ `adr-009-refactor.md` *(Must use Title Case and three digits)*

### 3. How to Propose a New ADR
1. Copy [`ADR-000-Template.md`](ADR-000-Template.md) to `ADR-XXX-Title.md` with the next sequential number.
2. Fill out all sections: Context, Decision, Rationale, Consequences, and Related Principles.
3. Add a row to the table in this `README.md` with status `Proposed`.
4. Open a pull request for team and community review.
