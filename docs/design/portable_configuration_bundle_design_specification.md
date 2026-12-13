# Design Specification: Portable Configuration Bundle & Host Migration

| Metadata | Details |
|---|---|
| **Status** | `Draft` (Planned v1.1.0) |
| **Domain** | Configuration, Portability & Disaster Recovery |
| **Governing ADRs** | [ADR-002: Rclone Remote Control API As Source Of Truth](../architecture/adr/ADR-002-Rclone-As-Source-Of-Truth.md), [ADR-005: Local-First Single Binary Deployment Model](../architecture/adr/ADR-005-Local-First-Architecture.md), [ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle](../architecture/adr/ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md), [ADR-016: Configuration Snapshots & One-Click Rollback](../architecture/adr/ADR-016-Configuration-Snapshots-And-One-Click-Rollback.md) |
| **Core Principles** | [Product Principles](../architecture/PRODUCT_PRINCIPLES.md), [Architecture Principles](../architecture/ARCHITECTURE_PRINCIPLES.md), [Security Principles](../architecture/SECURITY_PRINCIPLES.md), [Engineering Principles](../architecture/ENGINEERING_PRINCIPLES.md) |

---

## 1. Executive Summary & Purpose

Bisync Hub orchestrates bidirectional cloud synchronization using a multi-artifact persistence model distributed across distinct filesystem directories and Rclone daemon memory:

1. **`bisync.env`**: Non-sensitive runtime parameters (global defaults, ports, schedules, polling intervals, telemetry thresholds, and feature flags).
2. **`rc-secrets.env`**: High-sensitivity credentials (`RC_USER`, `RC_PASS`, `RCLONE_CONFIG_PASS`, webhook secrets, dead-man alert URLs) secured with `0600` permissions.
3. **`profiles.json`**: Synchronization profile definitions, local-to-remote pairings, cron schedules, 3-tier operational flags, and exclude/filter rules.
4. **`profiles_history.json`**: Forward-rollback historical version snapshots for all sync profiles.
5. **Rclone Remote Configurations**: Cloud provider definitions, OAuth tokens, and crypt keys persisted inside upstream `rclone.conf` and managed over Rclone RC (`/config/*`).
6. **`audit.db`** *(optional)*: Cryptographically chained append-only SQLite audit ledger.

Prior to v1.1, migrating a Bisync Hub installation to a new machine, switching from bare-metal systemd to containerized Docker stacks (`#99`), or backing up an entire fleet setup required manual multi-path copying and error-prone secret handling.

The **Portable Configuration Bundle** system introduces a unified, tamper-evident archive format (`.bhub`), dual security export modes (Sanitized Blueprint vs. Encrypted Disaster Recovery), and a 4-stage transactional import engine with pre-flight dry-run path remapping.

---

## 2. Multi-Artifact Inventory & Packaging Scope

```
┌────────────────────────────────────────────────────────────────────────┐
│                   Bisync Hub Host Persistence Topology                 │
├───────────────────────────────────┬────────────────────────────────────┤
│ Artifact Location                 │ Content & Classification           │
├───────────────────────────────────┼────────────────────────────────────┤
│ ~/rclone-bisync/bisync.env        │ Global settings & operational defaults (Public) │
│ ~/rclone-bisync/rc-secrets.env    │ Daemon passwords & webhook URLs (Restricted 0600)│
│ ~/rclone-bisync/profiles.json     │ Sync profiles & filter rules (Config)  │
│ ~/rclone-bisync/profiles_history.json │ Profile snapshot version lineage (History) │
│ ~/.config/rclone/rclone.conf      │ Cloud remotes & OAuth tokens (Upstream RC Source)│
│ ~/rclone-bisync/audit.db          │ Cryptographic audit records (Ledger, Opt-in) │
└───────────────────────────────────┴────────────────────────────────────┘
                                    │
                  ┌─────────────────┴─────────────────┐
                  ▼                                   ▼
        [Sanitized Blueprint]               [Encrypted Full Backup]
       - Secrets redacted                  - Argon2id + AES-256-GCM
       - Shareable topology                - Complete credentials & tokens
       - Re-auth on target                 - Full disaster recovery
```

---

## 3. Dual Security Export Modes

