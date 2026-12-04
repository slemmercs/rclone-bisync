# ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle

**Status:** Accepted

**Date:** 2026-11-25

---

## Context

Bisync Hub relies on Rclone as its foundational storage engine and remote control provider. The central `rclone.conf` configuration file contains sensitive access tokens, OAuth refresh secrets, API credentials, and endpoint connection parameters across all configured cloud providers.

To protect these credentials against unauthorized disk inspection, Rclone supports encrypting `rclone.conf` at rest using a master password (`RCLONE_CONFIG_PASS`). However, encrypting the configuration introduces critical lifecycle challenges for a headless, local-first background daemon:

1. **Interactive Prompt Hangs**: Without access to `RCLONE_CONFIG_PASS`, `rclone rcd` and background synchronization commands halt waiting for interactive TTY stdin input (`Enter configuration password:`), causing scheduled systemd services and unattended synchronization runs to hang indefinitely.
2. **Credential Exposure Risks**: Storing passphrases in general-purpose environment files (`bisync.env`) or passing them via process arguments (`--password-command` / CLI flags) exposes secrets to version control commits, bug report diagnostics, and process tree inspection (`ps aux`).
3. **State Corruption & Partial Writes**: Naive file writes to configuration and credential stores risk truncated files or partial writes if the system experiences a power loss or crash mid-mutation.

An architectural standard is required to supervise `rclone rcd` process lifecycles and safely manage encryption passphrases at rest without human intervention on daemon restarts.

---

## Decision

Bisync Hub establishes an **Atomic Secret Lifecycle & Process Supervision Architecture** centered on dedicated secret isolation (`rc-secrets.env`), atomic file persistence (`internal/config/secrets.go`), and cryptographic secret redaction (`internal/core/security/`):

### 1. Separation of Public Configuration and Sensitive Secrets
- **Public Environment (`bisync.env`)**: Contains non-sensitive runtime parameters (ports, log levels, schedules, telemetry intervals, cache paths). Safe for versioned templates and systemd environment imports.
- **Dedicated Secrets Store (`rc-secrets.env`)**: Houses strictly sensitive runtime secrets:
  - `RC_USER` and `RC_PASS`: HTTP basic authentication credentials for the Rclone Remote Control (RC) daemon.
  - `RCLONE_CONFIG_PASS`: Master encryption passphrase for decrypting `rclone.conf` at rest.
  - Sensitive external webhook tokens and dead-man alert URLs.
- **Strict POSIX File Permissions**: `rc-secrets.env` is created with strict `0600` permissions (read/write exclusively by the owning user), housed inside a directory enforced to `0700`.

### 2. Atomic Secret Mutation & Preservation
All programmatic updates to `rc-secrets.env` (e.g., updating daemon passphrases, rotating RC credentials) execute through `internal/config/secrets.go` (`UpdateSecret`, `RemoveSecret`):
- **Atomic Replace Pattern**: Writes output to a temporary file (`.rc-secrets.env.tmp.<pid>`), flushes buffers to disk, and executes an atomic POSIX `os.Rename`.
- **Comment & Key Preservation**: Key-value scanning preserves existing non-target secrets, comments, and structure.
- **Safe Escaping**: Secret values are sanitized with character escaping and enclosed in double quotes via `FormatSecretValue`.

### 3. Supervised RCD Process Initialization & Auto-Unlock
- On daemon boot, the initialization supervisor checks whether `rclone.conf` is encrypted.
- If encrypted, the daemon retrieves `RCLONE_CONFIG_PASS` from `rc-secrets.env` and exports it into the child execution environment of `rclone rcd`.
- **Unconfigured State Handling**: If `rclone.conf` is encrypted but `rc-secrets.env` lacks `RCLONE_CONFIG_PASS`, the daemon enters a restricted `LOCKED` configuration state. Scheduled sync jobs are paused, and the dashboard prompts the administrator to provide the daemon passphrase via the UI (`SettingsEncryptionTab.vue`).
- Upon submission, the backend validates the passphrase against `rclone.conf`, persists it atomically to `rc-secrets.env`, and restarts/signals `rclone rcd` without requiring manual host restarts.

### 4. Deep Defense-in-Depth Secret Redaction
- All log streams, API error payloads, audit events, and MCP tool responses pass through recursive redaction (`security.RedactSecrets`).
- Any key matching credential patterns (`PASS`, `SECRET`, `TOKEN`, `KEY`, `CREDENTIAL`, `AUTH`) is masked to prevent accidental telemetry leakage.

---

## Rationale

1. **Unattended Boot & Autonomous Resilience**: Dedicating `rc-secrets.env` with owner-only `0600` permissions allows systemd units to start and unlock `rclone rcd` after reboot without requiring manual user intervention.
2. **Crash-Safe Integrity**: Using atomic `.tmp.<pid>` + `os.Rename` guarantees that credential updates cannot corrupt existing secrets midway through disk I/O.
3. **Decoupled Configuration**: Keeping non-sensitive settings in `bisync.env` and credentials in `rc-secrets.env` prevents users from accidentally committing sensitive passphrases when sharing configurations.

---

## Consequences

### Positive
- Headless synchronization profiles execute reliably on boot without interactive TTY prompt lockups.
- `rclone.conf` remains encrypted at rest, protecting cloud provider refresh tokens and secrets against physical drive theft.
- Atomicity guarantees eliminate partial write corruption.
- Deep sanitization prevents sensitive credentials from leaking into telemetry, terminal output, or audit logs.

### Negative / Trade-offs
- Local root or users with access to the daemon user account can inspect `rc-secrets.env` on disk. Host-level OS security and filesystem isolation remain necessary.
- Changing `rclone.conf` passphrase requires synchronizing both the Rclone config file and `rc-secrets.env`.

---

## Compliance & Verification

- `internal/config/secrets_test.go` verifies atomic creation, in-place updates, key removals, and permission enforcement (`0600`).
- Daemon secret redaction is verified by `internal/core/security/redact_test.go`.
- Automated test command: `go test -count=1 ./internal/config/... ./internal/core/security/...`.

---

## Related Principles

- [Product Principle 1: Safety Before Automation](../PRODUCT_PRINCIPLES.md#1-safety-before-automation)
- [Engineering Principle 5: Atomic State Changes & Concurrency Control](../ENGINEERING_PRINCIPLES.md#5-atomic-state-changes--concurrency-control)
- [Security Principle 1: Principle of Least Privilege](../SECURITY_PRINCIPLES.md#1-principle-of-least-privilege)
- [Security Principle 2: Defense in Depth](../SECURITY_PRINCIPLES.md#2-defense-in-depth)

---

## Related ADRs

- [ADR-002: Rclone Remote Control API As Source Of Truth](ADR-002-Rclone-As-Source-Of-Truth.md)
- [ADR-005: Local-First Single Binary Deployment Model](ADR-005-Local-First-Architecture.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-013: Headless Remote OAuth2 Flow & Cloud Credential Orchestration](ADR-013-Headless-Remote-OAuth2-Flow-And-Cloud-Credential-Orchestration.md)

---

## Metadata

**Owner:** @maintainer

**Tags:** rclone, rcd, secrets, encryption, lifecycle, atomicity, security

