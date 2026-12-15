package models

// ResyncGateResponse is returned when a live --resync is intercepted by the service-layer safety gate.
type ResyncGateResponse struct {
	Status            string         `json:"status"` // "resync_preview_required" | "zero_delta_verified" | "success"
	ProfileID         string         `json:"profile_id"`
	ZeroDelta         bool           `json:"zero_delta"`                   // true when --resync --dry-run detected 0 differences
	ConfirmationToken string         `json:"confirmation_token,omitempty"` // 15-minute token issued on zero-delta or review approval
	ExpiresAt         string         `json:"expires_at,omitempty"`
	TTLSeconds        int            `json:"ttl_seconds,omitempty"`
	ChangesDetected   int            `json:"changes_detected"`
	Session           *ReviewSession `json:"session,omitempty"`
	Msg               string         `json:"msg"`
}

// IntegrityCheckRequest configures an asynchronous deep integrity verification run (operations/check).
type IntegrityCheckRequest struct {
	ProfileID string `json:"profile_id"`
	OneWay    bool   `json:"one_way,omitempty"`
	Download  bool   `json:"download,omitempty"` // byte-by-byte verification if true
	Force     bool   `json:"force,omitempty"`
}

// IntegrityCheckResult represents the outcome of an operations/check or cryptcheck job.
type IntegrityCheckResult struct {
	Status       string   `json:"status"` // "running" | "completed" | "failed"
	ProfileID    string   `json:"profile_id"`
	JobID        int      `json:"job_id"`
	IsCrypt      bool     `json:"is_crypt"`
	Checks       int      `json:"checks"`
	Differences  int      `json:"differences"`
	Errors       int      `json:"errors"`
	MissingOnSrc int      `json:"missing_on_src"`
	MissingOnDst int      `json:"missing_on_dst"`
	DiffFiles    []string `json:"diff_files,omitempty"`
	DurationSec  float64  `json:"duration_sec"`
	StartedAt    string   `json:"started_at"`
	CompletedAt  string   `json:"completed_at,omitempty"`
	AuditSeqID   int64    `json:"audit_seq_id,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// Clone returns a deep copy of the IntegrityCheckResult.
func (r *IntegrityCheckResult) Clone() *IntegrityCheckResult {
	if r == nil {
		return nil
	}
	cp := *r
	if r.DiffFiles != nil {
		cp.DiffFiles = make([]string, len(r.DiffFiles))
		copy(cp.DiffFiles, r.DiffFiles)
	}
	return &cp
}

// FilterRuleEntry represents a parsed filter/exclude/include directive.
type FilterRuleEntry struct {
	Raw      string `json:"raw"`
	Operator string `json:"operator"` // "+" (include), "-" (exclude), "!" (clear)
	Pattern  string `json:"pattern"`
	Line     int    `json:"line"`
	Valid    bool   `json:"valid"`
	Error    string `json:"error,omitempty"`
}

// FilterSimulationRequest specifies rules to simulate against a profile's local & remote trees.
type FilterSimulationRequest struct {
	ProfileID       string   `json:"profile_id,omitempty"`
	Remote          string   `json:"remote,omitempty"`
	RemotePath      string   `json:"remote_path,omitempty"`
	LocalPath       string   `json:"local_path,omitempty"`
	SubPath         string   `json:"sub_path,omitempty"`
	RemoteSide      bool     `json:"remote_side,omitempty"`
	ExcludePatterns []string `json:"exclude_patterns,omitempty"`
	FilterRules     []string `json:"filter_rules,omitempty"` // "+ *.jpg", "- *.tmp", etc.
}

// SimulatedFileEntry represents a single local or remote item evaluated against the filter rules.
type SimulatedFileEntry struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Side        string `json:"side"` // "local" | "remote"
	IsDir       bool   `json:"is_dir"`
	Size        int64  `json:"size,omitempty"`
	Status      string `json:"status"` // "INCLUDED" | "EXCLUDED" | "SKIPPED"
	MatchedRule string `json:"matched_rule,omitempty"`
}

// FilterSimulationResponse contains validation diagnostics and color-coded simulation results.
type FilterSimulationResponse struct {
	Status        string               `json:"status"`
	Valid         bool                 `json:"valid"`
	ParsedRules   []FilterRuleEntry    `json:"parsed_rules"`
	Items         []SimulatedFileEntry `json:"items"`
	IncludedCount int                  `json:"included_count"`
	ExcludedCount int                  `json:"excluded_count"`
	SkippedCount  int                  `json:"skipped_count"`
	Truncated     bool                 `json:"truncated,omitempty"`
	Partial       bool                 `json:"partial,omitempty"`
	ScopeNote     string               `json:"scope_note,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
	Error         string               `json:"error,omitempty"`
}