### Mode A: Sanitized Portable Blueprint (`mode=sanitized`)
- **Use Case**: Exporting configuration templates, sharing homelab setups, committing profile topologies to git, or migrating to a new machine where OAuth tokens will be freshly granted.
- **Redaction Policy**:
  - Global settings (`bisync.env`) and profiles (`profiles.json`) are exported intact.
  - All secret keys in `rc-secrets.env` (`RC_PASS`, `RCLONE_CONFIG_PASS`, `WEBHOOK_URL`, `WATCHDOG_PING_URL`) are redacted using `security.RedactSecrets`.
  - Remote definitions retrieved via RC `POST /config/dump` are filtered: sensitive credential fields (`client_secret`, `token`, `password`, `key`) are stripped.
- **Import Behavior**: The target host imports profile pairings and filter rules; imported remotes lacking tokens enter `AUTHORIZATION_REQUIRED` state and prompt the operator through the standard in-app OAuth Connection Manager.

### Mode B: Encrypted Disaster-Recovery Bundle (`mode=encrypted`)
- **Use Case**: Complete host backup, machine replacement, or moving an existing fleet to Docker/Podman without re-authorizing cloud providers.
- **Encryption Architecture**:
  - Requires a mandatory user-supplied passphrase (enforcing $\ge 12$ characters with complexity checks).
  - **Key Derivation Function (KDF)**: `Argon2id` ($t=3\text{ passes}, m=64\text{ MiB}, p=4\text{ threads}$), generating a 256-bit symmetric key from the passphrase and a cryptographically random 16-byte salt (`crypto/rand`).
  - **Authenticated Encryption**: `AES-256-GCM` with a unique 12-byte standard nonce. The ciphertext includes an authenticated authentication tag verifying bundle payload integrity.
  - Zero plaintext credential leakage to disk or temporary unencrypted staging files.


---

## 4. Bundle Envelope & Wire Format (`.bhub`)

A `.bhub` bundle is a structured JSON envelope containing metadata, cryptographic checksum manifests, KDF parameters, and payload sections:

```json
{
  "$schema": "https://rclone-bisync.io/schemas/bundle/v1.json",
  "format_version": "1.0.0",
  "generator": {
    "app": "bisync-hub",
    "version": "v1.1.0",
    "go_version": "go1.24.0",
    "platform": "linux/amd64"
  },
  "exported_at": "2026-12-13T18:30:00Z",
  "mode": "encrypted",
  "description": "Production Homelab Sync Fleet Backup",
  "manifest": {
    "bisync_env_sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    "profiles_sha256": "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb",
    "profiles_history_sha256": "4e1243bd22c66e76c2ba9eddc1f91394e57f9f83",
    "remotes_sha256": "8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
    "secrets_sha256": "0000000000000000000000000000000000000000000000000000000000000000"
  },
  "kdf": {
    "algorithm": "argon2id",
    "salt": "u8F3kxJ2...==",
    "time_cost": 3,
    "memory_cost_kb": 65536,
    "parallelism": 4
  },
  "cipher": {
    "algorithm": "aes-256-gcm",
    "nonce": "kM98v3x1...=="
  },
  "payload": "base64-encoded-aes-gcm-ciphertext..."
}
```

When `mode=sanitized`, the `kdf` and `cipher` fields are omitted, and `payload` contains the decoded plaintext JSON object directly.

---

## 5. 4-Stage Transactional Import Pipeline

To prevent partial configuration corruption, inconsistent remote mappings, or runtime desynchronization, the import process enforces a strict 4-stage transactional pipeline:

