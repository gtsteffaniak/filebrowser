package web

import (
	"context"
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

type webdavMoveAdmission struct {
	ctx                 quota.CopyMoveContext
	skipRemoveQuotaPath string
	oldPath             string
	newPath             string
}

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

func canonicalWebDAVPath(ctx context.Context, ffs *filteredFileSystem, p string) string {
	p = path.Clean("/" + strings.TrimPrefix(p, "/"))
	if p == "/" {
		return p
	}
	trimmed := strings.TrimSuffix(p, "/")
	if st, err := ffs.fs.Stat(ctx, trimmed); err == nil && !st.IsDir() {
		return trimmed
	}
	return p
}

func (ffs *filteredFileSystem) prepareMoveQuotaContext(oldPath, newPath string) (quota.CopyMoveContext, bool, error) {
	oldPath = canonicalWebDAVPath(context.Background(), ffs, oldPath)
	newPath = canonicalWebDAVPath(context.Background(), ffs, newPath)
	skipCopyMoveQuota := ffs.skipRenameActivityFrom != "" && oldPath == ffs.skipRenameActivityFrom
	if skipCopyMoveQuota {
		return quota.CopyMoveContext{}, true, nil
	}
	srcIdx := indexing.GetIndex(ffs.source)
	if srcIdx == nil {
		return quota.CopyMoveContext{}, false, errSourceNotFound
	}
	userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source)
	if scopeErr != nil {
		return quota.CopyMoveContext{}, false, scopeErr
	}
	fromScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(oldPath, "/"))
	toScoped := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(newPath, "/"))
	realSrc, srcErr := srcIdx.GetRealPathForRemoval(userScope, fromScoped)
	if srcErr != nil {
		if errors.Is(srcErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, false, os.ErrPermission
		}
		return quota.CopyMoveContext{}, false, srcErr
	}
	isSrcDir := false
	if st, statErr := os.Lstat(realSrc); statErr == nil {
		isSrcDir = st.IsDir()
	}
	realDst, dstErr := srcIdx.GetRealPathForRemoval(userScope, toScoped)
	if dstErr != nil {
		if errors.Is(dstErr, commonerrors.ErrPathEscapesScope) {
			return quota.CopyMoveContext{}, false, os.ErrPermission
		}
		return quota.CopyMoveContext{}, false, dstErr
	}
	dstIsDir := isSrcDir
	destExists := false
	if st, statErr := os.Stat(realDst); statErr == nil {
		destExists = true
		dstIsDir = st.IsDir()
	}
	fromIndexPath, _ := webDAVIndexPath(userScope, oldPath, isSrcDir)
	toIndexPath, _ := webDAVIndexPath(userScope, newPath, dstIsDir)

	sourcePath := ""
	if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
		sourcePath = sourceInfo.Path
	} else {
		sourcePath = srcIdx.Path
	}
	sessionID := newQuotaSessionID()
	ctx := copyMoveQuotaContext(
		&Context{User: ffs.user},
		"move",
		ffs.source,
		ffs.source,
		sourcePath,
		sourcePath,
		fromIndexPath,
		toIndexPath,
		realSrc,
		realDst,
		destExists,
		isSrcDir,
		0,
		sessionID,
	)
	return ctx, false, nil
}

func preflightWebDAVMove(w http.ResponseWriter, r *http.Request, ffs *filteredFileSystem, requestPath, prefix string) (int, error) {
	newPath, ok := webdavDestinationRequestPath(r, prefix)
	if !ok {
		return 0, nil
	}
	oldPath := canonicalWebDAVPath(r.Context(), ffs, requestPath)
	newPath = canonicalWebDAVPath(r.Context(), ffs, newPath)
	quotaCtx, skip, err := ffs.prepareMoveQuotaContext(oldPath, newPath)
	if err != nil {
		return ErrToStatus(err), err
	}
	if skip {
		return 0, nil
	}
	if !state.HasApplicableQuotas(quotaCtx.Principal, quotaCtx.ToSourcePath, quotaCtx.ToIndexPath, quotaCtx.ShareHash, quotaCtx.ShareLimitBytes) {
		return 0, nil
	}
	if quotaErr := checkCopyMoveQuota(&quotaCtx); quotaErr != nil {
		if _, ok := quota.AsError(quotaErr); ok {
			return renderQuotaError(w, r, quotaErr)
		}
		return http.StatusForbidden, quotaErr
	}
	skipRemove := ""
	if quotaCtx.DestExists {
		skipRemove = newPath
	}
	ffs.moveAdmission = &webdavMoveAdmission{
		ctx:                 quotaCtx,
		skipRemoveQuotaPath: skipRemove,
		oldPath:             oldPath,
		newPath:             newPath,
	}
	return 0, nil
}

func releaseWebDAVMoveAdmission(ffs *filteredFileSystem) {
	if ffs.moveAdmission == nil {
		return
	}
	releaseCopyMoveQuota(ffs.moveAdmission.ctx.SessionID)
	ffs.moveAdmission = nil
}

// webDAVIndexPath maps a WebDAV-relative path to the scoped index path string used for
// quota (same as REST JoinScopedIndexPath) and a typed IndexPath for access rules.
// See checkDescendantAccessForRemove for the same JoinScopedIndexPath + IndexPathFromNormalized pattern.
func webDAVIndexPath(userScope, webdavPath string, isDir bool) (full string, indexPath utils.IndexPath) {
	webdavPath = path.Clean("/" + strings.TrimPrefix(webdavPath, "/"))
	rel := strings.TrimPrefix(webdavPath, "/")
	full = utils.JoinScopedIndexPath(userScope, rel)
	return full, utils.IndexPathFromNormalized(full, isDir)
}

var errSourceNotFound = fmt.Errorf("source not found")