# Implementation Plan: Architecture Overview with Mermaid Diagrams

## Proposed Changes

Create a comprehensive architectural document `docs/architecture/ARCHITECTURE_OVERVIEW.md` documenting the current state of Bisync Hub using Mermaid diagrams across system topology, package architecture, profile lifecycle FSM, sync/review execution flow, defense-in-depth safety layers, and the AST contract generation pipeline. Cross-link this document from `docs/architecture/ARCHITECTURE_PRINCIPLES.md` and `docs/architecture/adr/README.md`.

### Affected Components & Packages

- `docs/architecture/ARCHITECTURE_OVERVIEW.md`: Comprehensive new architecture document with 6 Mermaid diagrams.
- `docs/architecture/ARCHITECTURE_PRINCIPLES.md`: Add navigation link to `ARCHITECTURE_OVERVIEW.md`.
- `docs/architecture/adr/README.md`: Add reference link to the new architecture overview.

### Technical Strategy & Data Flow

- System Topology: Mermaid flowchart showing single binary, embedded Vue 3 SPA, MCP server, proxy trust boundary, supervised `rclone rcd`, local filesystem jails, and cloud storage providers.
- Dependency Graph: Package hierarchy and dependency injection from `internal/app.Container` through presentation, services, engine, core primitives, and audit ledger.
- Finite State Machine: Mermaid state diagram of profile execution lifecycles and conflict review states.
- Sync & Review Flow: Mermaid sequence diagram illustrating pre-flight canary checks, execution, conflict trapping, heuristic evaluation, resolution, and audit ledger persistence.
- Safety Layers: Multi-layer defense-in-depth diagram.
- Contract Pipeline: AST code generation and verification gate diagram.

### Verification Plan

- Run `./scripts/check.sh all` to ensure documentation additions meet markdown, template, and quality gate requirements.






