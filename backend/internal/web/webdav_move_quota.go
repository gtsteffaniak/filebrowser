package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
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
	return copyMoveQuotaContext(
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
	), nil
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
