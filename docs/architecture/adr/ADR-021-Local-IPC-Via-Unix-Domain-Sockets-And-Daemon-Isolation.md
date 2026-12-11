# ADR-021: Local IPC via Unix Domain Sockets and Daemon Isolation

**Status:** Accepted

**Date:** 2026-12-11

---

## Context

Bisync Hub supervises and orchestrates an Rclone Remote Control (`rcd`) background process to execute directory listings, file transfers, bisync synchronizations, and health inspections.

Currently, this inter-process communication (IPC) between Bisync Hub and the child `rclone rcd` process relies on a loopback TCP socket (`127.0.0.1:5572`). While loopback TCP is universally available across operating systems, it introduces operational frictions and security concerns on multi-user and server environments:

1. **Port Collisions and Contention**:
   - Loopback TCP ports are a shared global resource across the entire host OS.
   - If port 5572 is occupied by an external Rclone instance, another user's session, or a conflicting background daemon, startup fails or requires runtime port hunting.
2. **Absence of Host OS Access Controls on Loopback TCP**:
   - Any local process executing on the same host—regardless of user ID, cgroup, or unprivileged sandbox status—can connect to `127.0.0.1:5572`.
   - Although Bisync Hub secures RCD using dynamic HTTP basic authentication (`RC_USER` and `RC_PASS`, per [ADR-015](ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md)), exposing an open network port allows local unprivileged processes to mount credential brute-force attacks, perform port scans, or generate denial-of-service traffic.
3. **Container and Namespace Complexity**:
   - In containerized deployments (Docker, Podman), bridge networks and port forwarding rules add routing complexity when connecting the hub to external storage engines or sidecar containers.

Unix Domain Sockets (`AF_UNIX` / UDS) provide kernel-level access enforcement via standard POSIX filesystem permissions, zero TCP network stack overhead, and immunity to TCP port collisions.

---

## Decision

Bisync Hub adopts **Unix Domain Sockets (UDS) as the Preferred Local IPC Mechanism** for communication with `rclone rcd` and local CLI/agent interfaces:

### 1. Filesystem Placement and Path Resolution

Socket paths are resolved deterministically following the XDG Base Directory Specification:

1. **Standard POSIX User Session (Default)**:
   - When `$XDG_RUNTIME_DIR` is set (standard under `systemd --user` on Linux):
     ```text
     $XDG_RUNTIME_DIR/rclone-bisync/rclone.sock
     ```
     (Typically `/run/user/<UID>/rclone-bisync/rclone.sock`).
2. **Fallback Runtime Directory**:
   - If `$XDG_RUNTIME_DIR` is unset (macOS, BSD, minimal Linux containers):
     ```text
     /tmp/rclone-bisync-<UID>/rclone.sock
     ```
3. **Explicit Override**:
   - The socket path can be explicitly overridden via the `RCLONE_IPC_SOCKET` environment variable in `bisync.env`.

### 2. POSIX Permissions & Filesystem Isolation

To guarantee that other local users and unauthorized system accounts cannot interact with the Rclone RC API:

- **Parent Directory Confinement**: The parent runtime directory (`.../rclone-bisync/`) is created with strict `0700` (`rwx------`) permissions, owned exclusively by the daemon's effective UID/GID.
- **Socket Permissions**: When `rclone rcd` binds to the socket (or when Bisync Hub creates the listener), permissions are set to `0600` (`rw-------`).
- **Path Jail Evaluation**: Socket paths are validated against path traversal attempts to ensure the socket cannot be placed outside designated runtime storage roots (aligned with `internal/services/explorer_jail.go`).

### 3. Lifecycle Management & Stale Socket Recovery

Unlike TCP ports that are released by the operating system upon process termination, Unix domain socket files persist on the filesystem if a process crashes or is killed via `SIGKILL`.

Bisync Hub implements atomic socket lifecycle supervision:

1. **Pre-Flight Health Probe on Startup**:
   - Before launching `rclone rcd` or binding a new socket, the supervisor checks whether the target socket path already exists.
   - If present, the daemon attempts a non-blocking connection:
     ```go
     conn, err := net.DialTimeout("unix", socketPath, 200*time.Millisecond)
     ```
   - **Active Instance Detected**: If `err == nil`, an active daemon is already listening on the socket. Bisync Hub logs an error and halts startup, preventing dual-daemon collision (reinforcing the POSIX advisory file locking in [ADR-005](ADR-005-Local-First-Architecture.md)).
   - **Stale Socket Recovery**: If the dial attempt returns `ECONNREFUSED` or times out, the previous owning process terminated abnormally. The daemon safely unlinks the stale socket file (`os.Remove(socketPath)`) before initiating the new process.
