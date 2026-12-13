# Bisync Hub Architecture Overview & System Design

> **Current State Architecture Document**  
> Covers the full system topology, package architecture, execution finite state machine, sync/review pipeline, defense-in-depth safety boundaries, and the AST contract generation engine.  
> Governed by [ADR-001 through ADR-021](adr/README.md).

---

## 1. System Topology & Trust Boundaries

Bisync Hub compiles into a **single self-contained Go executable** (`bisync-hub`) embedding the pre-compiled Vue 3 Single Page Application (`//go:embed dashboard/frontend/dist/*`). It orchestrates bidirectional file synchronization by supervising Rclone as a child process and controlling it via the authenticated Rclone Remote Control (RC) HTTP API.

```mermaid
flowchart TB
    subgraph ExternalClients ["External Clients & Networks"]
        Browser["Web Browser\n(Operator Cockpit)"]
        AIAgent["AI Agents / MCP Clients\n(Claude, Cursor, Cline)"]
        ReverseProxy["Reverse Proxy / Ingress\n(Traefik, Nginx, Authelia)"]
    end

    subgraph HostBoundary ["Host Machine / Container Jail"]
        subgraph BisyncHubBinary ["Single Static Go Executable (bisync-hub)"]
            subgraph IngressSecurity ["Ingress & Trust Perimeter"]
                ProxyTrust["Trusted Proxy CIDR Filter\n(ADR-020: TRUSTED_PROXIES)"]
                CSRFGuard["CSRF Protection\n(X-Dashboard-Request)"]
                MCPGate["MCP Confirmation Gate\n(ADR-012: SHA256 Ticket Fingerprint)"]
            end

            subgraph PresentationLayer ["Presentation & API Layer"]
                HTTPServer["Embedded Web Server\n(:8080 or Unix Socket ADR-021)"]
                EmbeddedSPA["Embedded Vue 3 Cockpit SPA\n(//go:embed dist/*)"]
                MCPServer["Model Context Protocol Server\n(SSE & Stdio Transports)"]
            end

            subgraph ApplicationCore ["Application Container & Domain Services"]
                Container["DI Container\n(internal/app/container.go)"]
                ProfileSvc["Profile Service & FSM\n(internal/profiles)"]
                SyncEngine["Sync & Review Engine\n(internal/engine)"]
                RemoteAuth["OAuth Manager\n(internal/remoteauth)"]
                ExplorerSvc["Explorer & Upload Dock\n(internal/services)"]
                AuditSvc["Audit Service\n(internal/audit)"]
            end

            subgraph StorageEngines ["Local Persistence"]
                SQLiteLedger[("Immutable Audit Ledger\nSQLite + Goose\n(SHA-256 Hash Chain)")]
                ProfileStore[("Profile Store\n(Atomic JSON / WAL)")]
                ConfigSnapshots[("Config Snapshots\n(Atomic Backup / Rollback)")]
            end
        end

        subgraph LocalOS ["Local OS & Filesystem"]
            PosixFlock["POSIX Advisory Locks\n(/tmp/rclone-bisync-*.lock)"]
            LocalJail["Local Storage Jail\n(filepath.Rel Confinement)"]
        end

        subgraph RcloneProcess ["Supervised Child Process"]
            RcloneRCD["Rclone Daemon\n(rclone rcd --rc-user/--rc-pass / loopback)"]
        end
    end

    subgraph CloudStorage ["Cloud & Remote Storage Providers"]
        GDrive["Google Drive"]
        S3["AWS S3 / MinIO"]
        Dropbox["Dropbox / OneDrive"]
        SFTP["SFTP / WebDAV"]
        VirtualRemotes["Virtual Remotes\n(Crypt, Chunk, Alias)"]
    end

    Browser -->|HTTP / SSE| ReverseProxy
    ReverseProxy -->|Forwarded Headers| ProxyTrust
    ProxyTrust --> CSRFGuard
    CSRFGuard --> HTTPServer
    AIAgent -->|Stdio or SSE / HTTP| MCPGate
    MCPGate --> MCPServer

    HTTPServer --> EmbeddedSPA
    HTTPServer --> Container
    MCPServer --> Container

    Container --> ProfileSvc
    Container --> SyncEngine
    Container --> RemoteAuth
    Container --> ExplorerSvc
    Container --> AuditSvc

    AuditSvc --> SQLiteLedger
    ProfileSvc --> ProfileStore
    Container --> ConfigSnapshots

    SyncEngine --> PosixFlock
    SyncEngine --> LocalJail
    SyncEngine -->|JSON-RPC HTTP API| RcloneRCD
    ExplorerSvc --> LocalJail
    ExplorerSvc -->|RC Operations| RcloneRCD

    RcloneRCD --> GDrive
    RcloneRCD --> S3
    RcloneRCD --> Dropbox
    RcloneRCD --> SFTP
    RcloneRCD --> VirtualRemotes
```