```
+-----------------------------------------------------------------------------------+
| STAGE 1: Integrity & Decryption Gate                                              |
|                                                                                   |
|  [Upload .bhub] --> [Validate Schema & Format Version]                             |
|                           ├── (If Encrypted) Derive Key & Decrypt AES-256-GCM     |
|                           └── Validate SHA-256 Checksums Against Manifest         |
+-----------------------------------------------------------------------------------+
                                          │
                                          ▼
+-----------------------------------------------------------------------------------+
| STAGE 2: Dry-Run Conflict Analysis & Base Path Remapping                          |
|                                                                                   |
|  [Inspect Content] --> [Compute Diff vs Current Host State]                       |
|                             ├── Remote Name Collisions (Skip / Overwrite / Rename) |
|                             ├── Profile ID Collisions                              |
|                             └── Detect Host Directory Mismatches                  |
|                                  (e.g., /home/alice/... -> /home/bob/...)         |
|  [Render Interactive Remapping Matrix in UI / CLI Prompt]                         |
+-----------------------------------------------------------------------------------+
                                          │ (User Approval + Confirmation Token)
                                          ▼
+-----------------------------------------------------------------------------------+
| STAGE 3: Pre-Import Safety Snapshot Barrier                                       |
|                                                                                   |
|  [Acquire File Lock] --> [Create Automatic Rollback Snapshot]                     |
|                               └── $BASE_DIR/backups/pre-import-<timestamp>.bhub   |
+-----------------------------------------------------------------------------------+
                                          │
                                          ▼
+-----------------------------------------------------------------------------------+
| STAGE 4: Atomic Commit & RC Remote Synchronization                                |
|                                                                                   |
|  [Write Files via .tmp.<pid> + os.Rename]                                         |
|        ├── bisync.env                                                             |
|        ├── rc-secrets.env (mode 0600)                                             |
|        ├── profiles.json                                                          |
|        └── profiles_history.json                                                  |
|  [Replay Remotes to Rclone Daemon via RC /config/create & /config/update]         |
|  [Log CONFIG_BUNDLE_IMPORTED to Immutable Audit Ledger]                           |
|  [Release Lock & Refresh In-Memory Stores]                                        |
+-----------------------------------------------------------------------------------+
```

### Base Path Remapping
When migrating across different host usernames or moving into a containerized path environment (e.g., source host `/home/alice/data` $\rightarrow$ destination host `/home/bob/data` or `/data`), the import preview calculates path root deltas and provides bulk remapping rules. Operators can define prefix substitutions:
$$\text{Source Prefix: } \texttt{/home/alice/} \quad \longrightarrow \quad \text{Destination Prefix: } \texttt{/home/bob/}$$

---

## 6. Go Data Contracts (`internal/models/portability.go`)

```go
package models

import "time"

// BundleMode defines whether the export contains sanitized or encrypted payload data.
type BundleMode string

const (
	BundleModeSanitized BundleMode = "sanitized"
	BundleModeEncrypted BundleMode = "encrypted"
)

// ExportBundleRequest configures configuration bundle generation.
type ExportBundleRequest struct {
	Mode         BundleMode `json:"mode"`
	Passphrase   string     `json:"passphrase,omitempty"`
	Description  string     `json:"description,omitempty"`
	IncludeAudit bool       `json:"include_audit,omitempty"`
}

// ConfigBundleEnvelope is the top-level portable container format.
type ConfigBundleEnvelope struct {
	SchemaVersion string            `json:"schema_version"`
	HubVersion    string            `json:"hub_version"`
	ExportedAt    time.Time         `json:"exported_at"`
	Mode          BundleMode        `json:"mode"`
	Description   string            `json:"description,omitempty"`
	Manifest      map[string]string `json:"manifest"`
	KDF           *KDFParameters    `json:"kdf,omitempty"`
	Cipher        *CipherParameters `json:"cipher,omitempty"`
	Payload       any               `json:"payload"`
}

// KDFParameters documents key derivation parameters used for encryption.
type KDFParameters struct {
	Algorithm    string `json:"algorithm"`
	SaltBase64   string `json:"salt"`
	TimeCost     uint32 `json:"time_cost"`
	MemoryCostKB uint32 `json:"memory_cost_kb"`
	Parallelism  uint8  `json:"parallelism"`
}

// CipherParameters documents symmetric encryption parameters.
type CipherParameters struct {
	Algorithm   string `json:"algorithm"`
	NonceBase64 string `json:"nonce"`
}

// ConfigBundlePayload houses the unpacked plaintext configuration elements.
type ConfigBundlePayload struct {
	BisyncEnv       map[string]string           `json:"bisync_env"`
	RCSecrets       map[string]string           `json:"rc_secrets,omitempty"`
	Profiles        []Profile                   `json:"profiles"`
	ProfilesHistory map[string][]ProfileVersion `json:"profiles_history,omitempty"`
	Remotes         map[string]map[string]any   `json:"remotes"`
}

// ImportPreviewRequest submits an uploaded bundle for dry-run analysis.
type ImportPreviewRequest struct {
	BundleJSON string `json:"bundle_json"`
	Passphrase string `json:"passphrase,omitempty"`
}

// ImportPreviewResponse details diffs, collisions, and path remapping requirements.
type ImportPreviewResponse struct {
	Status            string            `json:"status"`
	Mode              BundleMode        `json:"mode"`
	ExportedAt        time.Time         `json:"exported_at"`
	GeneratorVersion  string            `json:"generator_version"`
	ProfileDiffs      []any             `json:"profile_diffs"`
	RemoteDiffs       []any             `json:"remote_diffs"`
	DetectedPaths     []string          `json:"detected_paths"`
	SuggestedRemap    map[string]string `json:"suggested_remap"`
	RequiresPassword  bool              `json:"requires_password"`
	ConfirmationToken string            `json:"confirmation_token"`
}

// ImportExecuteRequest triggers the atomic commit of the approved bundle.
type ImportExecuteRequest struct {
	ConfirmationToken string            `json:"confirmation_token"`
	PathRemappings    map[string]string `json:"path_remappings,omitempty"`
	RemoteConflict    string            `json:"remote_conflict"`
}
```


