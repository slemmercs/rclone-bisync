# ADR-017: Virtual Remote Overlay Topology & Incompatibility Guards

**Status:** Accepted

**Date:** 2026-11-26

---

## Context

Rclone features powerful virtual overlay remotes (`crypt`, `hasher`, `alias`, `chunker`, `compress`) that transform, encrypt, or accelerate underlying cloud storage targets. In modern cloud synchronization workflows, operators frequently combine these layers—for example, wrapping an untrusted commercial cloud drive in client-side encryption (`crypt`) and caching cryptographic checksums in a local database (`hasher`) to accelerate change detection.

However, stacking virtual remotes introduces architectural pitfalls if topology order and backend compatibility are not strictly governed:

1. **Inverted Stacking Order**: Wrapping a base remote with `hasher` first and then `crypt` (`Base -> Hasher -> Crypt`) causes `hasher` to record plaintext checksums, while Bisync interacts with the outer `crypt` remote (ciphertext). Bisync is forced to calculate remote ciphertext hashes on the fly, completely defeating hasher acceleration.
2. **Double Encryption Hazards**: Wrapping an already encrypted remote with an additional `crypt` overlay leads to double encryption, compounding key management risk and rendering data unrecoverable if one key is lost.
3. **Composite Backend Incompatibilities**: Rclone composite backends (`union` and `combine`) aggregate multiple backend folders into a unified tree. Because write policies (e.g., `mfs` most free space, `ff` first found) can route writes to different underlying targets dynamically, bidirectional sync (`rclone bisync`) against `union` or `combine` remotes causes nondeterministic listings, false deletion triggers, and severe data corruption.

An architectural standard is required to enforce canonical overlay topologies and reject bisync-incompatible backend types.

---

## Decision

Bisync Hub establishes a **Deterministic Virtual Remote Topology & Incompatibility Guard Specification**:

### 1. Canonical Overlay Topology Pipeline
When chaining client-side encryption and hash acceleration, Bisync Hub establishes and enforces the **Base &rarr; Crypt &rarr; Hasher** canonical stacking pipeline:

```text
[ Physical Cloud Remote ]  (e.g., "gdrive:")
           │
           ▼
[ Crypt Overlay Remote  ]  (e.g., "gdrive_crypt:")
           │
           ▼
[ Hasher Overlay Remote ]  (e.g., "gdrive_crypt_hasher:")
           │
           ▼
[ Bisync Profile Target ]  (Operates directly on outermost Hasher)
```

- **Outer Hasher Placement**: The `hasher` layer must always reside on the outermost boundary of the encrypted branch. This ensures cached BoltDB checksums match the exact ciphertext stream transmitted over the network and evaluated during bisync change detection.
- **Persistent Cache Isolation**: Hasher databases are stored under `RCLONE_CACHE_DIR` (e.g., `~/.cache/rclone`), ensuring persistence across daemon reboots and fast checksum lookups.

### 2. Double-Encryption Prevention
The Remote Manager (`ModalCryptWrap.vue`, `internal/services/remotes.go`) inspects remote ancestry before provisioning:
- If a remote is already of type `crypt` or already possesses a registered `crypt_overlay`, attempting to wrap it with another crypt layer is strictly rejected (`hasExistingCryptOverlay`).

### 3. Bisync Incompatibility Guards (`union` & `combine`)
Bisync Hub introduces static backend classification via `isBisyncIncompatible(remote)`:
- Composite remotes (`union`, `combine`) are explicitly marked as **Bisync Incompatible**.
- **Wizard Guard**: In the Remote Provisioning Wizard (`WizardStepConfigure.vue`), the "Automatically provision linked sync profile" toggle is disabled with a prominent warning banner explaining that composite remotes cannot safely guarantee deterministic bidirectional synchronization.
- **Profile Creation Safeguard**: Profile creation endpoints (`internal/server/handlers_profiles.go`) reject profiles targeting `union` or `combine` remotes unless an explicit override flag is supplied.

---

## Rationale

1. **Deterministic Checksum Acceleration**: Placing `hasher` outside `crypt` ensures `rclone bisync` queries the local BoltDB cache directly when evaluating checksum matches on remote ciphertext. Inverted orders force full recalculation over the network.
2. **Elimination of Data Loss from Ambiguous Paths**: Composite backends (`union`) can report a file existing in one branch while deleting from another, confusing Rclone's change detection log into issuing spurious deletions. Guarding against composite targets prevents catastrophic sync regressions.
3. **Guardrails for Non-Expert Users**: Navigating virtual remote topologies is notoriously complex in Rclone CLI; guided wizard buttons (`Wrap with Crypt`, `Wrap with Hasher`) prevent misconfiguration by construction.

---

## Consequences

### Positive
- Guaranteed peak hash acceleration for encrypted cloud storage without redundant remote hash calculations.
- Impossible to accidentally create nested double-encryption configurations.
- Clear, immediate feedback in UI preventing users from attempting bidirectional sync on unsafe composite storage backends.

### Negative / Trade-offs
- Users wishing to pool multiple cloud providers into a single `union` must synchronize to each backing provider individually, rather than synchronizing directly to the `union`.
- Managing chained overlays requires tracking parent-child relationships in the UI adjacency tree (`ViewRemotes.vue`).

---

## Compliance & Verification

- `dashboard/frontend/src/types/remotes.ts` (`isBisyncIncompatible`, `isVirtualProvider`) and frontend components enforce wizard restrictions and topology ordering.
- Remote overlay tree mapping is verified in `dashboard/frontend/src/views/ViewRemotes.vue`.
- Verification command: `./scripts/check.sh fmt`.

---

## Related Principles

- [Product Principle 1: Safety Before Automation](../PRODUCT_PRINCIPLES.md#1-safety-before-automation)
- [Product Principle 4: Declarative & Observable State](../PRODUCT_PRINCIPLES.md#4-declarative--observable-state)
- [Security Principle 2: Defense in Depth](../SECURITY_PRINCIPLES.md#2-defense-in-depth)

---

## Related ADRs

- [ADR-002: Rclone Remote Control API As Source Of Truth](ADR-002-Rclone-As-Source-Of-Truth.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-009: Remote Hash Deduplication with Provider Safeguards and Baseline Resynchronization](ADR-009-Remote-Deduplication-With-Provider-Safeguards.md)
- [ADR-013: Headless Remote OAuth2 Flow & Cloud Credential Orchestration](ADR-013-Headless-Remote-OAuth2-Flow-And-Cloud-Credential-Orchestration.md)

---

## Metadata

**Owner:** @maintainer

**Tags:** remotes, crypt, hasher, virtual, overlay, topology, union, combine, safety

