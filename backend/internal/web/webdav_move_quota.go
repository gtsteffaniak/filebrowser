package web

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	commonerrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// webdavMoveAdmission is everything a WebDAV MOVE needs from quota, decided before the WebDAV
// library starts. The library deletes an existing destination (RemoveAll) before it calls Rename,
// so the destination reservation and the source measurement must both happen here: once the
// destination is gone, a refusal or a failed measurement would lose data.
type webdavMoveAdmission struct {
	ctx      quota.CopyMoveContext
	reserved bool // a destination reservation is held for ctx.SessionID
	// debitSource is set when the move leaves an accounted quota root. moveOutBytes is the logical
	// size measured before the move.
	debitSource  bool
	moveOutBytes int64
	oldPath      string
	newPath      string
}

// webdavDestinationRequestPath extracts the WebDAV-relative destination path from the
// Destination header. It returns false when the header is missing or outside the prefix.
func webdavDestinationRequestPath(r *http.Request, prefix string) (string, bool) {
	raw := r.Header.Get("Destination")
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	rest, ok := strings.CutPrefix(u.Path, prefix)
	if !ok || (rest != "" && rest[0] != '/') {
		return "", false
	}
	rel := path.Clean("/" + rest)
	if rel == "/" {
		return "", false
	}
	return rel, true
}

// prepareMoveQuotaContext builds the copy/move quota context for a WebDAV move between two
// WebDAV-relative paths. It also returns the real source path. The preflight and the Rename
// fallback both use it.
func (ffs *filteredFileSystem) prepareMoveQuotaContext(oldPath, newPath string) (quota.CopyMoveContext, string, error) {
	srcIdx := indexing.GetIndex(ffs.source)
	if srcIdx == nil {
		return quota.CopyMoveContext{}, "", fmt.Errorf("source not found")
	}
	userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source)
	if scopeErr != nil {
		return quota.CopyMoveContext{}, "", scopeErr
	}
	fromScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(oldPath, "/"))
	toScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(newPath, "/"))
	realSrc, srcErr := srcIdx.GetRealPathForRemoval(userScope, fromScoped)
	if srcErr != nil {
		if errors.Is(srcErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, "", os.ErrPermission
		}
		return quota.CopyMoveContext{}, "", srcErr
	}
	isSrcDir := false
	if st, statErr := os.Lstat(realSrc); statErr == nil {
		isSrcDir = st.IsDir()
	}
	realDst, dstErr := srcIdx.GetRealPathForRemoval(userScope, toScoped)
	if dstErr != nil {
		if errors.Is(dstErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, "", os.ErrPermission
		}
		return quota.CopyMoveContext{}, "", dstErr
	}
	dstIsDir := isSrcDir
	if st, statErr := os.Stat(realDst); statErr == nil {
		dstIsDir = st.IsDir()
	}
	// MakeIndexPath expects absolute filesystem paths under the source root, not index-relative strings.
	fromIndexPath := srcIdx.MakeIndexPath(realSrc, isSrcDir).String()
	toIndexPath := srcIdx.MakeIndexPath(realDst, dstIsDir).String()

	sourcePath := srcIdx.Path
	if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
		sourcePath = sourceInfo.Path
	}
	// Overwrite credit is deliberately zero: the destination is still counted while the
	// reservation is held, and the library's RemoveAll later releases it through the normal
	// delete accounting. This never over-admits and never leaves counters wrong if Rename fails.
	quotaCtx := copyMoveQuotaContext(
		&Context{User: ffs.user},
		"move",
		ffs.source,
		ffs.source,
		sourcePath,
		sourcePath,
		fromIndexPath,
		toIndexPath,
		isSrcDir,
		0,
		newQuotaSessionID(),
	)
	// When a destination quota would gain bytes, admission uses filesystem measurements rather than
	// index rollups. In-root renames skip the walk (CopyMoveNeedsDestinationCharge). Otherwise a
	// rollup holds one value, so it cannot give both logical and indexed charges; it can also be
	// missing or stale. Walks are bounded by maxMoveMeasureEntries.
	if state.CopyMoveNeedsDestinationCharge(quotaCtx.Principal, quotaCtx.FromSourceName, ffs.source, quotaCtx.ToSourcePath, quotaCtx.FromIndexPath, quotaCtx.ToIndexPath, quotaCtx.Action, quotaCtx.ShareHash, quotaCtx.ShareLimitBytes) {
		logical, indexed, measureErr := measureMoveItem(realSrc, isSrcDir, srcIdx.Config.UseLogicalSize)
		if measureErr != nil {
			return quota.CopyMoveContext{}, "", measureErr
		}
		quotaCtx.ItemLogical = logical
		quotaCtx.ItemIndexed = indexed
		quotaCtx.HasItemSizes = true
	}
	return quotaCtx, realSrc, nil
}

// maxMoveMeasureEntries bounds the filesystem walk used to size a directory.
// It is a variable so tests can lower it instead of creating more than 100000 files.
var maxMoveMeasureEntries = 100000

// measureMoveItem returns the logical and indexed size of a file or directory tree. Logical is the
// byte sum. Indexed is what the index charges per file (indexing.FileDiskUsage: allocated blocks on
// Unix, or 4 KiB rounding on Windows, or logical length when the index uses logical size).
// Empty directories measure as zero. It fails closed when the walk errors or exceeds maxMoveMeasureEntries.
func measureMoveItem(realPath string, isDir, useLogicalSize bool) (logical int64, indexed int64, err error) {
	if !isDir {
		st, statErr := os.Stat(realPath)
		if statErr != nil {
			return 0, 0, statErr
		}
		return st.Size(), indexing.FileDiskUsage(st, realPath, useLogicalSize), nil
	}
	entries := 0
	err = filepath.WalkDir(realPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		entries++
		if entries > maxMoveMeasureEntries {
			return quota.UsageUnknownError("directory too large to measure for quota check")
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		logical += info.Size()
		indexed += indexing.FileDiskUsage(info, p, useLogicalSize)
		return nil
	})
	if err != nil {
		if _, ok := quota.AsError(err); ok {
			return 0, 0, err
		}
		return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
	}
	return logical, indexed, nil
}

