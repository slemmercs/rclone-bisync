# Bisync Hub Frontend — Adversarial Architectural Review & Quality Audit

**Review Date**: December 18, 2026  
**Toolchain**: Vue 3.5+ (SFC) | TypeScript 5.6+ | Pinia 2.2+ | PrimeVue 4.2+ | Tailwind CSS 3.4+ | Vitest 5.1+  
**Scope**: Cockpit Frontend (`dashboard/frontend/src/`, ~24.6k LOC across 119 files)  
**Audit Standard**: `.clinerules` Section 3 (Systematic Review, Quality Audit & Architecture Protocol)  

---

## 1. Executive Summary & Verdict

### **Verdict**: `CHANGES REQUESTED (FINAL PASS 1–5: 30 ADVERSARIAL FINDINGS DOCUMENTED)`
*(Comprehensive adversarial audit of the entire Vue 3 + TypeScript cockpit frontend across 5 modular passes identified 9 High Severity defects, 12 Medium Severity architectural discrepancies, and 9 Low Severity polish items across network, state, explorer, high-blast-radius conflict workflows, app shell, and telemetry.)*

The Bisync Hub frontend demonstrates strong architectural foundations:
- **Centralized Network Dispatch**: `api/client.ts` strictly injects the `X-Dashboard-Request: 1` CSRF guard header on all mutating and read queries.
- **Pure-Function Parsers**: `utils/logClustering.ts` provides robust multi-format log parsing (structured JSON, legacy syslog, and wrapped Rclone RC messages) with zero DOM pollution.
- **Zero Runtime Dependencies**: The distribution artifact (`dashboard/frontend/dist/`) remains embedded in the static Go binary, preserving developer independence for Go contributors.
- **Modern Test Harness**: Vitest unit testing harness operational with `happy-dom`, passing all baseline tests with 0 type-check or build errors.

However, full adversarial line-by-line inspection identified critical resilience, safety, and interaction flaws:
1. **Interactive Review Session Wipeout (`FINDING-FE-08`)**: `stores/review.ts:fetchActiveReview` destroys the local review session (`session.value = null`) upon any caught error, wiping unsaved operator decisions during transient network glitches.
2. **Resync Fallback Candidate Black Hole (`FINDING-FE-21`)**: `ConflictReviewModal.vue` synthesizes mock client IDs (`resync-file-X`) when no server session is loaded. Triaging these either silently no-ops (when `session` is null) or throws `candidate not found` on the backend.
3. **Involuntary View Navigation on Log Clicks (`FINDING-FE-27`)**: `LogDock.vue` row selection and keyboard navigation involuntarily force the entire app view to `ViewExplorer`.
4. **Plaintext Secrets in Component State (`FINDING-FE-22`)**: Encryption passwords and custom OAuth secrets remain resident in reactive component memory across dismounts without explicit erasure.
5. **Global Hotkey Input Hijacking (`FINDING-FE-15`)**: `useKeyboardShortcuts.ts` shallowly checks `tagName !== 'input'` and intercepts numbers `1–5` and single letters `c, n, r, l`, hijacking input when focus is inside custom dropdowns, comboboxes, or number inputs.
6. **Missing Client-Side Path Confinement (`FINDING-FE-16`)**: `useExplorerModals.ts` and `ModalExplorerMkdir.vue` do not validate folder names, permitting relative traversal (`..`) or unvetted slashes to be dispatched to cloud remotes.
7. **Unbounded Polling Overlaps (`FINDING-FE-09`)**: `telemetry.ts`, `queue.ts`, and `bandwidth.ts` invoke concurrent HTTP fetches via `setInterval` without `inFlight` guards, causing request pileups during server latency spikes.
8. **Heuristic Conflict Contract Drift (`FINDING-FE-01`)**: Go review engine (`internal/models/review.go`) serializes `evaluated_rules: []RuleResult` with `rule_name` and `risk`, whereas `types/models.ts` defines `rule_evaluations?: RuleResult[]` with `rule_id` and `risk_tier`.
9. **Log Path Tokenizer Space Truncation (`FINDING-FE-02`)**: `extractPathFromLogMsg` uses regex `[^"',\s]+`, truncating paths containing whitespace.

---

## 2. Systematic Review Checklist Audit

