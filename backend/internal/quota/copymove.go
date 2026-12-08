package quota

import (
	"os"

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
	RealFromPath    string
	RealToPath      string
	IsSrcDir        bool
	DestExists      bool
	OverwriteBytes  int64 // deprecated: prefer RealToPath + DestExists
	ShareHash       string
	ShareLimitBytes int64
	SessionID       string
	LogicalSize     int64
	IndexedSize     int64
	OverwriteLogical int64
	OverwriteIndexed int64
	SizesResolved   bool
	Reserved        bool
}

// NeedsCopyMoveSizing reports whether item sizes must be resolved for this operation.
func NeedsCopyMoveSizing(ctx CopyMoveContext) bool {
	if ctx.Action == "copy" {
		return state.HasApplicableQuotas(ctx.Principal, ctx.ToSourcePath, ctx.ToIndexPath, ctx.ShareHash, ctx.ShareLimitBytes)
	}
	if ctx.Action == "move" || ctx.Action == "rename" {
		if state.HasApplicableQuotas(ctx.Principal, ctx.ToSourcePath, ctx.ToIndexPath, ctx.ShareHash, ctx.ShareLimitBytes) {
			return true
		}
		return state.CopyMoveNeedsSourceDebit(ctx.Principal, ctx.FromSourceName, ctx.ToSourcePath, ctx.FromIndexPath, ctx.ToIndexPath, ctx.Action)
	}
	return false
}

// NeedsCopyMovePostCommit reports whether commit should run after a successful copy/move/rename.
func NeedsCopyMovePostCommit(ctx CopyMoveContext) bool {
	return NeedsCopyMoveSizing(ctx)
}

// PrepareCopyMoveSizes resolves logical and indexed sizes when quota accounting needs them.
func PrepareCopyMoveSizes(ctx *CopyMoveContext) error {
	if ctx == nil || ctx.SizesResolved {
		return nil
	}
	ctx.SizesResolved = true
	if !NeedsCopyMoveSizing(*ctx) {
		return nil
	}
	needsReserve := state.HasApplicableQuotas(ctx.Principal, ctx.ToSourcePath, ctx.ToIndexPath, ctx.ShareHash, ctx.ShareLimitBytes)
	logicalSize, indexedSize, ok := state.CopyMovePathSizes(ctx.FromSourceName, ctx.FromIndexPath, ctx.RealFromPath, ctx.IsSrcDir)
	if !ok && needsReserve {
		return newError(CodeUsageUnknown, "", "", 0, 0, 0, "indexed size unavailable for quota check")
	}
	ctx.LogicalSize = logicalSize
	ctx.IndexedSize = indexedSize
	if needsReserve && ctx.DestExists && ctx.RealToPath != "" {
		dstDir := ctx.IsSrcDir
		if st, err := os.Stat(ctx.RealToPath); err == nil {
			dstDir = st.IsDir()
		}
		overwriteLogical, overwriteIndexed, _ := state.CopyMovePathSizes(ctx.ToSourceName, ctx.ToIndexPath, ctx.RealToPath, dstDir)
		ctx.OverwriteLogical = overwriteLogical
		ctx.OverwriteIndexed = overwriteIndexed
	} else if needsReserve && ctx.OverwriteBytes > 0 {
		ctx.OverwriteLogical = ctx.OverwriteBytes
		ctx.OverwriteIndexed = ctx.OverwriteBytes
	}
	return nil
}

// ReserveCopyMove reserves quota before a copy/move/rename.
func ReserveCopyMove(ctx *CopyMoveContext) error {
	if ctx == nil {
		return nil
	}
	if err := PrepareCopyMoveSizes(ctx); err != nil {
		return err
	}
	if !state.HasApplicableQuotas(ctx.Principal, ctx.ToSourcePath, ctx.ToIndexPath, ctx.ShareHash, ctx.ShareLimitBytes) {
		return nil
	}
	checks := state.BuildCopyMoveReserveChecks(
		ctx.Principal,
		ctx.ToSourceName,
		ctx.ToSourcePath,
		ctx.FromIndexPath,
		ctx.ToIndexPath,
		ctx.Action,
		ctx.LogicalSize,
		ctx.IndexedSize,
		ctx.OverwriteLogical,
		ctx.OverwriteIndexed,
		ctx.ShareHash,
		ctx.ShareLimitBytes,
	)
	if len(checks) == 0 {
		return nil
	}
	if err := state.ReserveQuota(ctx.SessionID, checks); err != nil {
		return mapReserveError(err, checks)
	}
	ctx.Reserved = true
	return nil
}

// CommitCopyMove commits reserved quota after a successful copy/move/rename.
func CommitCopyMove(ctx *CopyMoveContext) error {
	if ctx == nil || !NeedsCopyMovePostCommit(*ctx) {
		return nil
	}
	if err := state.CommitQuota(ctx.SessionID, 0); err != nil {
		return err
	}
	itemLogicalSize := ctx.LogicalSize
	if itemLogicalSize <= 0 {
		return nil
	}
	return state.ApplyCopyMoveSourceDebit(ctx.Principal, ctx.FromSourceName, ctx.ToSourcePath, ctx.FromIndexPath, ctx.ToIndexPath, ctx.Action, ctx.ShareHash, itemLogicalSize)
}

// ReleaseCopyMove releases quota reservation on failure.
func ReleaseCopyMove(sessionID string) {
	state.ReleaseQuota(sessionID)
}

// OverwriteBytesAtPath returns replacement bytes at dest when replacing an existing path.
func OverwriteBytesAtPath(sourceName, indexPath string, isDir bool) int64 {
	return OverwriteBytesAtRealPath(sourceName, indexPath, "", isDir)
}

// OverwriteBytesAtRealPath returns logical replacement bytes using the real filesystem path when set.
func OverwriteBytesAtRealPath(sourceName, indexPath, realPath string, isDir bool) int64 {
	if realPath != "" {
		return state.OverwriteBytesForPath(sourceName, indexPath, realPath, isDir)
	}
	size, ok := state.IndexedPathBytes(sourceName, indexPath, isDir)
	if !ok {
		return 0
	}
	return size
}