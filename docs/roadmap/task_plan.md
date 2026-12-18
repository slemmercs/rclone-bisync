# Task Plan: Upstream Rclone N-2 Matrix & Real-RCD Classifier Resilience Suite (Tier 4 Sandbox)

## Goal
Implement an upstream Rclone N-2 version matrix (`v1.68`, `v1.67`, `v1.66`), offline golden log fixture suite, classifier rule precedence and tail preservation hardening, and real-RCD live candidate discovery integration tests to fulfill Issue #143.

## Tasks

- [x] Task 1: Classifier Precedence & Tail Preservation Hardening
  - **Scope**: `internal/core/classifier/classifier.go`, `internal/core/classifier/classifier_test.go`
  - **Verification**: `go test -count=1 -v ./internal/core/classifier/...`

- [x] Task 2: Assemble Golden Log Matrix Fixture Library for N-2 Versions & Unit Test Suite
  - **Scope**: `internal/core/classifier/testdata/` (`v1.66/`, `v1.67/`, `v1.68/`), `internal/core/classifier/classifier_test.go`
  - **Verification**: `go test -count=1 -v ./internal/core/classifier -run TestClassifyError_GoldenLogMatrix`

- [x] Task 3: Real-RCD Integration Sandbox Expansion with Live Candidate Discovery & Canary Trips
  - **Scope**: `tests/integration/rclone_sandbox_test.go`
  - **Verification**: `go test -count=1 -v ./tests/integration/...`

- [x] Task 4: CI & Nightly Rclone Matrix Integration
  - **Scope**: `.github/workflows/ci.yml`, `.github/workflows/nightly-quality.yml`
  - **Verification**: `git diff .github/workflows/ && go test -count=1 ./tests/integration/...`

- [x] Task 5: Full Quality Gate Verification & Documentation Closeout
  - **Scope**: `docs/roadmap/task_plan.md`, pre-flight validation
  - **Verification**: `./scripts/check.sh all`

## Status Updates

- 2026-12-18: Initialized plan from implementation_plan.md conforming to N-2 scope (`v1.68`, `v1.67`, `v1.66`).
- 2026-12-18: Completed Task 1 (Classifier Precedence & Tail Preservation Hardening). Reordered `classificationRules` in `internal/core/classifier/classifier.go` to ensure specific root causes (`CategoryStaleLock`, `CategoryNoListings`) take precedence over generic `CategoryResyncRequired`. Preserved tail of error messages up to 8192 bytes for large multiline traces. Added test cases in `internal/core/classifier/classifier_test.go`. Verified via `go test -count=1 -v ./internal/core/classifier/...`.
- 2026-12-18: Completed Task 2 (Assemble Golden Log Matrix Fixture Library for N-2 Versions & Unit Test Suite). Created 37 golden log fixtures under `internal/core/classifier/testdata/` across v1.66, v1.67, and v1.68 covering both standard text format and JSON (`--use-json-log`) formats. Implemented table-driven `TestClassifyError_GoldenLogMatrix` dynamically testing all fixtures across versions and categories. Verified via `go test -count=1 -v ./internal/core/classifier -run TestClassifyError_GoldenLogMatrix`.
- 2026-12-18: Completed Task 3 (Real-RCD Integration Sandbox Expansion with Live Candidate Discovery & Canary Trips). Enhanced `startRcloneSandboxWithLog` to capture real daemon logs via `--log-file` and `--log-level INFO`. Added live tests verifying `TOO_MANY_DELETES` circuit breaker tripping with candidate extraction through `review.DiscoverCandidates`, `CHECK_ACCESS_FAILED` canary failure detection when `RCLONE_TEST` is missing, and full RPC parameter acceptance (`resync`, `dryRun`, `checkAccess`). Verified via `go test -count=1 -v ./tests/integration/...`.
- 2026-12-18: Completed Task 4 (CI & Nightly Rclone Matrix Integration). Added Rclone installation to `ci.yml` and `nightly-quality.yml` unit test steps so Tier 4 integration sandbox runs on PRs and nightly builds. Added `rclone-matrix` job to `nightly-quality.yml` testing against official upstream binaries across N-2 versions (`v1.66.0`, `v1.67.0`, `v1.68.2`).
- 2026-12-18: Completed Task 5 (Full Quality Gate Verification & Documentation Closeout). Ran full test suite and quality gates via `./scripts/check.sh all` (all 8 stages passing). All tasks complete.