---

## 7. Operator Interfaces

### 7.1 REST API Endpoints
- `POST /api/config/export`: Generates and streams the `.bhub` bundle file with `Content-Disposition: attachment; filename="bisync-hub-backup-<timestamp>.bhub"`.
- `POST /api/config/import/preview`: Accepts bundle payload, decrypts if required, computes conflict diffs and path prefix shifts, and generates a time-limited confirmation token.
- `POST /api/config/import/execute`: Atomically applies the previewed bundle with operator-specified path remappings and conflict actions.

### 7.2 CLI Commands
```bash
# Export sanitized blueprint for sharing
rclone-bisync config export --output blueprint.bhub --mode sanitized

# Export full encrypted disaster recovery backup
rclone-bisync config export --output full-backup.bhub --mode encrypted

# Inspect bundle without modifying host
rclone-bisync config import --input full-backup.bhub --dry-run

# Import with path remapping from another machine
rclone-bisync config import --input full-backup.bhub \
  --remap-path "/home/alice/=/home/bob/" \
  --remote-conflict overwrite
```

### 7.3 Cockpit UI (`SettingsPortabilityTab.vue`)
Integrated directly into the Cockpit **Settings** view as a dedicated **Portability & Backup** tab:
1. **Export Section**: Radio selector between *Sanitized Blueprint* (badge: `Safe to Share`) and *Encrypted Backup* (badge: `Passphrase Protected`). Password confirmation field with strength indicator and direct `.bhub` download trigger.
2. **Import Wizard Modal**:
   - *Step 1 (Upload)*: Drag-and-drop `.bhub` file zone with inline passphrase prompt for encrypted archives.
   - *Step 2 (Review & Remap)*: Interactive diff matrix listing new/modified profiles, detected path root discrepancies with inline path substitution fields, and remote conflict selectors.
   - *Step 3 (Commit)*: Pre-import backup creation confirmation, progress indicator, and automatic UI state refresh upon completion.

---

## 8. Verification & Test Plan

1. **Unit Testing (`internal/services/portability_test.go`)**:
   - Verification of Argon2id key derivation and AES-256-GCM encryption/decryption roundtrips.
   - Verification of secret sanitization: assert that `mode=sanitized` leaks zero `RC_PASS`, `client_secret`, or OAuth token bytes.
   - Integrity checks: assert that modified bytes in `.bhub` payload trigger HMAC/GCM authentication failures.
2. **Import Integration Testing**:
   - Test base path remapping substitutions across nested profile filter rules and root paths.
   - Test rollback safety: assert that pre-import snapshot is created in `$BASE_DIR/backups/` before any file write.
   - Test Rclone RC configuration replay: assert that imported remotes are registered via mocked `/config/create`.
3. **Quality Gates**:
   - Verification via `./scripts/check.sh all` ensuring zero lint, LOC ceiling, or contract regressions.

