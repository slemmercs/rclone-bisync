# Implementation Plan: Batch A — Core, Config & CLI Hardening (#160, #171)

## Proposed Changes

Batch A resolves all 20 verified bugs across `internal/core/security`, `internal/core/state`, `internal/core/logger`, `internal/core/notifier`, `internal/config`, `internal/core/client`, `internal/core/compiler`, and `main.go` (Issues #160 and #171), establishing race-free, leak-free, secret-safe primitives for all upper layers.

### Affected Components & Packages

- `internal/core/state`:
  - Fix `SetRateLimitBackoff` to write real timestamps (`time.Now().Unix()`) and PID.
  - Fix `IsRateLimitActive` to check and expire TTL, automatically unlinking stale backoff files.
  - Harden `WriteJSONAtomic` using `os.CreateTemp` to eliminate same-PID concurrent file collision.
  - Harden `ReadJSONFile` with `io.LimitReader` (16 MiB max).
- `internal/core/security`:
  - Harden `RedactSecrets` to inspect key names before inspecting slice/nested types, preventing `[]byte`/`[]string` bypass.
  - Format non-string map keys via `fmt.Sprint(k.Interface())` rather than `k.String()`.
  - Harden `TicketManager` to deep-clone param maps on creation and validation, preventing concurrent map mutations.
- `internal/core/logger`:
  - Fix `Rotator` to guard closed state with a boolean flag, preventing silent reopen and FD leaks after `Close()`.
  - Guard zero-initialized `Logger{}` methods against nil `slogLogger`.
  - Add basic auth URL and OAuth parameter redaction patterns to `RedactString`.
- `internal/core/notifier`:
  - Pass webhook payload through `security.RedactSecrets` before serialization.
  - Guard nil `httpClient`, drain `resp.Body`, and verify HTTP status code.
  - Pass `"--"` before title and message in `SendDesktop` to prevent `notify-send` flag injection.
- `internal/config`:
  - Eliminate flock + unlink race condition in `UpdateEnvKeys`, `UpdateSecret`, and `RemoveSecret`.
  - Configure `scanner.Buffer` across config parsers to support lines up to 1 MiB.
  - Load `GLOBAL_CUSTOM_FLAGS`, `GLOBAL_DEFAULT_LOCAL_PATH`, and `GLOBAL_DEFAULT_REMOTE_PATH` in `LoadConfig`.
- `internal/core/compiler`:
  - Support `--exclude=pattern` syntax alongside `--exclude pattern`.
  - Detect missing values for value-taking flags without consuming following flags.
- `internal/core/client`:
  - URL-escape path segments and reject `..` traversal in `DownloadStream`.
  - Use non-idempotent policy (`Idempotent: false, UseGrace: false`) for `TriggerBisync`, `TriggerCheck`, `Dedupe`, `PublicLink`, and `TouchFile`.
  - Fix `postWithPolicy` grace period loop to increment monotonic backoff and avoid extra attempts after grace expires.
  - Extract errors safely via `ExtractRCError` across all client methods to prevent secret reflection in error strings.
- `main.go`:
  - Wire audit service into `runSync` sync runner calls.
  - Add `--force` flag parsing to `audit` subcommand.

## Verification Plan

- `go test -race -count=1 ./internal/core/state/... ./internal/core/security/...`
- `go test -race -count=1 ./internal/core/logger/... ./internal/core/notifier/...`
- `go test -race -count=1 ./internal/config/... ./internal/core/compiler/... .`
- `go test -race -count=1 ./internal/core/client/...`
- `./scripts/check.sh all`