2. **Graceful Shutdown Cleanup**:
   - On reception of termination signals (`SIGTERM`, `SIGINT`), the shutdown coordinator:
     - Signals the child `rclone rcd` process to terminate gracefully.
     - Waits for process exit (or forces termination after a grace period).
     - Explicitly unlinks the socket file and removes the private runtime directory if empty.

### 4. Dual-Mode Discovery & Fallback Topology (`IPC_MODE`)

To preserve seamless cross-platform compatibility across Windows, macOS, Linux, and containerized Docker environments, Bisync Hub introduces the `IPC_MODE` configuration directive:

- **`IPC_MODE=auto` (Default)**:
  - On POSIX platforms (Linux, macOS, BSD): Unix Domain Sockets are selected automatically. If socket creation or directory binding fails due to read-only filesystems or permission issues, the daemon logs a warning and falls back to loopback TCP (`127.0.0.1`).
  - On non-POSIX platforms (Windows without native AF_UNIX support): Automatically selects loopback TCP.
- **`IPC_MODE=unix`**:
  - Enforces Unix Domain Sockets strictly. If the socket cannot be initialized or verified, startup fails immediately.
- **`IPC_MODE=tcp`**:
  - Binds explicitly to loopback TCP (`127.0.0.1:<PORT>`), preserving backwards compatibility for legacy setups, multi-container TCP networks, or remote proxying.

### 5. Containerized Bind-Mount Standard

For multi-container setups where Bisync Hub and an external `rclone` instance run in separate containers (e.g., Docker Compose):
- A shared anonymous or named volume is mounted at `/run/rclone/` across both containers.
- `RCLONE_IPC_SOCKET=/run/rclone/rclone.sock` allows both containers to communicate securely without opening ports on the container network.

---

## Rationale

1. **Kernel-Enforced Security**: Loopback TCP cannot distinguish between connections from the Bisync Hub process, an unprivileged user process, or a malicious script running on the same machine. Unix Domain Sockets leverage operating system file permissions (`0600`/`0700`) to guarantee that only the owning user can access the socket.
2. **Zero TCP Port Conflicts**: Using UDS eliminates port collision errors when port 5572 is occupied by another application or multiple instances of Bisync Hub running on multi-user systems.
3. **Performance & Overhead**: Unix domain sockets bypass the network stack, IP checksums, and TCP packet fragmentation, providing lower latency and reduced CPU overhead during intensive file listing and telemetry streaming operations.
4. **Resilient Stale Socket Cleanup**: Probing sockets with `net.DialTimeout` before unlinking ensures that crash residues do not prevent clean restarts while strictly preventing accidental hijacking of running daemon instances.

---

## Consequences

### Positive
- Defense-in-depth IPC isolation: non-root users and unauthorized local accounts cannot connect to `rclone rcd`.
- Elimination of loopback port 5572 collisions on multi-user and server machines.
- Clean systemd user service integration via standard `$XDG_RUNTIME_DIR`.
- Native fallback to loopback TCP ensures zero breakage on Windows and testing environments.

### Negative / Trade-offs
- Socket files require filesystem state management and active stale-file cleanup logic on abnormal exits.
- Containerized sidecars require a shared volume mount rather than simple network port bridging.

---

## Related Principles

- [Security Principle 1: Least Privilege](../SECURITY_PRINCIPLES.md#1-least-privilege)
- [Security Principle 3: Path Confinement](../SECURITY_PRINCIPLES.md#3-path-confinement)
- [Security Principle 6: Defense In Depth](../SECURITY_PRINCIPLES.md#6-defense-in-depth)
- [Engineering Principle 5: Atomic State Changes & Concurrency Control](../ENGINEERING_PRINCIPLES.md#5-atomic-state-changes--concurrency-control)
- [Product Principle 8: Local First](../PRODUCT_PRINCIPLES.md#8-local-first)

---

## Related ADRs

- [ADR-002: Rclone Remote Control API As Source Of Truth](ADR-002-Rclone-As-Source-Of-Truth.md)
- [ADR-005: Local-First Single Binary Deployment Model](ADR-005-Local-First-Architecture.md)
- [ADR-006: Multi-Layered Safety Circuit Breakers & Path Confinement](ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)
- [ADR-015: Rclone RCD Supervision & Atomic Secret Lifecycle](ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md)
- [ADR-020: Reverse Proxy Trust Boundaries, Authentication Gateways, and OpenTelemetry Observability](ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md)

---

## Metadata

**Owner:** @maintainer

**Review Date:** 2026-12-11

**Tags:** ipc, unix-domain-sockets, rcd, security, process-supervision, xdg

