# ADR-019: Go AST Contract Generation & CI Quality Gates

**Status:** Accepted

**Date:** 2026-11-28

---

## Context

Bisync Hub consists of a Go backend daemon, a Vue 3 Single-Page Application (SPA) dashboard, an MCP agent tool interface, and a Jekyll-based documentation site.

In distributed and full-stack systems, keeping API contracts, frontend TypeScript types, and documentation synchronized with backend Go models is a common source of bugs:
1. **Schema Drift**: When a Go struct field is added, modified, or deprecated in `internal/models/` or `internal/profiles/`, manual frontend TypeScript updates are error-prone and frequently fall out of sync, leading to runtime UI deserialization failures.
2. **Stale Documentation**: Manual documentation of REST API schemas and configuration files becomes obsolete as code evolves.
3. **Flaky CI Workflows**: Relying on heavy, brittle third-party CI linters and external script runners causes environment friction, slow build cycles, and nondeterministic CI failures.

An automated, compiler-native mechanism was required to guarantee cross-language type fidelity and enforce high quality standards locally and in CI.

---

## Decision

Bisync Hub establishes an **Automated Go AST Contract Generation & Self-Contained CI Quality Engine** (`cmd/gendocs/` and `cmd/check/`):

### 1. Single Source of Truth & AST Parsing (`cmd/gendocs`)
Go structs defined in `internal/models/` and `internal/profiles/` serve as the absolute single source of truth for all system schemas.

Using the Go standard library's `go/parser`, `go/ast`, and `go/token` packages, `cmd/gendocs`:
- **Parses Exported Go Structs**: Extracts field names, Go types, JSON struct tags, pointer indicators, and docstrings.
- **Generates TypeScript Contracts (`--ts-out`)**: Emits strongly-typed TypeScript interfaces to `dashboard/frontend/src/types/models.gen.ts`, mapping Go primitives, maps, slices, and nested structs directly to TypeScript types.
- **Renders Technical Reference Documentation (`--out`)**: Generates Markdown documentation tables in `site/technical-reference.md` and MCP tool specifications.
- **Enforces Zero-Drift Invariant**: The generated TypeScript contracts are committed to version control. CI verifies that running `cmd/gendocs` produces zero Git diffs via `cmd/check` (`./scripts/check.sh contracts`).

### 2. Native Multi-Stage CI Quality Engine (`cmd/check`)
To avoid dependency bloat and vendor lock-in, Bisync Hub implements a native Go-based quality gate runner (`cmd/check/`) accessible via `./scripts/check.sh`:

```text
[ Developer Workstation / CI Pipeline ]
                   │
                   ▼
       [ ./scripts/check.sh all ]
                   │
  ┌────────────────┼────────────────┐
  ▼                ▼                ▼
[ fmt & scripts ] [ vet & static ] [ licenses & docs ]
  │                │                │
  ▼                ▼                ▼
[ contracts ]     [ >80% coverage ] [ backend LOC check ]
```

The gate enforces 8 strict quality stages:
1. **Formatting & Script Syntax (`fmt`)**: Checks all `.go` files with `format.Source` and verifies shell scripts with `bash -n`.
2. **Template Safety (`templates`)**: Scans frontend HTML templates for syntax errors and unsafe bindings.
3. **Lines of Code Threshold (`loc`)**: Enforces the 400–500 LOC service ceiling on Go backend services (`internal/`) to prevent God Object anti-patterns.
4. **License & Copyleft Guard (`licenses`)**: Validates third-party licenses and ensures copyleft contamination is prevented.
5. **Contract Fidelity & Drift Guard (`contracts`)**: Validates in-memory AST generation against committed `dashboard/frontend/src/types/models.gen.ts` with CRLF normalization.
6. **Static Analysis & Security (`lint`)**: Runs `go vet`, secret scans, and optional security linters.
7. **Unit Testing & Coverage (`test`)**: Executes test suites using `go test -count=1 ./...` with race detection (`-race`) and coverage floor (>=80%).
8. **Compilation & Embed Invariant (`build`)**: Verifies that the single static binary builds successfully with embedded frontend assets (`dashboard/frontend/dist/`).

---

## Rationale

1. **Zero External Generator Dependencies**: Using Go's built-in `go/ast` eliminates the need for heavyweight external schema frameworks (such as protobufs or OpenAPI codegen daemons). Contract generation is instant and requires only the Go standard toolchain.
2. **Deterministic Full-Stack Type Safety**: Vue components consume strongly typed interfaces generated directly from backend structs, eliminating runtime `undefined` property errors or deserialization bugs.
3. **Hermetic CI Execution**: Consolidating CI checks into a single native Go utility (`cmd/check`) ensures local development machines and remote CI pipelines (`.github/workflows/ci.yml`) run identical checks with identical thresholds, eliminating "works on my machine" discrepancies.

---

## Consequences

### Positive
- API contracts and frontend TypeScript types remain 100% in sync automatically.
- Documentation for API endpoints, configuration schemas, and MCP tools is continuously updated from source code docstrings.
- Rapid local inner-loop validation via targeted checks (`./scripts/check.sh fmt`, `./scripts/check.sh test`) and pre-commit verification (`./scripts/check.sh all`).
- High engineering standards maintained automatically (>80% test coverage, modular service boundaries under LOC threshold).

### Negative / Trade-offs
- Modifying backend structs requires running `go run ./cmd/gendocs --ts-out=dashboard/frontend/src/types/models.gen.ts` before committing.
- Complex Go generic types or unconventional struct tags must be supported by the AST generator logic in `cmd/gendocs/ts_generator.go`.

---

## Compliance & Verification

- `cmd/gendocs/gendocs_test.go` verifies struct parsing, TypeScript code emission, and markdown rendering.
- `cmd/check/main_test.go` and `cmd/check/licenses_test.go` verify all 8 quality check stages.
- Verification command: `go test -count=1 ./cmd/gendocs/... ./cmd/check/...` and `./scripts/check.sh fmt`.

---

## Related Principles

- [Product Principle 4: Declarative & Observable State](../PRODUCT_PRINCIPLES.md#4-declarative--observable-state)
- [Engineering Principle 1: Zero External Runtime Dependencies](../ENGINEERING_PRINCIPLES.md#1-zero-external-runtime-dependencies)
- [Engineering Principle 2: Strict Concurrency & POSIX File Isolation](../ENGINEERING_PRINCIPLES.md#2-strict-concurrency--posix-file-isolation)

---

## Related ADRs

- [ADR-001: Profiles As Primary User Object](ADR-001-Profiles-As-Primary-User-Object.md)
- [ADR-002: Rclone Remote Control API As Source Of Truth](ADR-002-Rclone-As-Source-Of-Truth.md)
- [ADR-012: Model Context Protocol (MCP) AI Agent Governance & Blast-Radius Circuit Breakers](ADR-012-MCP-Agent-Tooling-And-Blast-Radius-Governance.md)

---

## Metadata

**Owner:** @maintainer

**Tags:** ast, typescript, code-generation, documentation, ci, quality-gates, testing

