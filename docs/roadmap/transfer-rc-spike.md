# Transfer Engine RC Spike (Phase 0 — `#137`)

> **Pinned Rclone Version Verified:** `rclone v1.76.1` (`linux/amd64`, Go `go1.27.5`, matching `deploy/docker/Dockerfile` `ARG RCLONE_VERSION=v1.76.1` and `.github/workflows/nightly-quality.yml` matrix).
> **Verification Date:** 2026-12-23
> **Method:** Live spike against ephemeral `rclone rcd --rc-addr 127.0.0.1:55799 --rc-no-auth --rc-serve=false` using isolated temp directories.

## Key Findings (Design Constraints for Phase 1A / 1B)

1. **Always persist `executeId` for restart reconciliation.**
   Every async start response, `job/status`, and `job/list` includes `"executeId": "<uuid>"`. When `rclone rcd` restarts, `executeId` changes and `jobid` resets to `1`. Comparing both `executeId` and `jobid` prevents confusing a pre-restart job with a new post-restart job of the same numeric ID.
2. **Explicit `_group` isolates `core/stats`.**
   - Passing `"_group": "transfer/<job_id>"` routes all stats for that job into that group; querying `core/stats` with `"group": "job/<jobid>"` returns zeroes.
   - Omitting `_group` causes rclone to default to `"group": "job/<jobid>"`.
   - Querying `core/stats` for an unknown group returns `200 OK` with zeroed fields.
   - **Decision:** Always pass explicit `"_group": "transfer/<id>"`.
3. **`_config: {"DryRun": true}` works on `sync/copy`, `sync/sync`, and `sync/move`.**
   - On `sync/sync`, `core/stats` accurately reports `deletes`, `transfers`, `totalTransfers`, `bytes`, `totalBytes`, and `checks` without mutating source or destination.
   - **Edge case on `sync/move`:** Same-filesystem local-to-local moves into a non-existent `dst` can trigger rclone's `DirMove` fast path, leaving `bytes: 0` and `transfers: 0` in `core/stats`. Phase 1B must inspect `renames`/`serverSideMoves` and include a source-listing fallback when needed.
4. **`job/stop` is idempotent on already-finished jobs.**
   - Finished job → `200 {}`.
   - Unknown `jobid` on `job/status` or `job/stop` → `500 {"error": "job not found", ...}`.
5. **Single-file ops (`operations/copyfile`, `operations/movefile`) accept `_async` and `_group`.**
   - Same `{executeId, jobid}` response envelope and `core/stats` shape (with `renames`/`serverSideMoves` on same-fs `movefile`).
6. **Current codebase baseline.**
   - `internal/core/client/fs_ops.go` runs `CopyFile` (30s) and `CopyDir` (120s) synchronously with no `_async` or `_group`. Keep those intact until Phase 1A/2 wires `internal/transfer/`.

---

## Verified Request & Response Shapes (`rclone v1.76.1`)

### 1. `POST /sync/copy` (`_async: true`, `_group`, `_config.DryRun: true`)

Request:
```json
{
  "srcFs": "/tmp/rc-spike/src",
  "dstFs": "/tmp/rc-spike/dst",
  "_async": true,
  "_group": "transfer/dry-copy-1",
  "_config": { "DryRun": true }
}
```
Start (`200 OK`): `{"executeId": "5e6218ea-72a5-4860-88a7-d8e3e0b460f7", "jobid": 2}`

`POST /job/status` (`{"jobid": 2}`) (`200 OK`):
```json
{
  "duration": 0.002921425,
  "endTime": "2026-12-23T14:41:44.300108239+01:00",
  "error": "",
  "executeId": "5e6218ea-72a5-4860-88a7-d8e3e0b460f7",
  "finished": true,
  "group": "transfer/dry-copy-1",
  "id": 2,
  "output": {},
  "startTime": "2026-12-23T14:41:44.29718682+01:00",
  "success": true
}
```
`POST /core/stats` (`{"group": "transfer/dry-copy-1"}`) (`200 OK`):
```json
{
  "bytes": 1800, "totalBytes": 1800,
  "transfers": 2, "totalTransfers": 2,
  "checks": 0, "totalChecks": 0,
  "deletes": 0, "deletedDirs": 0, "listed": 3,
  "errors": 0, "fatalError": false, "retryError": false,
  "eta": null, "speed": 0,
  "renames": 0, "serverSideCopies": 0, "serverSideMoves": 0
}
```
(`group: "job/2"` returned all zeroes.)

