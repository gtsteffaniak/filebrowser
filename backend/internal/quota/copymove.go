package quota

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

// CopyMoveContext describes a copy/move/rename admission check.
type CopyMoveContext struct {
	Principal       *users.User
	Action          string
	FromSourceName  string
	ToSourceName    string
	FromSourcePath  string
	ToSourcePath    string
	FromIndexPath   string
	ToIndexPath     string
	IsSrcDir        bool
	OverwriteBytes  int64
	ShareHash       string
	ShareLimitBytes int64
	SessionID       string
	// ItemLogical and ItemIndexed are measured sizes for the moved item, used when the index has no
	// rollup (for example a directory created moments ago). Each quota charges the one its meter uses.
	// They are only consulted when HasItemSizes is set.
	ItemLogical  int64
	ItemIndexed  int64
	HasItemSizes bool
}

// ReserveCopyMove reserves quota before a copy/move/rename.
func ReserveCopyMove(ctx CopyMoveContext) error {
	itemLogical, itemIndexed, ok := ctx.ItemLogical, ctx.ItemIndexed, ctx.HasItemSizes
	if !ok {
		// The index rollup has one size for every meter, so it stands in for both estimates.
		itemLogical, ok = state.IndexedPathBytes(ctx.FromSourceName, ctx.FromIndexPath, ctx.IsSrcDir)
		itemIndexed = itemLogical
	}
	if !ok {
		needsCharge := state.CopyMoveNeedsDestinationCharge(
			ctx.Principal,
			ctx.FromSourceName,
			ctx.ToSourceName,
			ctx.ToSourcePath,
			ctx.FromIndexPath,
			ctx.ToIndexPath,
			ctx.Action,
			ctx.ShareHash,
			ctx.ShareLimitBytes,
		)
		if !needsCharge {
			itemLogical, itemIndexed = 0, 0
		} else if state.HasApplicableQuotas(ctx.Principal, ctx.ToSourcePath, ctx.ToIndexPath, ctx.ShareHash, ctx.ShareLimitBytes) {
			return newError(CodeUsageUnknown, "", "", 0, 0, 0, "indexed size unavailable for quota check")
		} else {
			return nil
		}
	}
	checks := state.BuildCopyMoveReserveChecks(
		ctx.Principal,
		ctx.FromSourceName,
		ctx.ToSourceName,
		ctx.ToSourcePath,
		ctx.FromIndexPath,
		ctx.ToIndexPath,
		ctx.Action,
		itemLogical,
		itemIndexed,
		ctx.OverwriteBytes,
		ctx.OverwriteBytes,
		ctx.ShareHash,
		ctx.ShareLimitBytes,
	)
	if len(checks) == 0 {
		return nil
	}
	if err := state.ReserveQuota(ctx.SessionID, checks); err != nil {
		return mapReserveError(err, checks)
	}
	return nil
}

// CommitCopyMove commits reserved quota after a successful copy/move/rename.
func CommitCopyMove(sessionID string) error {
	return state.CommitQuota(sessionID, 0)
}

// ReserveChecks reserves pre-built checks, mapping failures into quota errors.
// Used by the copymove engine, which builds checks itself (per-meter credit, M8).
func ReserveChecks(sessionID string, checks []state.QuotaReserveCheck) error {
	if len(checks) == 0 {
		return nil
	}
	if err := state.ReserveQuota(sessionID, checks); err != nil {
		return mapReserveError(err, checks)
	}
	return nil
}

// CommitCopyMoveActual commits the post-execution measured bytes (net of overwrite
// credit) instead of the reserved bytes (M9 re-measure). Nets are signed: an item
// that shrank below its replacement credit decreases the counter.
func CommitCopyMoveActual(sessionID string, logicalActual, indexedActual int64) error {
	return state.CommitQuotaActual(sessionID, logicalActual, indexedActual)
}

// CommitCopyMoveActualPerQuota is CommitCopyMoveActual with per-quota logical
// overrides for folder quotas rooted at-or-below the destination (Round 4
// C4): those quotas reserved a whole-item upper bound but commit only the
// measured subtree bytes that landed under their root.
func CommitCopyMoveActualPerQuota(sessionID string, logicalActual, indexedActual int64, perQuota map[string]int64) error {
	return state.CommitQuotaActualPerQuota(sessionID, logicalActual, indexedActual, perQuota)
}

// ReleaseCopyMove releases quota reservation on failure.
func ReleaseCopyMove(sessionID string) {
	state.ReleaseQuota(sessionID)
}

// OverwriteBytesAtPath returns indexed bytes at dest when replacing an existing path.
func OverwriteBytesAtPath(sourceName, indexPath string, isDir bool) int64 {
	size, ok := state.IndexedPathBytes(sourceName, indexPath, isDir)
	if !ok {
		return 0
	}
	return size
}

// UsageUnknownError reports that a copy/move size could not be determined for quota admission.
func UsageUnknownError(message string) error {
	return newError(CodeUsageUnknown, "", "", 0, 0, 0, message)
}
