package classifier

import "github.com/slemmercs/bisync-hub/internal/models"

// InferErrorSource maps a classified error Category to its responsible fault domain.
func InferErrorSource(cat Category) models.ErrorSource {
	switch cat {
	case CategoryDaemonError,
		CategoryResyncRequired,
		CategoryStaleLock,
		CategoryNoListings,
		CategoryTooManyDeletes,
		CategoryCheckAccessFailed:
		return models.ErrorSourceRclone
	case CategoryRateLimit,
		CategoryPermission,
		CategoryNetwork:
		return models.ErrorSourceRemote
	case CategoryDiskFull:
		return models.ErrorSourceLocalOS
	case CategoryConflict,
		CategoryUnknown:
		return models.ErrorSourceUnknown
	default:
		return models.ErrorSourceUnknown
	}
}
