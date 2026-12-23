package transfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/core/client"
	"github.com/slemmercs/rclone-bisync/internal/models"
)

// DefaultDryRunTokenTTL is the lifetime of a single-use dry-run confirmation token.
const DefaultDryRunTokenTTL = 15 * time.Minute

// RequestFingerprint computes a deterministic SHA-256 hex digest binding
// operation, normalized source/destination specs, and sorted exclude rules.
func RequestFingerprint(req models.TransferRequest) string {
	excludes := make([]string, len(req.ExcludeRules))
	copy(excludes, req.ExcludeRules)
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
		SrcRemote:    req.SrcRemote,
		DstRemote:    req.DstRemote,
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