---

## 2. Go Backend Package & Dependency Hierarchy

Dependencies flow inward from delivery mechanisms (`cmd/`, `internal/server/`, `internal/mcp/`) to domain services (`internal/services/`, `internal/profiles/`), through the execution engine (`internal/engine/`), down to core primitives (`internal/core/`) and domain models (`internal/models/`).

```mermaid
flowchart TD
    subgraph CmdLayer ["Entry Points (cmd/)"]
        MainGo["main.go\n(Root CLI & Flags)"]
        CmdCheck["cmd/check\n(8-Stage CI Quality Gate)"]
        CmdGenDocs["cmd/gendocs\n(AST Model & TypeScript Gen)"]
    end

    subgraph AppWiring ["Application Wiring (internal/app)"]
        Container["internal/app/container.go\n(Singleton Lifecycle & DI)"]
    end

    subgraph Presentation ["Presentation & API Layer (internal/server, internal/mcp)"]
        Server["internal/server\n- Handlers (Explorer, Profiles, Config)\n- Proxy Trust & Actor Resolution\n- Static Embedded Asset FS"]
        MCP["internal/mcp\n- Tool Definitions & Validation\n- 2-Phase Ticket Fingerprinting\n- SSE & Stdio Dispatchers"]
    end

    subgraph DomainServices ["Domain Services (internal/services, internal/profiles, internal/remoteauth)"]
        ProfileService["internal/profiles\n- Profiles CRUD & FSM\n- Incompatibility Guards (ADR-017)"]
        CryptService["internal/services (crypt)\n- Passphrase Obfuscation\n- Nesting Guards (ADR-017)"]
        TelemetryService["internal/services (telemetry)\n- Ring Buffer Metrics\n- Remote Latency / Quotas"]
        ExplorerService["internal/services (explorer)\n- Dual-Pane Local/Remote Tree\n- Asynchronous Upload Dock (ADR-018)"]
        AuditService["internal/audit\n- Append-Only SQLite Ledger\n- SHA-256 Cryptographic Hash Chain\n- DB Update/Delete Block Triggers"]
        RemoteAuthService["internal/remoteauth\n- Headless OAuth2 Flow (ADR-013)\n- Cloud Credential Refresh"]
    end

    subgraph ExecutionEngine ["Execution & Intelligence Engine (internal/engine)"]
        SyncRunner["internal/engine/runner\n- Shared Daemon Deps (ADR-020)\n- Subprocess Context Cancellation"]
        ReviewManager["internal/engine/review\n- WAL Transient Sessions (ADR-008)\n- Staged Action Resolution"]
        HeuristicsEngine["internal/engine/heuristics\n- Clock Skew, Hash, Truncation\n- Confidence Scoring Matrix"]
    end

    subgraph CorePrimitives ["Core Subsystems & Utilities (internal/core)"]
        RcloneClient["internal/core/client\n(RC JSON-RPC Client)"]
        PosixLock["internal/core/lock\n(POSIX flock & PID Audit)"]
        Security["internal/core/security\n(Recursive Secret Redaction)"]
        Compiler["internal/core/compiler\n(Flags Hierarchy ADR-007)"]
        Classifier["internal/core/classifier\n(Stderr Abort Parsing)"]
        State["internal/core/state\n(Atomic File I/O)"]
        Logger["internal/core/logger\n(Rotator & Multi-Writer)"]
        Notifier["internal/core/notifier\n(Webhooks & Watchdog)"]
    end

    subgraph Contracts ["Domain Contracts (internal/models)"]
        Models["internal/models\n- Profile, ReviewSession, CandidateItem\n- AuditRecord, TelemetryData, Config"]
    end

    MainGo --> Container
    Container --> Presentation
    Presentation --> DomainServices
    DomainServices --> ExecutionEngine
    ExecutionEngine --> CorePrimitives
    DomainServices --> CorePrimitives
    DomainServices --> Contracts
    ExecutionEngine --> Contracts
    Presentation --> Contracts
    CorePrimitives --> Contracts
```

