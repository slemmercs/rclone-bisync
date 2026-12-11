# Task Plan: Pre-Implementation ADRs for Reverse Proxy Hardening, OTLP Observability, and Unix Domain Socket IPC (Issue #109)

## Goal

Draft and codify pre-implementation Architecture Decision Records (`ADR-020` and `ADR-021`) establishing security trust boundaries, forward-auth contracts, OTLP telemetry redaction invariants, and Unix Domain Socket lifecycle/isolation rules ahead of Horizon 1 & 3 implementations.

## Tasks

- [x] Task 1: Draft `ADR-020`: Reverse Proxy Trust Boundaries, Authentication Gateways, and OpenTelemetry (`OTLP`) Observability
  - **Scope**: `docs/architecture/adr/ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md`
  - **Verification**: Verify markdown syntax, headings, link integrity, and alignment with `SECURITY_PRINCIPLES.md` and `ADR-005`

- [ ] Task 2: Draft `ADR-021`: Local IPC via Unix Domain Sockets and Daemon Isolation
  - **Scope**: `docs/architecture/adr/ADR-021-Local-IPC-Via-Unix-Domain-Sockets-And-Daemon-Isolation.md`
  - **Verification**: Verify markdown syntax, headings, link integrity, and alignment with `SECURITY_PRINCIPLES.md` and `ADR-015`

- [ ] Task 3: Update ADR Registry & Verify Documentation Pipeline
  - **Scope**: `docs/architecture/adr/README.md`
  - **Verification**: `./scripts/check.sh`

## Status Updates

- 2026-12-11: Completed Task 1. Drafted `ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md` codifying trusted proxy CIDR subnets, client IP extraction (`X-Forwarded-For`), HTTP Basic / Forward-Auth gateway integration contracts, and OpenTelemetry OTLP metric/trace schemas with strict zero-PII sanitization and opt-in defaults.
- 2026-12-11: Initialized implementation plan and task plan from Issue #109.





