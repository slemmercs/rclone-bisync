package classifier

import (
	"testing"

	"github.com/slemmercs/bisync-hub/internal/models"
)

func TestInferErrorSource_AllCategories(t *testing.T) {
	tests := []struct {
		name     string
		cat      Category
		expected models.ErrorSource
	}{
		{"unknown", CategoryUnknown, models.ErrorSourceUnknown},
		{"conflict", CategoryConflict, models.ErrorSourceUnknown},
		{"daemon_error", CategoryDaemonError, models.ErrorSourceRclone},
		{"resync_required", CategoryResyncRequired, models.ErrorSourceRclone},
		{"stale_lock", CategoryStaleLock, models.ErrorSourceRclone},
		{"no_listings", CategoryNoListings, models.ErrorSourceRclone},
		{"too_many_deletes", CategoryTooManyDeletes, models.ErrorSourceRclone},
		{"check_access_failed", CategoryCheckAccessFailed, models.ErrorSourceRclone},
		{"rate_limit", CategoryRateLimit, models.ErrorSourceRemote},
		{"permission", CategoryPermission, models.ErrorSourceRemote},
		{"network", CategoryNetwork, models.ErrorSourceRemote},
		{"disk_full", CategoryDiskFull, models.ErrorSourceLocalOS},
		{"unrecognized_future", Category("SOMETHING_NEW"), models.ErrorSourceUnknown},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := InferErrorSource(tc.cat)
			if got != tc.expected {
				t.Errorf("InferErrorSource(%q) = %q, want %q", tc.cat, got, tc.expected)
			}
		})
	}
}