---

## 3. Profile Execution Lifecycle & Finite State Machine

Workload execution is governed by an explicit Finite State Machine (FSM) defined in `internal/profiles` and executed by `internal/engine/runner` (see [ADR-014](adr/ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md)).

```mermaid
stateDiagram-v2
    [*] --> IDLE : Startup / Reset

    IDLE --> QUEUED : Schedule Tick / Manual Trigger
    QUEUED --> VALIDATING : Dequeued by Scheduler

    state VALIDATING {
        [*] --> CheckCanary
        CheckCanary --> CheckPathJail : RCLONE_TEST Found
        CheckCanary --> CanaryFailed : Missing Canary
        CheckPathJail --> CheckAuth : Path Traversal Clean
        CheckPathJail --> JailFailed : Escapes Root
        CheckAuth --> ValidationPassed : OAuth Token Active
        CheckAuth --> AuthFailed : Needs Reauth
    }

    ValidationPassed --> RUNNING : Acquire POSIX flock
    CanaryFailed --> FAILED : Emit Safety Alert
    JailFailed --> FAILED : Log Security Event
    AuthFailed --> REAUTH_REQUIRED : Prompt OAuth Flow

    REAUTH_REQUIRED --> IDLE : Reconnected via Browser

    state RUNNING {
        [*] --> ExecutingBisync
        ExecutingBisync --> OutputScanning : Stream Logs
        OutputScanning --> ClassifyResult : Subprocess Exit
    }

    ClassifyResult --> COMPLETED : Return Code 0
    ClassifyResult --> REVIEW_REQUIRED : Abort (TOO_MANY_DELETES / Conflict)
    ClassifyResult --> RATE_LIMITED : Cloud API 429 Detected
    ClassifyResult --> FAILED : Non-zero Unhandled Exit
    RUNNING --> ABORTED : Context Canceled / SIGINT

    state REVIEW_REQUIRED {
        [*] --> SessionCreated
        SessionCreated --> EvaluatingHeuristics : Enqueue Candidates
        EvaluatingHeuristics --> InteractiveReview : Scores & Badges Computed
        InteractiveReview --> ApplyingDecisions : User Approves Batch/Items
        ApplyingDecisions --> PreMutationBackup : Create Local Snapshot
        PreMutationBackup --> ExecuteRCOperations : copyfile / deletefile
        ExecuteRCOperations --> ResyncBaseline : rclone bisync --resync
        ResyncBaseline --> SessionResolved : Clear WAL Session
    }

    SessionResolved --> COMPLETED : Record in Audit Ledger
    RATE_LIMITED --> IDLE : Cooldown Timer Expires
    COMPLETED --> IDLE : Release Lock & Update Telemetry
    FAILED --> IDLE : Release Lock & Retain Log
    ABORTED --> IDLE : Clean Temp State & Restore Canary
```