// sourceUsesLogicalSize reports whether the source index sizes files by logical length.
func (ffs *filteredFileSystem) sourceUsesLogicalSize() bool {
	idx := indexing.GetIndex(ffs.source)
	return idx == nil || idx.Config.UseLogicalSize
}

// preflightWebDAVMove runs before the WebDAV library starts a MOVE. It decides admission for the
// destination quota and measures the source for any source-folder debit, so a refusal or a failed
// measurement happens before the library deletes an overwritten destination. A non-zero status means
// the response is handled; a zero status lets the library continue.
func preflightWebDAVMove(w http.ResponseWriter, r *http.Request, ffs *filteredFileSystem, requestPath, prefix string) (int, error) {
	if r.Header.Get("Destination") == "" {
		// No destination: let the library answer with its own 400.
		return 0, nil
	}
	newPath, ok := webdavDestinationRequestPath(r, prefix)
	if !ok {
		// A destination outside the prefix would be trimmed by the library into a different path, and
		// with Overwrite: T it could delete an existing file before any admission. Refuse it here.
		return http.StatusBadGateway, errors.New("destination is outside the WebDAV prefix")
	}
	oldPath := path.Clean("/" + strings.TrimPrefix(requestPath, "/"))
	// A missing or inaccessible source is reported by the library itself (404/403) before it
	// deletes anything, so there is nothing to admit.
	if _, err := ffs.Stat(r.Context(), oldPath); err != nil {
		return 0, nil
	}
	// With Overwrite: F the library returns 412 for an existing destination without deleting
	// or renaming anything, so the precondition must win over the quota answer.
	if r.Header.Get("Overwrite") == "F" {
		if _, err := ffs.fs.Stat(r.Context(), newPath); err == nil {
			return 0, nil
		}
	}
	quotaCtx, realSrc, err := ffs.prepareMoveQuotaContext(oldPath, newPath)
	if err != nil {
		if _, ok := quota.AsError(err); ok {
			return renderQuotaError(w, r, err)
		}
		return ErrToStatus(err), err
	}

	destApplies := state.HasApplicableQuotas(quotaCtx.Principal, quotaCtx.ToSourcePath, quotaCtx.ToIndexPath, quotaCtx.ShareHash, quotaCtx.ShareLimitBytes)
	debit := state.CopyMoveNeedsSourceDebit(ffs.user, ffs.source, quotaCtx.FromSourcePath, ffs.source, quotaCtx.FromIndexPath, quotaCtx.ToIndexPath, quotaCtx.Action)
	if !destApplies && !debit {
		return 0, nil
	}

	adm := &webdavMoveAdmission{ctx: quotaCtx, oldPath: oldPath, newPath: newPath}
	// Measure before reserving: if this fails, nothing is reserved and nothing is deleted yet.
	if debit {
		logical, _, measureErr := measureMoveItem(realSrc, quotaCtx.IsSrcDir, ffs.sourceUsesLogicalSize())
		if measureErr != nil {
			if _, ok := quota.AsError(measureErr); ok {
				return renderQuotaError(w, r, measureErr)
			}
			return ErrToStatus(measureErr), measureErr
		}
		adm.debitSource = true
		adm.moveOutBytes = logical
	}
	if destApplies {
		if quotaErr := checkCopyMoveQuota(quotaCtx); quotaErr != nil {
			if _, ok := quota.AsError(quotaErr); ok {
				return renderQuotaError(w, r, quotaErr)
			}
			return http.StatusForbidden, os.ErrPermission
		}
		adm.reserved = true
	}
	ffs.moveAdmission = adm
	return 0, nil
}

// takeWebDAVMoveAdmission hands the preflight admission to Rename. It always clears the field, and
// releases the reservation if it was taken for different paths than Rename sees.
func (ffs *filteredFileSystem) takeWebDAVMoveAdmission(oldPath, newPath string) *webdavMoveAdmission {
	adm := ffs.moveAdmission
	ffs.moveAdmission = nil
	if adm == nil {
		return nil
	}
	if adm.oldPath != path.Clean(oldPath) || adm.newPath != path.Clean(newPath) {
		releaseWebDAVAdmissionReservation(adm)
		return nil
	}
	return adm
}

// releaseWebDAVMoveAdmission releases a preflight admission that Rename never consumed.
// It is deferred by the MOVE handler, so it runs on every exit path.
func releaseWebDAVMoveAdmission(ffs *filteredFileSystem) {
	if ffs.moveAdmission == nil {
		return
	}
	releaseWebDAVAdmissionReservation(ffs.moveAdmission)
	ffs.moveAdmission = nil
}

func releaseWebDAVAdmissionReservation(adm *webdavMoveAdmission) {
	if adm.reserved {
		releaseCopyMoveQuota(adm.ctx.SessionID)
	}
}

// measureMoveSourceBytes returns the logical size of the source before it moves. It is used by the
// Rename fallback, which runs only when preflight did not measure the source.
func (ffs *filteredFileSystem) measureMoveSourceBytes(realSrc string, isDir bool) (int64, error) {
	logical, _, err := measureMoveItem(realSrc, isDir, ffs.sourceUsesLogicalSize())
	return logical, err
}