| Category | Checklist Item | Status | Evaluation |
| :--- | :--- | :---: | :--- |
| **Network & Security** | CSRF protection header `X-Dashboard-Request: 1` enforced | ✅ Pass | `request()` in `src/api/client.ts` unconditionally attaches the header. |
| | JSON content-type negotiation consistent | ⚠️ Advisory | Body serialization assumes JSON strings; passing `FormData` or binary payloads is not supported by `client.ts`. |
| | Network timeout / AbortSignal resilience | 🟡 Warning | `request()` lacks `AbortSignal.timeout(...)`; hung connections can freeze UI components indefinitely. |
| **State & Polling** | Polling loops race-free and guarded against overlap | 🔴 Fail | `setInterval` in `telemetry.ts`, `queue.ts`, `bandwidth.ts` fires without in-flight request guards. |
| | Tab visibility power management clean | 🟡 Warning | `app.ts` adds duplicate `visibilitychange` listeners on repeated `initPolling()` calls. |
| | Error resilience & non-destructive state handling | 🔴 Fail | `review.ts:fetchActiveReview` destroys active review sessions on transient network errors. |
| **Conflict & FSM** | Conflict candidate ID validity guaranteed | 🔴 Fail | `ConflictReviewModal` synthesizes mock client IDs (`resync-file-X`) that fail backend dispatch. |
| | FSM state transitions consistent on dismissal | ⚠️ Advisory | Closing review modal without decision does not update `fsmStore`, leaving dangling state. |
| **Explorer & Storage** | Path traversal confinement enforced client-side | 🔴 Fail | `ModalExplorerMkdir` and `useExplorerModals` send unsanitized directory paths to remotes. |
| | Cross-pane drag-and-drop origin validation | 🟡 Warning | `ExplorerPane` parses untrusted JSON from external `e.dataTransfer` if internal payload is missing. |
| | Drag event isolation on interactive elements | ✅ Pass | `draggable="false"` and `@mousedown.stop` correctly isolated on compare checkboxes and buttons. |
| | Remote deletion cascade safeguards | 🟡 Warning | `ModalRemoteDelete` verifies child overlays but omits checks for active sync profiles. |
| **UI & UX Controls** | Keyboard shortcuts scoped and non-interfering | 🔴 Fail | Keys `1-5` and single letters `c, n, r, l` switch views while focused in custom dropdowns. |
| | Clipboard error trapping and feedback | 🟡 Warning | Multiple components invoke `navigator.clipboard.writeText` directly without `.catch(...)`. |
| **Type Governance** | Strict alignment with Go backend `internal/models/` | 🔴 Fail | High contract drift in `RuleResult`, `ConflictRecommendation`, and `ProviderCatalogResponse`. |
| | Interface deduplication and single source of truth | 🟡 Warning | Handcrafted `types/models.ts` conflicts with auto-generated `types/models.gen.ts` and `types/explorer.ts`. |
| **Pure Parsers & Safety** | Path tokenizer whitespace and delimiter safety | 🔴 Fail | Regex in `extractPathFromLogMsg` stops at first whitespace, truncating valid file paths with spaces. |
| | Number and NaN formatting safety | ⚠️ Advisory | `.toFixed(1)` called on duration fields without explicit `isFinite()` guards in certain edge cases. |
| **Test Verification** | Automated Vitest test suite operational | ✅ Pass | 18 unit tests passing across `client.test.ts` and `logClustering.test.ts`. |
| | TypeScript static typing clean | ✅ Pass | `vue-tsc --noEmit` clean with 0 errors. |



---

## 3. Detailed Architectural Findings by Severity (Pass 1)

### 🔴 High Severity Findings

#### FINDING-FE-01: Heuristic Conflict Recommendation Contract Drift
- **Affected Files**: `dashboard/frontend/src/types/models.ts` (lines 289–304), `dashboard/frontend/src/components/ConflictReviewModal.vue` (line 470)
- **Root Cause**: Handcrafted TypeScript contracts diverged from canonical Go models in `internal/models/review.go`:
  ```go
  // Go internal/models/review.go
  type ConflictRecommendation struct {
      SuggestedAction string       `json:"suggested_action"`
      Confidence      float64      `json:"confidence"`
      Risk            string       `json:"risk"` // LOW, MEDIUM, HIGH, CRITICAL
      PrimaryReason   string       `json:"primary_reason"`
      EvaluatedRules  []RuleResult `json:"evaluated_rules"`
  }
  type RuleResult struct {
      RuleName string  `json:"rule_name"`
      Action   string  `json:"action"`
      Score    float64 `json:"score"`
      Weight   float64 `json:"weight"`
      Risk     string  `json:"risk"`
      Reason   string  `json:"reason"`
      Matched  bool    `json:"matched"`
  }
  ```
  In contrast, `types/models.ts` defines:
  ```ts
  export interface ConflictRecommendation {
      suggested_action: ActionDecision
      confidence: number
      risk?: 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'
      risk_tier?: 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'
      primary_reason: string
      rule_evaluations?: RuleResult[] // <--- WRONG: Backend sends evaluated_rules
  }
  export interface RuleResult {
      rule_id: string                 // <--- WRONG: Backend sends rule_name
      confidence: number
      risk_tier: 'LOW' | ...          // <--- WRONG: Backend sends risk
      suggested_action: ActionDecision // <--- WRONG: Backend sends action
      reason: string
  }
  ```
- **Impact**: Any UI component reading `c.recommendation.rule_evaluations` receives `undefined`. In `ConflictReviewModal.vue:470`, templates had to resort to defensive gymnastics (`c.recommendation.risk || c.recommendation.risk_tier`).
- **Remediation**:
  1. Synchronize `types/models.ts` with `internal/models/review.go` and `models.gen.ts`.
  2. Support both `risk` (primary) and optional `risk_tier` for backward compatibility, while aligning `evaluated_rules` and `rule_name`.

---

#### FINDING-FE-02: Silent Whitespace Truncation in Log Path Tokenizer
- **Affected File**: `dashboard/frontend/src/utils/logClustering.ts` (line 28)
- **Code**:
  ```ts
  /(?:path|file|item|object|dest|src)[:=]\s*["']?([^"',\s]+)["']?/i
  ```
- **Root Cause**: Character class `[^"',\s]+` excludes whitespace (`\s`). When parsing entries such as:
  `2026-12-18 10:00:00 INFO : file="Financial Report Q4 2026.pdf": Copied`
  the match group captures only `"Financial"`.
- **Impact**: File mutations on paths containing spaces are erroneously attributed to truncated path fragments in log clustering and explorer jump links.
- **Remediation**: Split matcher into quoted and unquoted patterns:
  ```ts
  /(?:path|file|item|object|dest|src)[:=]\s*(?:"([^"]+)"|'([^']+)'|([^\s"',;]+))/i
  ```
  Verify with Vitest unit tests covering paths with whitespace and unicode.


### 🟡 Medium Severity Findings

#### FINDING-FE-03: Provider Catalog Schema Mismatch in `types/remotes.ts`
- **Affected File**: `dashboard/frontend/src/types/remotes.ts` (lines 36–40)
- **Code**:
  ```ts
  export interface ProviderCatalogResponse {
    providers: ProviderCatalogItem[]
    categories: Record<string, string[]> // WRONG: backend sends string[]
    popular: string[]                    // WRONG: backend does not emit this property
  }
  ```