---

## 4. End-to-End Sync Execution & Review Sequence

The lifecycle of a single sync operation from trigger to execution, safety abort interception, heuristic analysis, user review, and immutable audit persistence:

```mermaid
sequenceDiagram
    autonumber
    actor User as Operator / Scheduler
    participant SR as SyncRunner (runner.go)
    participant Lock as LockManager (flock)
    participant RC as RcloneClient (RC HTTP)
    participant Class as Classifier (classifier.go)
    participant Rev as ReviewManager (review.go)
    participant Heur as HeuristicsEngine (heuristics.go)
    participant Audit as AuditService (SQLite)

    User->>SR: TriggerSync(profile_id)
    SR->>Lock: AcquireLock(profile_id)
    Lock-->>SR: Lock Acquired (POSIX flock)

    SR->>RC: CheckCanary(RCLONE_TEST)
    RC-->>SR: Canary Validated on Both Paths

    SR->>RC: ExecuteBisync(flags, paths)
    Note over SR,RC: Stream stderr and stdout via Rotator Logger

    alt Clean Synchronization
        RC-->>SR: Exit 0 (Success)
        SR->>Audit: AppendRecord(ActionSyncSuccess)
        SR->>Lock: ReleaseLock(profile_id)
        SR-->>User: Status: COMPLETED
    else Safety Threshold Abort (Deletions > max_delete or Conflict)
        RC-->>SR: Exit 2 (Too many deletes / Fatal error)
        SR->>Class: Classify(stderr_output)
        Class-->>SR: AbortReason: TOO_MANY_DELETES / CANDIDATES

        SR->>Rev: CreateReviewSession(candidates)
        Rev->>Heur: EvaluateCandidates(candidates)
        Heur-->>Rev: Enriched with Confidence & Risk Scores
        Rev-->>SR: ReviewSessionReady (WAL persisted)
        SR->>Audit: AppendRecord(ActionReviewRequired)
        SR-->>User: Status: REVIEW_REQUIRED (Session ID)

        User->>Rev: SubmitDecisions(session_id, [keep_local, delete, ...])
        Rev->>RC: CreateBackupsAndExecute(decisions)
        RC-->>Rev: Mutations Succeeded
        Rev->>RC: TriggerResyncBaseline(--resync)
        RC-->>Rev: Baseline Restored
        Rev->>Audit: AppendChainedRecord(ActionConflictResolved)
        Rev-->>User: Status: RESOLVED
        SR->>Lock: ReleaseLock(profile_id)
    end
```

---

## 5. Multi-Layered Defense-in-Depth Safety Architecture

Bisync Hub enforces security through concentric defensive rings, ensuring that no single component failure or hostile input can compromise host integrity or storage data (see [ADR-006](adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md)).

