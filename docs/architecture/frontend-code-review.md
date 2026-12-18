# Bisync Hub Frontend — Adversarial Architectural Review & Quality Audit

**Review Date**: December 18, 2026  
**Toolchain**: Vue 3.5+ (SFC) | TypeScript 5.6+ | Pinia 2.2+ | PrimeVue 4.2+ | Tailwind CSS 3.4+ | Vitest 5.1+  
**Scope**: Cockpit Frontend (`dashboard/frontend/src/`, ~24.6k LOC across 119 files)  
**Audit Standard**: `.clinerules` Section 3 (Systematic Review, Quality Audit & Architecture Protocol)  

---

## 1. Executive Summary & Verdict

### **Verdict**: `CHANGES REQUESTED (PASS 1: CONTRACT DRIFT & TOKENIZER BUGS FOUND)`
*(Adversarial audit of Pass 1 (Batch A: Network Boundary, Pure Parsers & Type Contracts) identified 2 High Severity defects, 3 Medium Severity architectural discrepancies, and 2 Low Severity polish items.)*

The Bisync Hub frontend demonstrates strong architectural boundaries:
- **Centralized Network Dispatch**: `api/client.ts` strictly injects the `X-Dashboard-Request: 1` CSRF guard header on all mutating and read queries.
- **Pure-Function Parsers**: `utils/logClustering.ts` provides robust multi-format log parsing (structured JSON, legacy syslog, and wrapped Rclone RC messages) with zero DOM pollution.
- **Zero Runtime Dependencies**: The distribution artifact (`dashboard/frontend/dist/`) remains embedded in the static Go binary, preserving developer independence for Go contributors.

However, adversarial line-by-line inspection of the network boundary and type definitions exposed significant contract drift:
1. **Heuristic Conflict Contract Drift**: Go review engine (`internal/models/review.go`) serializes `evaluated_rules: []RuleResult` with `rule_name` and `risk`, whereas `types/models.ts` defines `rule_evaluations?: RuleResult[]` with `rule_id` and `risk_tier`.
2. **Silent Whitespace Truncation in Log Path Extraction**: `extractPathFromLogMsg` uses regex `[^"',\s]+` when parsing key-value entries (`file="..."`, `path="..."`). Paths with spaces (e.g. `file="Budget 2026.xlsx"`) are truncated to `"Budget"`.
3. **Provider Catalog Schema Divergence**: `types/remotes.ts` types `categories` as `Record<string, string[]>` and declares root-level `popular: string[]`, whereas the backend returns `categories: []string` and embeds `popular: bool` inside each item.
4. **Duplicate Shadowed Interfaces**: Multiple files (`models.ts`, `models.gen.ts`, `explorer.ts`, `queue.ts`) declare identical or conflicting interface names (`ActiveTransfer`, `FilePreviewResponse`, `CompareItemRequest`), risking import drift.

---

## 2. Systematic Review Checklist Audit

| Category | Checklist Item | Status | Evaluation |
| :--- | :--- | :---: | :--- |
| **Network & Security** | CSRF protection header `X-Dashboard-Request: 1` enforced | ✅ Pass | `request()` in `src/api/client.ts` unconditionally attaches the header. |
| | JSON content-type negotiation consistent | ⚠️ Advisory | Body serialization assumes JSON strings; passing `FormData` or binary payloads is not supported by `client.ts`. |
| | Network timeout / AbortSignal resilience | 🟡 Warning | `request()` lacks `AbortSignal.timeout(...)`; hung connections can freeze UI components indefinitely. |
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
*(Passes 2–5 findings will be appended sequentially in subsequent review iterations.)*