- **Root Cause**: Go `internal/models/provider.go:122` defines:
  ```go
  type ProviderCatalogResponse struct {
      Providers  []ProviderCatalogItem `json:"providers"`
      Categories []ProviderCategory    `json:"categories"`
  }
  ```
  `Categories` is a flat slice of strings (`[]ProviderCategory`), while `popular` is an internal boolean on each item (`item.popular`).
- **Impact**: Code expecting `data.categories` to be a dictionary or accessing `data.popular` will encounter runtime errors or `undefined` references.
- **Remediation**: Align `ProviderCatalogResponse` in `types/remotes.ts` to `categories: string[]` and remove `popular: string[]` from the root interface.

---

#### FINDING-FE-04: API Client Missing Request Timeout / AbortSignal Support
- **Affected File**: `dashboard/frontend/src/api/client.ts` (lines 18–56)
- **Root Cause**: The generic `request()` wrapper wraps standard `fetch()` without taking an optional `AbortSignal` or enforcing a default network timeout.
- **Impact**: If a backend endpoint hangs (e.g., during an unresponsive cloud provider API call or lock contention), the promise never resolves or rejects, leaving loading spinners in UI modals permanently active.
- **Remediation**: Add optional `signal?: AbortSignal` and `timeoutMs?: number` to `request()` options, utilizing `AbortSignal.timeout(timeoutMs)` when available.

---

#### FINDING-FE-05: Duplicate & Shadowed Type Definitions
- **Affected Files**: `types/models.ts`, `types/models.gen.ts`, `types/explorer.ts`, `types/queue.ts`, `types/fsm.ts`
- **Root Cause**: `types/index.ts` uses wildcard exports (`export * from ...`) across files that declare identical interfaces:
  - `ActiveTransfer` declared in both `models.ts` and `models.gen.ts`.
  - `FilePreviewResponse`, `CompareItemRequest`, `CopyRequest`, `DeleteRequest` declared in both `models.ts` and `explorer.ts`.
  - `QueueJobDTO`, `QueueSnapshotDTO` declared in both `models.ts` and `queue.ts`.
  - `FSMStatusPayload` declared in both `models.ts` and `fsm.ts`.
- **Impact**: TypeScript compiler can silently bind to the wrong contract if definitions drift between files, creating maintenance friction.
- **Remediation**: Designate `types/models.gen.ts` as the canonical source for backend payloads; remove redundant manual interfaces from `types/models.ts` or re-export from domain-specific modules.

---

### 🟢 Low Severity Findings

#### FINDING-FE-06: Floating Point & NaN Formatting Fragility in Log Parsing
- **Affected File**: `dashboard/frontend/src/utils/logClustering.ts` (lines 171, 346, 348)
- **Issue**: `.toFixed(1)` is invoked on `durationSec` or `parsed.duration_ms` when not strictly guaranteed to be a valid finite number:
  ```ts
  const dur = parsed.duration_ms !== undefined && parsed.duration_ms !== null
    ? ` (${Number(parsed.duration_ms).toFixed(1)}ms)`
    : ''
  ```
  If `parsed.duration_ms` is non-numeric, `Number(...)` returns `NaN`, rendering `" (NaNms)"`.
- **Remediation**: Use `Number.isFinite(val)` guard before calling `.toFixed(1)`.

---

#### FINDING-FE-07: Magic Number Length Threshold Suppresses Short Line Clustering
- **Affected File**: `dashboard/frontend/src/utils/logClustering.ts` (line 448)
- **Issue**: `currentCluster.key === key && norm.length > 5` prevents clustering for normalized messages shorter than 6 characters (e.g., `"OK"`, `"Done"`, `"a.txt"`).
- **Remediation**: Allow clustering for identical keys regardless of length when `key` contains explicit action/profile tags, or lower threshold to `> 0`.

---

## 4. Detailed Architectural Findings by Severity (Pass 2: Pinia Stores & Polling Loops)

### 🔴 High Severity Findings

#### FINDING-FE-08: Review Session Destruction on Transient Network Glitch
- **Affected File**: `dashboard/frontend/src/stores/review.ts` (lines 56–60)
- **Code**:
  ```ts
  } catch (e: any) {
    error.value = e.message || 'Error fetching review session'
    session.value = null
  }
  ```
- **Root Cause**: `fetchActiveReview` unconditionally nullifies `session.value` whenever an API call fails or encounters a transient network timeout.
- **Impact**: In interactive sync review mode, an operator could have staged decisions on dozens of conflict candidates. A transient Wi-Fi blip or 504 gateway timeout from a slow background check destroys the local `session` state and resets the UI, losing all unsaved triage work.
- **Remediation**: Preserve existing `session.value` when an exception is caught in `fetchActiveReview`. Only clear `session.value` when the server explicitly returns `{ active: false }` or HTTP 404.

---

#### FINDING-FE-09: Unbounded Concurrent Polling Overlaps in Interval Timers
- **Affected Files**: `dashboard/frontend/src/stores/telemetry.ts` (lines 118–123), `dashboard/frontend/src/stores/queue.ts` (line 99), `dashboard/frontend/src/stores/bandwidth.ts` (lines 107–110)
- **Code**:
  ```ts
  pollTimer = setInterval(() => {
    fetchTelemetry()
    if (showDeletionsModal.value) {
      fetchPendingDeletions()
    }
  }, intervalMs)
  ```
- **Root Cause**: `setInterval` fires unconditionally every `intervalMs` (3s or 5s) without checking whether the previous asynchronous HTTP request is still in flight (`inFlight` guard).
- **Impact**: If the Go backend daemon is under heavy I/O load or network latency spikes (e.g. 4+ seconds), new requests fire before the previous one completes. This creates request pileups, thread pool starvation, and out-of-order state mutations in the client.
- **Remediation**: Implement a sequential chained timer pattern (`setTimeout` scheduled upon completion of the previous cycle) or guard each poll with `if (loading.value) return;`.
---