```mermaid
flowchart LR
    subgraph Ring1 ["Ring 1: Network & Actor Trust"]
        CIDRCheck["CIDR Proxy Verification\n(ADR-020: TRUSTED_PROXIES)"]
        CSRF["CSRF Token / Header Guard\n(X-Dashboard-Request)"]
    end

    subgraph Ring2 ["Ring 2: Agent Blast Radius"]
        MCPRead["MCP Read-Only Flag\n(MCP_READ_ONLY=true)"]
        MCPTicket["Confirmation Tickets\n(SHA256 Fingerprint + 5m TTL)"]
    end

    subgraph Ring3 ["Ring 3: Remote Topology Guard"]
        IncompatGuards["Incompatibility Guards\n(Reject union / combine remotes)"]
        CryptNesting["Anti-Nesting Guards\n(Block crypt on crypt remotes)"]
    end

    subgraph Ring4 ["Ring 4: Storage Jails & Locks"]
        PathJail["Local Path Jail\n(filepath.Rel Traversal Rejection)"]
        PosixFlock["Advisory Process Lock\n(POSIX flock LOCK_EX|LOCK_NB)"]
        Canary["Canary Integrity Verification\n(RCLONE_TEST presence guard)"]
    end

    subgraph Ring5 ["Ring 5: Execution Thresholds"]
        MaxDelete["Max Delete Threshold\n(Abort if deletions > max_delete %)"]
        PreBackup["Pre-Mutation Snapshots\n(WAL Rollback backups)"]
    end

    subgraph Ring6 ["Ring 6: Audit & Secret Sanitization"]
        SecretMask["Recursive Secret Sanitization\n(security.RedactSecrets)"]
        TamperLedger["Tamper-Evident Ledger\n(SQLite BEFORE UPDATE/DELETE Triggers)"]
        HashChain["SHA-256 Hash Chain\n(Cryptographic Block Linking)"]
    end

    Ring1 --> Ring2
    Ring2 --> Ring3
    Ring3 --> Ring4
    Ring4 --> Ring5
    Ring5 --> Ring6
```

---

## 6. Build-Time AST Contract Pipeline & CI Quality Gates

To preserve the **single binary invariant** and eliminate runtime API contract drift between Go backend models and the Vue 3 Cockpit, Bisync Hub enforces automated Go AST code generation validated by an 8-stage CI quality gate (see [ADR-019](adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md)).

```mermaid
flowchart TD
    subgraph GoSource ["Go Domain Schema Authority"]
        GoModels["internal/models/*.go\n(Canonical Struct Definitions)"]
    end

    subgraph ASTGenerator ["AST Code Generator (cmd/gendocs)"]
        ASTParser["go/parser & go/ast\n(Type Extraction & Tag Parsing)"]
        TSGen["cmd/gendocs/ts_generator.go\n(TypeScript Interface Synthesizer)"]
        OpenAPIGen["cmd/gendocs/main.go\n(OpenAPI 3.1 JSON Synthesizer)"]
    end

    subgraph CommittedArtifacts ["Committed Artifacts (Zero Build Dependency for Go Devs)"]
        TSModels["dashboard/frontend/src/types/models.gen.ts\n(Strongly Typed Frontend Models)"]
        OpenAPISpec["docs/api/openapi.json\n(REST API Specification)"]
        PrebuiltDist["dashboard/frontend/dist/*\n(Pre-compiled Vite Bundle)"]
    end

    subgraph CIQualityGates ["CI / Pre-Flight Verification Gate (./scripts/check.sh all)"]
        G1["1. Code Formatting (gofmt / prettier)"]
        G2["2. Static Analysis (go vet / staticcheck)"]
        G3["3. Security Scanning (gosec / betterleaks)"]
        G4["4. License Compliance (wwhrd / whitelist)"]
        G5["5. Alpine / Template Safety (html_scanner)"]
        G6["6. Lines of Code Budget (sub-400 LOC audit)"]
        G7["7. Contracts Quality Gate (cmd/check/contracts.go AST drift check)"]
        G8["8. Deep Unit Tests & Race Detection (go test -race)"]
    end

    GoModels --> ASTParser
    ASTParser --> TSGen
    ASTParser --> OpenAPIGen
    TSGen --> TSModels
    OpenAPIGen --> OpenAPISpec

    TSModels --> G7
    GoModels --> G7
    G7 --> CIQualityGates
```

---

## 7. Architectural Decisions & Key Invariants Index

