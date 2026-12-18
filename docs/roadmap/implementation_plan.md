# Implementation Plan: Upstream Rclone N-2 Matrix & Real-RCD Classifier Resilience Suite (Tier 4 Sandbox)

## Proposed Changes

Implement an upstream Rclone N-2 version matrix (`v1.68` / latest, `v1.67`, `v1.66`), an offline golden log fixture suite, classifier rule precedence and tail preservation hardening, and live real-RCD candidate discovery integration tests.

### Affected Components & Packages

- `internal/core/classifier/classifier.go`:
  - Reorder `classificationRules` to ensure specific root causes (`CategoryNoListings`, `CategoryStaleLock`) take precedence over generic `CategoryResyncRequired`.
  - Fix buffer length management in `ClassifyErrorWithReason`: when error traces exceed `maxScanLen`, preserve the tail where fatal abort lines reside (`trimmed[len(trimmed)-maxScanLen:]`).
  - Expand `CategoryStaleLock` regex to match `prior (bisync )?lock file found`.
- `internal/core/classifier/testdata/`:
  - Assemble offline golden log fixtures for N-2 versions (`v1.66`, `v1.67`, `v1.68`) covering both text and JSON `--use-json-log` formats for failure modes (`too_many_deletes`, `checkaccess_canary`, `stale_lock`, `no_listings`, `resync_required`, `conflict`, `rate_limit`, `permission_denied`, `network_timeout`, `disk_full`).
- `internal/core/classifier/classifier_test.go`:
  - Table-driven test `TestClassifyError_GoldenLogMatrix` reading all fixture files in `testdata/`.
  - Precedence test `TestClassifyError_RulePrecedence` verifying that specific error phrases take precedence over `--resync`.
  - Tail preservation test `TestClassifyError_LargeTraceTailPreservation` ensuring fatal errors placed after 4KB of preamble are accurately classified.
- `tests/integration/rclone_sandbox_test.go`:
  - Enhance `startRcloneSandbox` with optional daemon log file capture (`--log-file`, `--log-level INFO`).
  - Implement `TestRcloneSandbox_CandidateDiscovery_TooManyDeletes`: real live trip of safety delete threshold (>0% deletion), asserting `classifier.ClassifyError` returns `TOO_MANY_DELETES` and `review.DiscoverCandidates` extracts the deleted file paths from the real daemon log.
  - Implement `TestRcloneSandbox_CheckAccess_CanaryFailure`: test canary failure detection on real Rclone when `RCLONE_TEST` is deleted.
  - Implement `TestRcloneSandbox_ParameterAcceptance`: verify RPC parameters (`resync`, `dryRun`, `checkAccess`) are accepted without argument errors.
- `.github/workflows/ci.yml`:
  - In `test` job, install `rclone` so Tier 4 tests execute on every PR and commit rather than being skipped.
- `.github/workflows/nightly-quality.yml`:
  - Add `rclone-matrix` job running nightly with strategy matrix `["v1.66.1", "v1.67.0", "v1.68.2"]` downloading official binaries and running `go test -count=1 -v ./tests/integration/...`.

### Technical Strategy & Data Flow

1. **Classifier Precedence & Tail Preservation**:
   - In `rclone bisync`, almost all fatal abort messages append `Must run --resync to recover.`. If `RESYNC_REQUIRED` is evaluated before `NO_LISTINGS` or `STALE_LOCK`, the specific root cause is lost. Reordering rules guarantees root causes are identified.
   - Real stderr traces can dump dozens of file deletions before logging `ERROR : too many deletes (>0%, 1 of 5)`. Capping from the tail ensures regex matchers always see the fatal error.
2. **Offline Fixtures**:
   - Golden log files stored under `internal/core/classifier/testdata/` run as standard unit tests with zero network or external toolchain dependencies.
3. **Tier 4 Real-RCD Sandbox**:
   - Ephemeral `rclone rcd --rc-no-auth --config /dev/null --cache-dir <dir>` bound to `127.0.0.1:0`.
   - Real bisync operations trigger real upstream log outputs, feeding directly into `review.DiscoverCandidates`.

### Safety & Error Handling

- All integration tests use `t.TempDir()` and null config `/dev/null`, preventing any modification to user config or cloud remotes.
- Ephemeral RCD daemon processes are killed in `t.Cleanup()`.
- Standard Go test timeouts and context timeouts prevent hung tests.

## Verification Plan

- `go test -count=1 -v ./internal/core/classifier/...`
- `go test -count=1 -v ./tests/integration/...`
- `./scripts/check.sh all`