### 🟡 Medium Severity Findings

#### FINDING-FE-10: Event Listener Multiplication & Leaks in `app.ts:initPolling`
- **Affected File**: `dashboard/frontend/src/stores/app.ts` (lines 48–63)
- **Root Cause**: `initPolling()` attaches an anonymous `visibilitychange` callback to `document` without storing a reference or removing prior listeners:
  ```ts
  document.addEventListener('visibilitychange', () => { ... })
  ```
- **Impact**: If `initPolling()` is called on re-mount, during router navigation, or by tests, multiple identical listeners pile up on `document`, creating duplicate polling start/stop calls and memory leaks.
- **Remediation**: Guard listener registration with an `isVisibilityListenerAttached` flag or store the listener reference to detach before re-binding.

---

#### FINDING-FE-11: Raw `fetch()` Bypass in `explorer.ts` Due to Client `FormData` Incompatibility
- **Affected File**: `dashboard/frontend/src/stores/explorer.ts` (lines 167–173)
- **Root Cause**: `uploadFile` directly calls browser native `fetch()` instead of `api.post()`, manually hardcoding the `X-Dashboard-Request: 1` CSRF header because `api/client.ts` unconditionally converts bodies to `JSON.stringify(body)`.
- **Impact**: Violates DRY and single network gateway principles; any global error handling, logging, or token refresh logic added to `api/client.ts` is bypassed during file uploads.
- **Remediation**: Enhance `api/client.ts` `request()` to detect `FormData` or binary instances, omitting `Content-Type: application/json` and passing the raw body to `fetch()`.

---

#### FINDING-FE-12: Unbounded Cache Growth in `logs.ts:expandedClusters` and Storage Quota Risk in `dedupe.ts`
- **Affected Files**: `dashboard/frontend/src/stores/logs.ts` (line 33), `dashboard/frontend/src/stores/dedupe.ts` (lines 112–117)
- **Root Cause**: In `logs.ts`, `expandedClusters` accumulates cluster keys across all paginated views without eviction. In `dedupe.ts`, scan outputs of arbitrary size are written to `sessionStorage` via `JSON.stringify(data)`.
- **Impact**: For users with 50,000+ log lines, `expandedClusters` leaks memory over extended sessions. For large directory deduplication runs with hundreds of MBs of output, `sessionStorage` throws `QuotaExceededError`.
- **Remediation**: Reset or prune `expandedClusters` when changing log filter/pages. In `dedupe.ts`, store only essential collision metadata in `sessionStorage` or cap output string length.

---

### 🟢 Low Severity Findings

#### FINDING-FE-13: Unhandled Promise Rejection in Clipboard Operations
- **Affected File**: `dashboard/frontend/src/stores/audit.ts` (lines 93–100)
- **Issue**: `navigator.clipboard.writeText(hash).then(...)` lacks a `.catch(...)` handler. In non-HTTPS contexts or when clipboard permissions are denied, an unhandled promise rejection is thrown.
- **Remediation**: Add `.catch(() => { /* handle or notify user */ })` to clipboard operations.

---

#### FINDING-FE-14: Uncleaned `setTimeout` Timers on Action Feedback
- **Affected Files**: `dashboard/frontend/src/stores/remotes.ts` (lines 179, 300), `dashboard/frontend/src/stores/explorer.ts` (line 68)
- **Issue**: Temporary feedback timeouts (`setTimeout(..., 4000)`) update reactive store state without being tracked or cleared on unmount.
- **Remediation**: Store timer IDs and provide cleanup hooks or reset logic on navigation.

---

## 5. Detailed Architectural Findings by Severity (Pass 3: Dual-Pane Explorer, Dedupe & Composables)

### 🔴 High Severity Findings

#### FINDING-FE-15: Keyboard Shortcut Hijacking of Complex Form Controls & Dropdown Inputs
- **Affected File**: `dashboard/frontend/src/composables/useKeyboardShortcuts.ts` (lines 24–25, 92–135)
- **Code**:
  ```ts
  const tag = target?.tagName?.toLowerCase() || ''
  const isEditing = tag === 'input' || tag === 'textarea' || tag === 'select' || !!target?.isContentEditable
  ...
  // 1-5: Workspace View Navigation
  if (['1', '2', '3', '4', '5'].includes(e.key) && !e.ctrlKey && !e.metaKey && !e.altKey) {
    ...
    appStore.switchTab(targetTab)
  }
  ```
- **Root Cause**: `isEditing` checks only shallow HTML tag names (`input`, `textarea`, `select`). Non-native component controls (PrimeVue `Dropdown`, custom comboboxes, `InputNumber` wrappers, or filter boxes) render container elements like `<div role="combobox">` or `<div tabindex="0">`.
- **Impact**: While interacting with dropdown filters or keyboard-navigating options inside modals, pressing `1`, `2`, `3`, `4`, `5` or single-letter hotkeys (`C`, `N`, `R`, `L`) triggers `e.preventDefault()` and unexpectedly switches cockpit views or launches new modals, aborting the user's active form edits.
- **Remediation**: Use `target?.closest('input, textarea, select, [contenteditable="true"], [role="combobox"], [role="textbox"], .p-inputtext, .p-dropdown')` or check `e.composedPath()` to properly detect active input context.

---

#### FINDING-FE-16: Missing Client-Side Path Confinement & Traversal Sanitization in Directory Creation
- **Affected Files**: `dashboard/frontend/src/composables/useExplorerModals.ts` (line 155), `dashboard/frontend/src/components/ModalExplorerMkdir.vue` (line 85)
- **Code**:
  ```ts
  const base = mkdirTargetRemotePath.value
  const fullPath = base ? `${base.replace(/\/+$/, '')}/${dirName}` : dirName
  await explorerStore.createDirectory(mkdirTargetRemote.value, fullPath, activeProfile.value?.id)
  ```
