package transfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// DefaultDryRunTokenTTL is the lifetime of a single-use dry-run confirmation token.
const DefaultDryRunTokenTTL = 15 * time.Minute

// ValidateRequest validates operation, filesystem specs, remote paths, and exclude rules.
func ValidateRequest(req models.TransferRequest) error {
	if _, err := rcEndpointForOp(req.Operation); err != nil {
		return err
	}
	src := strings.TrimSpace(req.SrcFs)
	dst := strings.TrimSpace(req.DstFs)
	if src == "" || dst == "" {
		return fmt.Errorf("src_fs and dst_fs are required")
	}
	if strings.HasPrefix(src, "-") || strings.HasPrefix(dst, "-") {
		return fmt.Errorf("leading hyphens are forbidden in fs identifiers")
	}
	if req.Operation == models.TransferOpCopyFile || req.Operation == models.TransferOpMoveFile {
		if err := client.ValidateDestructivePath(src, strings.TrimSpace(req.SrcRemote)); err != nil {
			return fmt.Errorf("invalid src_remote: %w", err)
		}
		if err := client.ValidateDestructivePath(dst, strings.TrimSpace(req.DstRemote)); err != nil {
			return fmt.Errorf("invalid dst_remote: %w", err)
		}
	}
	for _, rule := range req.ExcludeRules {
		if strings.TrimSpace(rule) == "" || strings.ContainsAny(rule, "\r\n\x00") {
			return fmt.Errorf("exclude rules must be non-empty and must not contain control characters")
		}
	}
	return nil
}

// RequestFingerprint computes a deterministic SHA-256 hex digest binding
// operation, normalized source/destination specs, and sorted exclude rules.
func RequestFingerprint(req models.TransferRequest) string {
	excludes := make([]string, 0, len(req.ExcludeRules))
	for _, rule := range req.ExcludeRules {
		if trimmed := strings.TrimSpace(rule); trimmed != "" {
			excludes = append(excludes, trimmed)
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