### 2. `POST /sync/copy` (`_async: true`, no `_group`)
- Start returned `jobid: 7`; `job/status` reported `"group": "job/7"`.

### 3. `POST /sync/sync` (`_async: true`, `_group`, `_config.DryRun: true`)
Destination contained `stale.txt`.
- `core/stats` (`{"group": "transfer/dry-sync-1"}`): `bytes: 1800, totalBytes: 1800, transfers: 2, totalTransfers: 2, checks: 1, totalChecks: 1, deletes: 1, deletedDirs: 0, listed: 3`.
- Confirmed `stale.txt` remained on disk (`true`).

### 4. `POST /sync/move` (`_async: true`, `_group`, `_config.DryRun: true`)
Source contained `a.txt`, `b.txt`; destination directory did not yet exist on the same local filesystem.
- `job/status`: `finished: true, success: true, group: "transfer/dry-move-1"`.
- `core/stats`: all counters `0` (`DirMove` dry-run fast path).
- Confirmed `src/a.txt` remained on disk (`true`).

### 5. `POST /operations/copyfile` (`_async: true`, `_group`)
Request: `{"srcFs": "...", "srcRemote": "a.txt", "dstFs": "...", "dstRemote": "a_copy.txt", "_async": true, "_group": "transfer/copyfile-1"}`
- `job/status`: `finished: true, success: true, group: "transfer/copyfile-1", id: 18`.
- `core/stats`: `bytes: 1200, totalBytes: 1200, transfers: 1, totalTransfers: 1`.

### 6. `POST /operations/movefile` (`_async: true`, `_group`)
Request: `{"srcFs": "...", "srcRemote": "m.txt", "dstFs": "...", "dstRemote": "m_moved.txt", "_async": true, "_group": "transfer/movefile-1"}`
- `job/status`: `finished: true, success: true, group: "transfer/movefile-1", id: 21`.
- `core/stats`: `bytes: 8, totalBytes: 8, transfers: 1, totalTransfers: 1, renames: 1, serverSideMoves: 1, serverSideMoveBytes: 8`.

### 7. `POST /job/list`
Request: `{}`
Response (`200 OK`):
```json
{
  "executeId": "5e6218ea-72a5-4860-88a7-d8e3e0b460f7",
  "finishedIds": [1, 2, 3, ...],
  "jobids": [1, 2, 3, 24, ...],
  "runningIds": [24]
}
```

### 8. Error & Edge-Case Shapes

| Call | HTTP Status | Response Body |
|---|---|---|
| `POST /job/status` `{"jobid": 999999}` | `500` | `{"error": "job not found", "input": {"jobid": 999999}, "path": "job/status", "status": 500}` |
| `POST /job/stop` `{"jobid": 1}` (already finished) | `200` | `{}` |
| `POST /job/stop` `{"jobid": 999999}` | `500` | `{"error": "job not found", "input": {"jobid": 999999}, "path": "job/stop", "status": 500}` |
| `POST /core/stats` `{"group": "transfer/does-not-exist"}` | `200` | All-zero stats object (`bytes: 0, transfers: 0, ...`) |

---

## Stop Consistency Guarantees (to Surface in UI & Docs)

| Operation | On `job/stop` |
|---|---|
| `copy` / `copyfile` | Destination may contain a subset of newly copied objects; source is never modified. |
| `move` / `movefile` | Objects already transferred to destination have been removed from source; remaining objects stay at source. |
| `sync` | Partial subset of copies/overwrites/deletes may have been applied to destination; source is never modified. |

## Recommended Retention & Defaults

- **Deferral timeout (`TRANSFER_DEFERRAL_TIMEOUT`):** `24h` (`waiting_for_sync` → `failed` with reason `blocked_by_sync`; fails fast if blocking profile leaves `RUNNING` for `REVIEW_REQUIRED`, `REQUIRES_RESYNC`, or `FAULT`).
- **Confirmation tokens (dry-run barrier):** SHA-256 digest of `{operation, srcFs, dstFs, excludeRules, previewCounts}`; TTL `15m`; single-use on execution.
- **Job history retention:** Terminal records in `transfers.db` kept for `30d` (configurable), pruning oldest first.

- `core/stats` with `{"group": "job/7"}` returned `bytes: 1800, totalBytes: 1800, transfers: 2, totalTransfers: 2`.
