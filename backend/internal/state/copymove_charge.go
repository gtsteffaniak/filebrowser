package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// copyMoveDestinationChargeProbe is a positive byte size used to detect whether any destination
// quota would reserve bytes for a copy/move. For moves, copyMoveItemDelta is zero when the source
// already lies under the quota root, independent of the item size.
const copyMoveDestinationChargeProbe int64 = 1

// CopyMoveNeedsDestinationCharge reports whether any destination quota would take a positive byte
// reservation for this copy/move. When false, admission does not need a filesystem measurement:
// destination folder and scope meters add no bytes on an in-root rename/move, and index rollups (or
// zero size) are enough to build reserve checks.
func CopyMoveNeedsDestinationCharge(principal *users.User, sourceName, sourcePath, fromIndexPath, toIndexPath, action, shareHash string, shareLimit, overwrite int64) bool {
	if principal == nil {
		return false
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)
	principalID := principal.ID

	for _, fq := range ApplicableFolderQuotas(sourcePath, toIndexPath, principalID) {
		if copyMoveItemDelta(action, fromIndexPath, fq.Path, copyMoveDestinationChargeProbe, overwrite) > 0 {
			return true
		}
	}

	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		scopePath := scopeIndexPath(principal, sourceName)
		if copyMoveItemDelta(action, fromIndexPath, scopePath, copyMoveDestinationChargeProbe, overwrite) > 0 {
			return true
		}
	}

	if shareHash != "" && shareLimit > 0 {
		delta := copyMoveDestinationChargeProbe
		if overwrite > 0 {
			delta = copyMoveDestinationChargeProbe - overwrite
		}
		if delta > 0 {
			return true
		}
	}
	return false
}