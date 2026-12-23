package transfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/core/pathguard"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

type ProfileSnapshot struct {
	ID        string
	Name      string
	LocalPath string
	State     string
}

type ProfileInspector interface {
	ListProfileSnapshots() []ProfileSnapshot
}

type AuditRecorder func(action audit.Action, actor string, details map[string]any)

// DefaultDryRunTokenTTL is the lifetime of a single-use dry-run confirmation token.
const DefaultDryRunTokenTTL = 15 * time.Minute

var sensitiveControlFiles = map[string]bool{
	"rclone.conf":    true,
	"bisync.env":     true,
	"rc-secrets.env": true,
	"audit.db":       true,
	"transfers.db":   true,
}

// NormalizeExcludeRules returns a new slice with trimmed exclude rules.
func NormalizeExcludeRules(rules []string) []string {
	if len(rules) == 0 {
		return nil
	}
	out := make([]string, 0, len(rules))
	for _, rule := range rules {
		out = append(out, strings.TrimSpace(rule))
	}
	return out
}

func validateFsSpec(label, raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fmt.Errorf("src_fs and dst_fs are required")
	}
	if strings.ContainsAny(s, "\r\n\x00") {
		return fmt.Errorf("%s must not contain control characters", label)
	}
	if strings.HasPrefix(s, "-") {
		return fmt.Errorf("leading hyphens are forbidden in fs identifiers")
	}
	// Reject rclone on-the-fly connection strings (e.g. ":local:/etc", ":s3,endpoint=...:").
	if strings.HasPrefix(s, ":") {
		return fmt.Errorf("connection-string syntax is forbidden in %s", label)
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(strings.TrimRight(s, "/\\"), "\\", "/")))
	if sensitiveControlFiles[base] {
		return fmt.Errorf("%s must not reference sensitive control-plane file %q", label, base)
	}
	return nil
}

func validateRemoteTarget(label, fsSpec, remote string) error {
	trimmed := strings.TrimSpace(remote)
	if err := client.ValidateDestructivePath(fsSpec, trimmed); err != nil {
		return fmt.Errorf("invalid %s: %w", label, err)
	}
	base := path.Base(strings.Trim(trimmed, "/"))
	if base == "RCLONE_TEST" {
		return fmt.Errorf("%s must not target canary file RCLONE_TEST", label)
	}
	if sensitiveControlFiles[strings.ToLower(base)] {
		return fmt.Errorf("%s must not target sensitive control-plane file %q", label, base)
	}
	return nil
}

// ValidateRequest validates operation, filesystem specs, remote paths, and exclude rules.
func ValidateRequest(req models.TransferRequest) error {
	if _, err := rcEndpointForOp(req.Operation); err != nil {
		return err
	}
	if err := validateFsSpec("src_fs", req.SrcFs); err != nil {
		return err
	}
	if err := validateFsSpec("dst_fs", req.DstFs); err != nil {
		return err
	}
	src := strings.TrimSpace(req.SrcFs)
	dst := strings.TrimSpace(req.DstFs)
	if req.Operation == models.TransferOpCopyFile || req.Operation == models.TransferOpMoveFile {
		if err := validateRemoteTarget("src_remote", src, req.SrcRemote); err != nil {
			return err
		}
		if err := validateRemoteTarget("dst_remote", dst, req.DstRemote); err != nil {
			return err
		}
	}
	for _, rule := range req.ExcludeRules {
		if strings.TrimSpace(rule) == "" || strings.ContainsAny(rule, "\r\n\x00") {
			return fmt.Errorf("exclude rules must be non-empty and must not contain control characters")
		}
	}
	return nil
}

// ValidatePathPolicy enforces protected control-plane directory rejection and
// optional allowed-local-root confinement on local src_fs and dst_fs values.
func ValidatePathPolicy(req models.TransferRequest, protectedDirs, allowedRoots []string) error {
	if err := pathguard.ValidateLocalPathPolicy(req.SrcFs, protectedDirs, allowedRoots); err != nil {
		return fmt.Errorf("src_fs rejected: %w", err)
	}
	if err := pathguard.ValidateLocalPathPolicy(req.DstFs, protectedDirs, allowedRoots); err != nil {
		return fmt.Errorf("dst_fs rejected: %w", err)
	}
	return nil
}

// RequestFingerprint computes a deterministic SHA-256 hex digest binding
// operation, normalized source/destination specs, and sorted exclude rules.
func RequestFingerprint(req models.TransferRequest) string {
	excludes := make([]string, 0, len(req.ExcludeRules))
	for _, rule := range NormalizeExcludeRules(req.ExcludeRules) {
		if rule != "" {
			excludes = append(excludes, rule)
		}
	}
	sort.Strings(excludes)

	canonical, _ := json.Marshal(struct {
		Operation    models.TransferOperation `json:"operation"`
		SrcFs        string                   `json:"src_fs"`
		DstFs        string                   `json:"dst_fs"`
		SrcRemote    string                   `json:"src_remote,omitempty"`
		DstRemote    string                   `json:"dst_remote,omitempty"`
		ExcludeRules []string                 `json:"exclude_rules,omitempty"`
	}{
		Operation:    req.Operation,
		SrcFs:        client.NormalizeFs(req.SrcFs),
		DstFs:        client.NormalizeFs(req.DstFs),
		SrcRemote:    strings.TrimSpace(req.SrcRemote),
		DstRemote:    strings.TrimSpace(req.DstRemote),
		ExcludeRules: excludes,
	})
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func countsFromStats(st models.TransferJobStats) models.TransferPreviewCounts {
	return models.TransferPreviewCounts{
		TotalBytes:      st.TotalBytes,
		TotalTransfers:  st.TotalTransfers,
		Deletes:         st.Deletes,
		DeletedDirs:     st.DeletedDirs,
		Renames:         st.Renames,
		ServerSideMoves: st.ServerSideMoves,
		Listed:          st.Listed,
	}
}
