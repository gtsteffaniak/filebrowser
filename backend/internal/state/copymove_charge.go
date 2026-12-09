package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// copyMoveDestinationChargeProbe is a positive byte size used to detect whether any destination
// quota would reserve bytes for a copy/move. For moves, copyMoveItemDelta is zero when the source
// already lies under the quota root, independent of the item size. The probe is always evaluated
// without overwrite credit: the credit depends on the real item size, which is not known yet, so
// subtracting it from a one-byte probe would wrongly report that no charge is needed.
const copyMoveDestinationChargeProbe int64 = 1

// CopyMoveNeedsDestinationCharge reports whether any destination quota would take a positive byte
// reservation for this copy/move. When false, admission does not need a filesystem measurement:
// destination folder and scope meters add no bytes on an in-root rename/move, and index rollups (or
// zero size) are enough to build reserve checks. Overwrite credit is deliberately not an input; it
// is applied by BuildCopyMoveReserveChecks once the real item size is known.
// sourceName/sourcePath identify the DESTINATION source; fromSourceName identifies the SOURCE
// source, so a cross-source move never takes the in-root exemption and always needs sizing (M3).
func CopyMoveNeedsDestinationCharge(principal *users.User, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action, shareHash string, shareLimit int64) bool {
	if principal == nil {
		return false
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)
	principalID := principal.ID
	sameSource := fromSourceName == sourceName

	for _, fq := range ApplicableFolderQuotas(sourcePath, toIndexPath, principalID) {
		if copyMoveItemDelta(action, sameSource, fromIndexPath, fq.Path, copyMoveDestinationChargeProbe, 0) > 0 {
			return true
		}
	}

	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		scopePath := scopeIndexPath(principal, sourceName)
		if copyMoveItemDelta(action, sameSource, fromIndexPath, scopePath, copyMoveDestinationChargeProbe, 0) > 0 {
			return true
		}
	}

	// Nested accounted folder quotas at-or-below the destination (Round 4
	// C4) gain bytes whenever the item lands under their root. In-root
	// moves whose source already sits under the same quota root are
	// exempt — the engine skips their whole-item reserve for the same
	// reason (their bytes are already counted there and a reserve would
	// double-count). A move from elsewhere in the source lands new bytes
	// under the subfolder quota and still needs sizing.
	for _, fq := range NestedDestinationQuotas(principal, sourceName, sourcePath, toIndexPath) {
		if sameSource && action != "copy" && indexPathCovers(fq.Path, fromIndexPath) {
			continue
		}
		return true
	}

	return shareHash != "" && shareLimit > 0
}
