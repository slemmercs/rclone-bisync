# Implementation Plan: Portable Configuration Bundle & Architecture Alignment

## Proposed Changes

Author the comprehensive technical design specification for the **Portable Configuration Bundle & Host Migration** system, register it within the design registry, update the strategic roadmap and tactical backlog, and correct the legacy diagram annotation in the architecture overview.

### Affected Components & Packages

- `docs/design/portable_configuration_bundle_design_specification.md`: Concrete design specification covering multi-artifact inventory (`bisync.env`, `rc-secrets.env`, `profiles.json`, `profiles_history.json`, remote metadata), wire format schemas, Argon2id/AES-256-GCM encryption, redacted vs. encrypted export modes, 4-stage atomic transactional import, base path remapping, and UI/CLI contracts.
- `docs/design/README.md`: Register the new design specification in the Master Specifications Registry and Domain Groupings.
- `docs/architecture/ARCHITECTURE_OVERVIEW.md`: Correct line 57 diagram node from `rclone rcd --rc-no-auth / loopback` to `rclone rcd --rc-user/--rc-pass / loopback`.
- `docs/roadmap/ROADMAP.md`: Add "Portable Configuration Bundle & Host Migration" to Horizon 1 (v1.1.0 Storage Expansion & Homelab Packaging) alongside containerization.
- `docs/roadmap/backlog.md`: Add prioritized engineering backlog item with SP estimate, scope, and design references.

### Technical Strategy & Data Flow

- Dual export modes:
  - Sanitized Mode (`mode=sanitized`): Credential redaction via `security.RedactSecrets` for safe sharing, version control, and template export.
  - Encrypted Mode (`mode=encrypted`): Argon2id + AES-256-GCM symmetric encryption for complete disaster recovery preserving credentials and tokens.
- 4-Stage Transactional Import Pipeline:
  - Stage 1: Integrity & Decryption Gate (SHA-256 manifest and AES-GCM verification).
  - Stage 2: Dry-run Conflict Analysis & Base Path Remapping preview.
  - Stage 3: Automatic pre-import safety snapshot (`.bhub` backup).
  - Stage 4: Atomic POSIX file writes and Rclone RC API config updates.

### Safety & Error Handling

- Follow POSIX advisory locking and atomic `.tmp.<pid>` rename invariants per ADR-015 and ADR-016.
- Strict path confinement and credential sanitization before export serialization.

## Verification Plan

- Full automated validation via `./scripts/check.sh all`.
- Verification of markdown links, front matter, and diagram syntax.


