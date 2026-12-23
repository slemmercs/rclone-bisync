# Implementation Plan: Wave 3 — Guarded Trash Cleanup & Encrypted Backup/Restore

## Proposed Changes

Implemented on branch `feat/wave-3-ux-portability-modes` (branched from `feat/wave-2-core-ux-safety` @ `8d4f90d`):

1. **`#102` (Part B) — Guarded Empty Trash Controls (`POST /api/remotes/{name}/cleanup`)** [DONE `ccd4da5`]
   - Kept per owner decision (2026-12-23).
2. **`#142` — Dual-Context Mental Model** [DEFERRED]
   - Deferred per `#issuecomment-7989866767` (revisit only if `#135` introduces a second engine mode).
3. **`#135` — One-Way Sync & Cloud-to-Cloud Modes** [DEFERRED]
   - Deferred per `#issuecomment-7989867105` (post-`#137`, start with `one_way_copy`).
4. **`#145` — Simplified Encrypted Backup/Restore** [DONE `e9a4769`]
   - Single-file `BHUB1` encrypted archive (`tar.gz` + SHA-256 manifest, `Argon2id` + `AES-256-GCM`) covering `profiles.json`, `bisync.env`, `rc-secrets.env`, and `audit.db`.
   - Security review fixes from `#issuecomment-7691168514`: manifest strictly inside ciphertext, canonical header as GCM AAD, >= 12-char passphrase, strict tar allowlist, `0600` pre-restore safety snapshot, atomic `.tmp.<pid>` + `os.Rename`, CLI reads passphrase from `--passphrase-file` / env / stdin only.
   - HTTP API `POST /api/backup/export` & `POST /api/backup/restore` + `SettingsBackupTab.vue` under Global Fleet Settings.

## Verification Plan

- Task 1 (`#102` Part B): Passed (`ccd4da5`).
- Task 2 (`#145`): Passed (`e9a4769`).
- Final Wave 3 verification: `cd dashboard/frontend && npm run build && npm test && ./scripts/check.sh`