- **Root Cause**: `dirName` is joined directly onto the current path without client-side checks for path traversal sequences (`..`), forward slashes (`/`), or backslashes (`\`).
- **Impact**: While the Go backend strictly enforces path jails on `local` paths, cloud storage remotes (e.g. S3, Drive, OneDrive) receive unconstrained paths that can inadvertently create deep recursive directories or escape the intended folder hierarchy.
- **Remediation**: Enforce client-side sanitization in `ModalExplorerMkdir.vue`: reject names containing `/`, `\`, or traversal segments `..`, and trim leading/trailing whitespace.

---

### 🟡 Medium Severity Findings

#### FINDING-FE-17: Cross-Pane Drag-and-Drop Payload Security & External Origin Trust
- **Affected Files**: `dashboard/frontend/src/components/explorer/ExplorerTable.vue` (lines 192–194), `dashboard/frontend/src/components/explorer/ExplorerPane.vue` (lines 292–296)
- **Code**:
  ```ts
  let payload = explorerStore.draggedPayload
  if (!payload && e.dataTransfer) {
    try {
      const raw = e.dataTransfer.getData('application/json')
      if (raw) payload = JSON.parse(raw)
    } catch (_) {}
  }
  ```
- **Root Cause**: If `explorerStore.draggedPayload` is missing, `ExplorerPane` parses untrusted JSON directly from `e.dataTransfer.getData('application/json')` without validating remote schema or origin.
- **Impact**: External browser drag events (e.g., from an attacker tab or untrusted desktop asset) could forge a drag payload to trigger transfer modals with malicious source or destination paths.
- **Remediation**: Restrict cross-pane drag operations strictly to the reactive `explorerStore.draggedPayload` reference and reject unverified `dataTransfer` payloads.

---

#### FINDING-FE-18: Direct Unhandled Clipboard Calls Bypassing `useClipboard` Composable
- **Affected Files**: `dashboard/frontend/src/composables/useExplorerModals.ts` (line 217), `dashboard/frontend/src/components/explorer/ExplorerPane.vue` (line 311)
- **Code**:
  ```ts
  navigator.clipboard.writeText(fullPath)
  ```
- **Root Cause**: Individual components bypass the centralized `useClipboard` composable and call `navigator.clipboard.writeText` without fallback or `.catch(...)` error handling.
- **Impact**: In non-secure contexts (HTTP) or when clipboard permissions are denied, an unhandled promise rejection occurs with zero user feedback.
- **Remediation**: Route all clipboard write operations through `useClipboard()`, ensuring `execCommand` fallback and error toast notifications.

---

### 🟢 Low Severity Findings

#### FINDING-FE-19: Fractional Byte Formatting & Negative Index Edge Condition
- **Affected File**: `dashboard/frontend/src/composables/useFormatters.ts` (lines 9–10)
- **Issue**: In `formatBytes(bytes)`, `Math.floor(Math.log(bytes) / Math.log(1024))` can yield negative values if `0 < bytes < 1`, potentially causing index underflow on the units array.
- **Remediation**: Wrap calculation in `Math.max(0, ...)` to ensure the index never drops below 0.

---

#### FINDING-FE-20: Redundant Type Declarations in Explorer Modules
- **Affected Files**: `dashboard/frontend/src/types/explorer.ts`, `dashboard/frontend/src/composables/useExplorerPanes.ts`
- **Issue**: Duplication of `CompareSelectItem` and breadcrumb structures between type definitions and composables.
- **Remediation**: Centralize interface declarations into `types/explorer.ts`.

---

## 6. Detailed Architectural Findings by Severity (Pass 4: High-Blast-Radius Workflows: Conflict FSM, Profiles, Remotes & Crypto)

### 🔴 High Severity Findings

#### FINDING-FE-21: Silent No-Op & Backend Rejection on Resync Fallback Items
- **Affected File**: `dashboard/frontend/src/components/ConflictReviewModal.vue` (lines 99–109)
- **Code**:
  ```ts
  if (list.length === 0 && telemetryStore.pendingDeletions?.files) {
    for (let i = 0; i < telemetryStore.pendingDeletions.files.length; i++) {
      const f = telemetryStore.pendingDeletions.files[i]
      list.push({
        id: `resync-file-${i}`,
        name: f.split('/').pop() || f,
        path: f,
        type: 'conflict',
      })
    }
  }
  ```
- **Root Cause**: When no active server review session exists, `resyncItems` synthesizes candidate entries using mock client-side IDs (`resync-file-0`, `resync-file-1`). When an operator attempts to triage these by clicking "Keep Local" or "Keep Remote", `stageCandidateDecision` invokes `reviewStore.stageDecision('conflict', id, decision)`.
- **Impact**: 
  1. If `reviewStore.session` is null, `stageDecision` exits early (`if (!session.value) return;`), failing completely silently with zero error notification or UI feedback.
  2. If a session is subsequently initialized, dispatching mock IDs (`resync-file-X`) causes the backend `/api/review/action` handler to fail with `candidate not found`.
- **Remediation**: Resync candidates must only be interactive when bound to legitimate server-issued candidate IDs from `/api/review/session`. Fallback synthesized items should render in a read-only informational state prompting the operator to initialize a formal review session.

---

#### FINDING-FE-22: Plaintext Secrets & Crypt Passwords Persisted in Component Memory
- **Affected Files**: `dashboard/frontend/src/components/ModalRemoteWizard.vue` (lines 40–55, 245–256), `dashboard/frontend/src/components/ModalCryptWrap.vue` (lines 200–215)
- **Code**:
  ```ts
  crypt_password: form.value.encryptRemote ? form.value.cryptPassword.trim() : undefined,
  crypt_password2: form.value.encryptRemote && form.value.cryptPassword2.trim() ? form.value.cryptPassword2.trim() : undefined,
  ```
- **Root Cause**: Encryption passwords (`cryptPassword`, `cryptPassword2`) and custom OAuth client secrets are held as plain strings in reactive `ref()` state and are not explicitly wiped upon modal dismount or unhandled errors.
- **Impact**: Raw credentials remain resident in browser client memory and can be extracted via DevTools extensions, heap dumps, or reactive state inspection tools.
- **Remediation**: Explicitly zero out password refs in `onUnmounted()` lifecycle hooks and immediately following successful API submission.

---

### 🟡 Medium Severity Findings

#### FINDING-FE-23: Missing Modal Dismissal & Hang on Cancelled OAuth Re-Authentication
- **Affected File**: `dashboard/frontend/src/components/ModalRemoteReconnect.vue` (lines 10–16)
- **Code**:
  ```ts
  async function handleCancel() {
    if (remotesStore.reconnectModal.remote) {
      await remotesStore.cancelReconnect(remotesStore.reconnectModal.remote)
    } else {
      await remotesStore.stopOAuth()
    }
  }
  ```
- **Root Cause**: When an operator clicks "Cancel Authorization", the abort call is dispatched to the backend, but `remotesStore.reconnectModal.show` is never set to `false`, leaving the modal open indefinitely in a ambiguous loading state.
- **Impact**: The user is unable to dismiss the dialog unless they manually click the generic modal close cross.
- **Remediation**: Close the modal or transition to a cleanly cancelled state in the finally block of `handleCancel()`.

---

#### FINDING-FE-24: Remote Deletion Omits Active Sync Profile Reference Safeguards
- **Affected File**: `dashboard/frontend/src/components/ModalRemoteDelete.vue` (lines 22–32)
- **Root Cause**: `ModalRemoteDelete.vue` checks downstream overlay remotes (Crypt/Hasher), but does not query `profilesStore.profiles` for active sync profiles configured with `remote === remote.name`.
- **Impact**: Deleting an underlying storage remote succeeds while active sync profiles referencing it continue to run on schedule, causing repeated recurring sync crashes and alert floods.
- **Remediation**: Enforce a pre-deletion check against `profilesStore.profiles`; list all bound profiles in `ModalRemoteDelete.vue` and require confirmation or profile retargeting prior to deletion.

---

### 🟢 Low Severity Findings

#### FINDING-FE-25: Glob Pattern Fragmentation on Comma-Delimited Excludes Input
- **Affected File**: `dashboard/frontend/src/components/profiles/ProfileFormTab.vue` (line 405)
- **Issue**: `excludeInput.split(',').map((s) => s.trim()).filter(Boolean)` splits on all commas. Complex rclone glob patterns containing brace expansion with commas (e.g., `*.{jpg,png}`) are split into invalid broken patterns (`*.{jpg` and `png}`).
- **Remediation**: Transition to tag-based chip input or newline-separated textarea for exclude patterns.

---

#### FINDING-FE-26: Conflict Review Dismissal Leaves FSM in Dangling REVIEW_REQUIRED State
- **Affected File**: `dashboard/frontend/src/components/ConflictReviewModal.vue` (lines 254–257)
- **Issue**: Dismissing `ConflictReviewModal.vue` closes the dialog without notifying `fsmStore`, leaving `fsmStore.currentState` in `REVIEW_REQUIRED` until the next full polling cycle.
- **Remediation**: Trigger an explicit FSM transition or review dismissal event on dialog close.

---

## 7. Detailed Architectural Findings by Severity (Pass 5: App Shell, Fleet, Telemetry, Audit & Final Synthesis)

### 🔴 High Severity Findings

#### FINDING-FE-27: Involuntary Global View Navigation on Any Log Click or Hotkey Step
- **Affected File**: `dashboard/frontend/src/components/LogDock.vue` (lines 356–370, 394–398)
- **Code**:
  ```ts
  function handleJump(path: string | null) {
    if (!path) return
    appStore.switchTab('explorer')
    explorerStore.jumpToPath(path)
  }

  function handleRowClick(log: LogEntry, idx: number) {
    selectedIdx.value = idx
    const path = getEntryPath(log)
    if (path) {
      handleJump(path)
    }
  }
  ```
- **Root Cause**: `handleRowClick` unconditionally invokes `handleJump()`, and stepping with `N`/`P` keys executes the same jump handler whenever an entry contains an associated file path.
- **Impact**: Operators monitoring sync progress in `ViewFleet` or inspecting `ViewTelemetry` who click a log row to copy text or step through entries are immediately and involuntarily navigated away from their active view to `ViewExplorer`.
- **Remediation**: Decouple row selection from navigation. Restrict navigation to an explicit action (e.g. an inline "Inspect in Explorer" icon button or double click).

---

### 🟡 Medium Severity Findings

#### FINDING-FE-28: Conflicting Dual Sources of Truth for Modal Visibility in App Root
- **Affected File**: `dashboard/frontend/src/App.vue` (lines 45–46, 118–128)
- **Code**:
  ```ts
  const showReviewModal = ref<boolean>(false)
  const showProfilesModal = ref<boolean>(false)
  ```
  ```html
  <ConflictReviewModal
    :visible="showReviewModal || reviewStore.modalOpen"
    @update:visible="(val) => { showReviewModal = val; reviewStore.modalOpen = val }"
  />
  ```
- **Root Cause**: Modal visibility state is split between local component refs in `App.vue` and Pinia store properties (`reviewStore.modalOpen`, `profilesStore.profileManagerOpen`). Different callers toggle different sources (e.g., `AppHeader` sets `showReviewModal = true`, while keyboard shortcuts call `reviewStore.openModal()`).
- **Impact**: Race conditions where closing the modal via store actions leaves the local ref `true` (or vice-versa), causing modals to fail to close or re-open unexpectedly.
- **Remediation**: Eliminate the local `showReviewModal` and `showProfilesModal` refs entirely; bind modal visibility exclusively to the Pinia stores as the single source of truth.

---

#### FINDING-FE-29: Direct Download Anchor Bypasses Centralized Network Security Layer
- **Affected File**: `dashboard/frontend/src/views/ViewAudit.vue` (lines 129–130)
- **Code**:
  ```html
  <a href="/api/audit/export?format=jsonl" download class="...">JSONL</a>
  <a href="/api/audit/export?format=csv" download class="...">CSV</a>
  ```
- **Root Cause**: Audit log export links invoke raw browser navigation bypassing `api/client.ts`.
- **Impact**: Requests cannot attach client headers or API tokens if authentication is enabled, and server errors result in silent downloads of empty or corrupt error payloads.
- **Remediation**: Route export downloads through `api/client.ts` to fetch as a `Blob` and create an authenticated object URL with error handling.

---

### 🟢 Low Severity Findings

#### FINDING-FE-30: Unguarded Duration Formatting on Uninitialized Metrics
- **Affected Files**: `dashboard/frontend/src/views/ViewFleet.vue`, `dashboard/frontend/src/views/ViewTelemetryLedger.vue`
- **Issue**: Invoking `.toFixed(1)` directly on optional `response_time_ms` fields without `Number.isFinite(...)` checks can render `"NaNms"` during engine startup.
- **Remediation**: Standardize duration and latency formatting through `useFormatters.ts`.

---
## 8. Consolidated Prioritized Remediation Roadmap

The 30 adversarial findings identified across Passes 1–5 are synthesized into 4 prioritized remediation waves:

### Wave 1: Critical Safety, State Loss & Security (High Priority)
1. **Prevent Review Session Wipeout (`FINDING-FE-08`)**: Make `review.ts:fetchActiveReview` non-destructive; retain in-memory review session on network error.
2. **Resync Fallback Black Hole (`FINDING-FE-21`)**: Prevent synthesized candidate IDs (`resync-file-X`) from triggering broken backend action requests; enforce server-issued IDs.
3. **Global Hotkey Input Hijacking (`FINDING-FE-15`)**: Check `isContentEditable` and form control roles in `useKeyboardShortcuts.ts` to prevent hijacking input in custom dropdowns.
4. **Filesystem Path Confinement (`FINDING-FE-16`)**: Validate and sanitize directory names client-side in `useExplorerModals.ts` and `ModalExplorerMkdir.vue`.
5. **Involuntary View Navigation (`FINDING-FE-27`)**: Decouple log row click/step from involuntary tab redirection in `LogDock.vue`.
6. **Secret Persistence in Memory (`FINDING-FE-22`)**: Clear plaintext passwords in `ModalRemoteWizard.vue` and `ModalCryptWrap.vue` on dismount.
7. **Type Contract Alignment (`FINDING-FE-01`, `FINDING-FE-07`)**: Synchronize Go `internal/models/` structs with TypeScript interfaces.
8. **Whitespace Truncation in Log Path Extraction (`FINDING-FE-02`)**: Fix regex pattern in `extractPathFromLogMsg`.

### Wave 2: Polling Storms, Connection Resilience & Event Safety (Medium Priority)
1. **In-Flight Guards on Polling Loops (`FINDING-FE-09`)**: Add `inFlight` flags to `telemetry.ts`, `queue.ts`, `bandwidth.ts`.
2. **Duplicate Visibility Listeners (`FINDING-FE-10`)**: Prevent listener accumulation in `app.ts`.
3. **Request Timeouts (`FINDING-FE-03`)**: Implement `AbortSignal.timeout(...)` in `api/client.ts`.
4. **Drag-and-Drop Safety (`FINDING-FE-17`)**: Validate transfer origin before parsing external JSON payloads in `ExplorerPane.vue`.
5. **Single Source of Truth for Modals (`FINDING-FE-28`)**: Eliminate split modal visibility refs in `App.vue`.
6. **Cascade Remote Deletion Warnings (`FINDING-FE-24`)**: Cross-reference active profiles before remote deletion in `ModalRemoteDelete.vue`.
7. **Safe Audit Export Downloads (`FINDING-FE-29`)**: Wrap audit downloads in `api/client.ts` with error handling.

### Wave 3: Deduplication & Architectural Polish (Low Priority)
1. **Interface Single Source of Truth (`FINDING-FE-06`, `FINDING-FE-20`)**: Deprecate handcrafted duplicate types in favor of `models.gen.ts`.
2. **Brace Expansion in Excludes (`FINDING-FE-25`)**: Fix glob splitting in `ProfileFormTab.vue`.
3. **Number & Duration Formatting (`FINDING-FE-19`, `FINDING-FE-30`)**: Standardize formatting with `useFormatters.ts`.
4. **FSM State Cleanliness (`FINDING-FE-26`)**: Emit explicit transition on review modal dismissal.

### Wave 4: Test Harness Expansion
1. Expand Vitest suite to cover `useKeyboardShortcuts.ts`, `useExplorerModals.ts`, and `stores/review.ts`.
2. Integrate frontend test stage (`npm --prefix dashboard/frontend test`) into `./scripts/check.sh` pre-commit pipeline.

---

## 9. Automated Regression Testing Architecture & Pre-Flight Integration (Option B)

To guarantee that the 30 adversarial findings documented in this audit cannot regress or reappear, the testing harness leverages Vitest 5.1+, `@vue/test-utils` 2.4+, and `happy-dom` in an in-memory execution tier running in under 2 seconds.

### 9.1 Multi-Tier Regression Testing Strategy

Every bug fix executed under the remediation waves must follow a strict **Test-First Regression Protocol**: write a targeted failing unit test in `*.test.ts` reproducing the failure scenario before modifying source code.

#### Tier 1: Pure Functions, Tokenizers & Formatters (`*.test.ts`)
*Zero-dependency, pure in-memory unit tests.*
- **`FINDING-FE-02` (Log Tokenizer Whitespace Truncation)**: In `src/utils/logClustering.test.ts`, assert that file tokens with spaces (`file="Budget 2026 Q4.xlsx"`, `path="/mnt/data/My Documents/file.pdf"`) extract the complete string without whitespace truncation.
- **`FINDING-FE-19` & `FINDING-FE-30` (Duration/Byte NaN Underflow)**: In `src/composables/useFormatters.test.ts`, assert `formatBytes(0.5)`, `formatBytes(0)`, `formatDuration(NaN)`, and `formatDuration(Infinity)` produce safe fallbacks (`0 B`, `--`) without NaN strings or negative index errors.
- **`FINDING-FE-25` (Glob Brace Expansion Splitting)**: In `src/composables/useProfileExcludes.test.ts`, assert patterns like `*.{jpg,png}` and `dir/{a,b}/file` preserve brace groups when parsed.

#### Tier 2: Pinia Stores, Polling Resilience & Lifecycles (`stores/*.test.ts`)
*Mocked HTTP boundary via `vi.stubGlobal('fetch', ...)` and fake timers.*
- **`FINDING-FE-08` (Review Session Retention on Network Errors)**: In `src/stores/review.test.ts`, populate an active session, simulate a 504 Gateway Timeout or network rejection on `fetchActiveReview()`, and assert that `reviewStore.session` remains retained in state rather than nullified.
- **`FINDING-FE-09` (In-Flight Polling Overlap Guards)**: In `src/stores/telemetry.test.ts`, advance fake timers (`vi.advanceTimersByTime(3000)`) while an asynchronous fetch is unresolved, asserting that duplicate concurrent requests are suppressed while `inFlight === true`.
- **`FINDING-FE-10` (Duplicate Visibility Listener Accumulation)**: In `src/stores/app.test.ts`, invoke `initPolling()` multiple times and verify that `document.addEventListener('visibilitychange')` is registered exactly once.
- **`FINDING-FE-03` (Client Request Timeout Enforcement)**: In `src/api/client.test.ts`, simulate a hung connection and verify rejection with an abort timeout error.

#### Tier 3: DOM Interactions, Modals & Hotkey Safety (`components/*.test.ts`)
*Simulated DOM events via `@vue/test-utils` and `happy-dom`.*
- **`FINDING-FE-15` (Hotkey Input Hijacking Guard)**: In `src/composables/useKeyboardShortcuts.test.ts`, mount a container containing `role="combobox"`, `role="textbox"`, `.p-inputtext`, and `contenteditable="true"`. Dispatch hotkeys `1–5` and `c, n, r, l`; assert that cockpit tab switching and modal dispatchers are not triggered.
- **`FINDING-FE-16` (Path Confinement in Directory Creation)**: In `src/components/ModalExplorerMkdir.test.ts`, attempt submission with `../../etc/passwd` and `sub/folder/name`; assert client-side validation rejection before any API dispatch.
- **`FINDING-FE-21` (Resync Synthetic Candidate ID Guard)**: In `src/components/ConflictReviewModal.test.ts`, mount modal with zero server session; assert fallback entries render read-only and clicking action buttons does not dispatch invalid `resync-file-X` IDs.
- **`FINDING-FE-27` (Log Dock Navigation Decoupling)**: In `src/components/LogDock.test.ts`, simulate row clicks and `N`/`P` stepping while `activeTab = 'fleet'`; assert `activeTab` remains `'fleet'` and does not navigate to `'explorer'`.
- **`FINDING-FE-22` (Crypt Password Memory Erasure)**: In `src/components/ModalCryptWrap.test.ts`, input password values, unmount component via `wrapper.unmount()`, and assert that password reactive state is zeroed.

#### Tier 4: Contract Fidelity & Type Guard Tests (Go AST + TypeScript)
- **`FINDING-FE-01` & `FINDING-FE-05` (Schema Drift Prevention)**: In `cmd/check/contracts.go`, verify that Go AST model changes automatically flag manual shadow types in `dashboard/frontend/src/types/models.ts` in addition to checking `models.gen.ts`.

---

### 9.2 Option B: Native Pre-Commit Quality Gate Integration (`check.sh`)

To enforce these automated regression tests during developer pre-commit validation without violating the **Zero-Node Invariant** for pure Go developers (mandated in `.clinerules` Section 2.1), the check engine integrates **Option B**:

1. **Dedicated CLI Stage (`./scripts/check.sh frontend` / `./scripts/check.sh vitest`)**:
   - Explicitly executes the Vitest unit test suite.
   - If `npm` is not in `$PATH` or `dashboard/frontend/node_modules/` is missing, returns an actionable error instructing the developer to install Node.js and run `npm install`.
2. **Opportunistic Quality Gate (`./scripts/check.sh all`)**:
   - `cmd/check` inspects the environment via `exec.LookPath("npm")` and verifies the presence of `dashboard/frontend/node_modules/`.
   - **If Node/npm and node_modules exist**: Executes Vitest as Stage 9 in ~500ms.
   - **If Node or node_modules is missing**: Emits an informative skip notice:
     `"Frontend Unit Tests (Vitest) (skipped: Node/npm not installed — preserving zero-node Go invariant)"`
     and passes the gate with 0 exit code.
3. **CI Pipeline Invariant**:
   - GitHub Actions CI environments install both Go and Node.js toolchains, ensuring that all PRs and master builds strictly validate 100% of both backend Go tests and frontend Vitest regression suites.