| Invariant / Subsystem | Governing ADR | Primary Implementation Location |
| :--- | :--- | :--- |
| **Profiles as Primary User Object** | [ADR-001](adr/ADR-001-Profiles-As-Primary-User-Object.md) | `internal/profiles/model.go`, `internal/profiles/service.go` |
| **Rclone RC as Storage Authority** | [ADR-002](adr/ADR-002-Rclone-As-Source-Of-Truth.md) | `internal/core/client/client.go` |
| **Human-In-The-Loop Sync Review** | [ADR-003](adr/ADR-003-Human-In-The-Loop-Review.md) | `internal/engine/review/` |
| **Cryptographic Immutable Audit Ledger** | [ADR-004](adr/ADR-004-Immutable-Audit-Ledger.md) | `internal/audit/service.go`, `internal/audit/migrations/` |
| **Single Static Binary Deployment** | [ADR-005](adr/ADR-005-Local-First-Architecture.md) | `main.go`, `internal/server/server.go` (`//go:embed`) |
| **Multi-Layered Circuit Breakers** | [ADR-006](adr/ADR-006-Multi-Layered-Safety-Circuit-Breakers.md) | `internal/core/lock/`, `internal/profiles/validation.go` |
| **Cascading Operational Flags Hierarchy**| [ADR-007](adr/ADR-007-Cascading-Operational-Flags-Hierarchy.md) | `internal/core/compiler/compiler.go` |
| **WAL Resilient Conflict Review** | [ADR-008](adr/ADR-008-WAL-Resilient-Interactive-Conflict-Review.md) | `internal/engine/review/session.go` |
| **Remote Hash Deduplication** | [ADR-009](adr/ADR-009-Remote-Deduplication-With-Provider-Safeguards.md) | `internal/services/dedupe_service.go` |
| **Vue 3 SPA Single Binary Embedding** | [ADR-011](adr/ADR-011-Modern-Frontend-Component-Architecture-And-Precompiled-Single-Binary.md) | `dashboard/frontend/src/`, `internal/server/server.go` |
| **MCP Agent Blast-Radius Governance** | [ADR-012](adr/ADR-012-MCP-Agent-Tooling-And-Blast-Radius-Governance.md) | `internal/mcp/` |
| **Headless Remote OAuth2 Orchestration** | [ADR-013](adr/ADR-013-Headless-Remote-OAuth2-Flow-And-Cloud-Credential-Orchestration.md) | `internal/remoteauth/` |
| **Profile Scheduler & Concurrency Queue**| [ADR-014](adr/ADR-014-Profile-Scheduler-Concurrency-Queue-And-Lifecycle-FSM.md) | `internal/engine/runner/runner.go` |
| **Rclone RCD Child Process Supervision** | [ADR-015](adr/ADR-015-Rclone-RCD-Supervision-And-Atomic-Secret-Lifecycle.md) | `internal/core/client/` |
| **Configuration Snapshots & Rollback** | [ADR-016](adr/ADR-016-Configuration-Snapshots-And-One-Click-Rollback.md) | `internal/services/config_history.go` |
| **Virtual Remote Incompatibility Guards**| [ADR-017](adr/ADR-017-Virtual-Remote-Overlay-Topology-And-Incompatibility-Guards.md) | `internal/profiles/validation.go`, `internal/services/crypt_service.go` |
| **Non-Blocking Upload Dock** | [ADR-018](adr/ADR-018-Non-Blocking-Upload-Dock-And-Explorer-Out-Of-Band-IO.md) | `internal/services/upload_dock.go`, `dashboard/frontend/src/components/UploadDock.vue` |
| **Go AST Contract Gen & CI Quality Gate**| [ADR-019](adr/ADR-019-Go-AST-Contract-Generation-And-CI-Quality-Gates.md) | `cmd/gendocs/`, `cmd/check/contracts.go` |
| **Reverse Proxy Trust Boundaries (CIDR)** | [ADR-020](adr/ADR-020-Reverse-Proxy-Trust-Boundaries-And-OpenTelemetry-Observability.md) | `internal/server/proxy_trust.go` |
| **Local IPC via Unix Domain Sockets** | [ADR-021](adr/ADR-021-Local-IPC-Via-Unix-Domain-Sockets-And-Daemon-Isolation.md) | `internal/server/server.go` |