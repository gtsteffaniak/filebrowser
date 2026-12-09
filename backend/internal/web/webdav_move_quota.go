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

// webdavMoveAdmission holds a destination quota reservation taken before the WebDAV
// library runs. The library deletes an existing destination (RemoveAll) before it calls
// Rename, so the check has to happen first: otherwise a refused overwrite has already
// destroyed the destination. Rename commits the reservation on success; any path that
// returns without calling Rename releases it via releaseWebDAVMoveAdmission.
type webdavMoveAdmission struct {
	ctx     quota.CopyMoveContext
	oldPath string
	newPath string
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
// WebDAV-relative paths. It is the same computation Rename always used, factored out so the
// preflight and Rename agree on the accounting inputs.
func (ffs *filteredFileSystem) prepareMoveQuotaContext(oldPath, newPath string) (quota.CopyMoveContext, error) {
	srcIdx := indexing.GetIndex(ffs.source)
	if srcIdx == nil {
		return quota.CopyMoveContext{}, fmt.Errorf("source not found")
	}
	userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source)
	if scopeErr != nil {
		return quota.CopyMoveContext{}, scopeErr
	}
	fromScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(oldPath, "/"))
	toScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(newPath, "/"))
	realSrc, srcErr := srcIdx.GetRealPathForRemoval(userScope, fromScoped)
	if srcErr != nil {
		if errors.Is(srcErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, os.ErrPermission
		}
		return quota.CopyMoveContext{}, srcErr
	}
	isSrcDir := false
	if st, statErr := os.Lstat(realSrc); statErr == nil {
		isSrcDir = st.IsDir()
	}
	realDst, dstErr := srcIdx.GetRealPathForRemoval(userScope, toScoped)
	if dstErr != nil {
		if errors.Is(dstErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, os.ErrPermission
		}
		return quota.CopyMoveContext{}, dstErr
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
	// The index has no rollup for a directory created moments ago (MKCOL, then MOVE). Measure it
	// from the filesystem, but only when a quota applies and only for a bounded number of files.
	if isSrcDir && state.HasApplicableQuotas(quotaCtx.Principal, quotaCtx.ToSourcePath, quotaCtx.ToIndexPath, quotaCtx.ShareHash, quotaCtx.ShareLimitBytes) {
		if _, hasRollup := state.IndexedPathBytes(ffs.source, fromIndexPath, true); !hasRollup {
			measured, walkErr := measureDirectoryForMove(realSrc)
			if walkErr != nil {
				return quota.CopyMoveContext{}, walkErr
			}
			quotaCtx.ItemBytes = measured
			quotaCtx.HasItemBytes = true
		}
	}
	return quotaCtx, nil
}

// maxMoveMeasureEntries bounds the filesystem walk used to size a directory without a rollup.
const maxMoveMeasureEntries = 100000

// measureDirectoryForMove sums file sizes under realDir. It fails closed when the walk errors
// or exceeds maxMoveMeasureEntries, so quota admission never guesses.
func measureDirectoryForMove(realDir string) (int64, error) {
	var total int64
	entries := 0
	err := filepath.WalkDir(realDir, func(_ string, d fs.DirEntry, walkErr error) error {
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
		total += info.Size()
		return nil
	})
	if err != nil {
		if _, ok := quota.AsError(err); ok {
			return 0, err
		}
		return 0, quota.UsageUnknownError("directory size unavailable for quota check")
	}
	return total, nil
}

// preflightWebDAVMove reserves destination quota before the WebDAV library starts the MOVE.
// It returns a non-zero status only when the response has been fully handled (quota refused
// or a fail-closed error). A zero status means the library should continue.
func preflightWebDAVMove(w http.ResponseWriter, r *http.Request, ffs *filteredFileSystem, requestPath, prefix string) (int, error) {
	newPath, ok := webdavDestinationRequestPath(r, prefix)
	if !ok {
		return 0, nil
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
	quotaCtx, err := ffs.prepareMoveQuotaContext(oldPath, newPath)
	if err != nil {
		if _, ok := quota.AsError(err); ok {
			return renderQuotaError(w, r, err)
		}
		return ErrToStatus(err), err
	}
	if !state.HasApplicableQuotas(quotaCtx.Principal, quotaCtx.ToSourcePath, quotaCtx.ToIndexPath, quotaCtx.ShareHash, quotaCtx.ShareLimitBytes) {
		return 0, nil
	}
	if quotaErr := checkCopyMoveQuota(quotaCtx); quotaErr != nil {
		if _, ok := quota.AsError(quotaErr); ok {
			return renderQuotaError(w, r, quotaErr)
		}
		return http.StatusForbidden, os.ErrPermission
	}
	ffs.moveAdmission = &webdavMoveAdmission{
		ctx:     quotaCtx,
		oldPath: oldPath,
		newPath: newPath,
	}
	return 0, nil
}

// takeWebDAVMoveAdmission hands the preflight reservation to Rename. It always clears the
// field, and releases the reservation if it was taken for different paths than Rename sees.
func (ffs *filteredFileSystem) takeWebDAVMoveAdmission(oldPath, newPath string) *webdavMoveAdmission {
	adm := ffs.moveAdmission
	ffs.moveAdmission = nil
	if adm == nil {
		return nil
	}
	if adm.oldPath != path.Clean(oldPath) || adm.newPath != path.Clean(newPath) {
		releaseCopyMoveQuota(adm.ctx.SessionID)
		return nil
	}
	return adm
}

// releaseWebDAVMoveAdmission releases a preflight reservation that Rename never consumed.
// It is deferred by the MOVE handler, so it runs on every exit path.
func releaseWebDAVMoveAdmission(ffs *filteredFileSystem) {
	if ffs.moveAdmission == nil {
		return
	}
	releaseCopyMoveQuota(ffs.moveAdmission.ctx.SessionID)
	ffs.moveAdmission = nil
}

// logicalMoveBytes returns the logical size of a file or directory tree before it moves.
func logicalMoveBytes(realPath string, isDir bool) (int64, error) {
	if isDir {
		return measureDirectoryForMove(realPath)
	}
	st, err := os.Stat(realPath)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}
