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

	"github.com/gtsteffaniak/go-logger/logger"

	"github.com/gtsteffaniak/filebrowser/backend/internal/copymove"
	commonerrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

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

// buildWebDAVCopyMoveRequest resolves a WebDAV COPY/MOVE between two
// WebDAV-relative paths into an engine Request. Quota paths are the resolved
// index paths (built from real filesystem paths, never raw request strings);
// the lexical scoped paths the caller named ride along so access rules stored
// under either representation are checked and relocated (M10/M11).
func (ffs *filteredFileSystem) buildWebDAVCopyMoveRequest(action, oldPath, newPath string) (*copymove.Request, error) {
	srcIdx := indexing.GetIndex(ffs.source)
	if srcIdx == nil {
		return nil, fmt.Errorf("source not found")
	}
	userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source)
	if scopeErr != nil {
		return nil, scopeErr
	}
	fromLexical := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(oldPath, "/"))
	toLexical := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(newPath, "/"))

	resolve := func(scoped string, forRemoval bool) (string, error) {
		var (
			real string
			err  error
		)
		if forRemoval {
			real, err = srcIdx.GetRealPathForRemoval(userScope, scoped)
		} else {
			real, err = srcIdx.GetRealPathForMutation(userScope, scoped)
		}
		if errors.Is(err, commonerrors.ErrPathEscapesScope) {
			return "", os.ErrPermission
		}
		return real, err
	}

	// The library copies through OpenFile, which follows a source symlink
	// leaf and copies the referent. COPY admission must therefore size the
	// referent: resolve the source for mutation (leaf followed, containment
	// enforced) and derive IsSrcDir from Stat. MOVE keeps removal semantics
	// — the library renames the link itself.
	realSrc, err := resolve(fromLexical, action != "copy")
	if err != nil {
		return nil, err
	}
	isSrcDir := false
	if action == "copy" {
		if st, statErr := os.Stat(realSrc); statErr == nil {
			isSrcDir = st.IsDir()
		}
	} else if st, statErr := os.Lstat(realSrc); statErr == nil {
		isSrcDir = st.IsDir()
	}
	// The library RemoveAll()s the destination leaf itself before writing,
	// so the destination must present the leaf preserved (removal
	// semantics): a symlink leaf inside a limited root is replaced at that
	// path, not written through to its target. Mutation resolution would
	// follow the leaf and credit/charge the target's tree instead — the
	// bytes would land in the limited root charged to nowhere.
	realDst, err := resolve(toLexical, true)
	if err != nil {
		return nil, err
	}
	dstIsDir := isSrcDir
	if st, statErr := os.Lstat(realDst); statErr == nil {
		dstIsDir = st.IsDir()
	}
	fromIndexPath := srcIdx.MakeIndexPath(realSrc, isSrcDir).String()
	toIndexPath := srcIdx.MakeIndexPath(realDst, dstIsDir).String()

	sourcePath := srcIdx.Path
	if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
		sourcePath = sourceInfo.Path
	}
	scopeRealPath := sourcePath
	if resolvedScope, scopeRealErr := srcIdx.GetRealPathForMutation(userScope, userScope); scopeRealErr == nil && resolvedScope != "" {
		scopeRealPath = resolvedScope
	}

	_, dstErr := os.Lstat(realDst)
	overwrite := dstErr == nil

	return &copymove.Request{
		Principal:            quota.PrincipalForUpload(ffs.user, 0, ""),
		PermUsername:         ffs.user.Username,
		Action:               action,
		FromSourceName:       ffs.source,
		ToSourceName:         ffs.source,
		FromSourcePath:       sourcePath,
		ToSourcePath:         sourcePath,
		FromIndexPath:        fromIndexPath,
		ToIndexPath:          toIndexPath,
		FromLexicalIndexPath: fromLexical,
		ToLexicalIndexPath:   toLexical,
		FromRealPath:         realSrc,
		ToRealPath:           realDst,
		IsSrcDir:             isSrcDir,
		Overwrite:            overwrite,
		// The WebDAV library copies through symlinks (os.Open semantics on
		// file children), so a COPY's admission must size nested links by
		// their referents (C3). Moves relocate entries and keep entry
		// sizing — the source debit must match the rollup that accounted
		// the entries.
		FollowSourceSymlinks: action == "copy",
		FromScopeRealPath:    scopeRealPath,
		ToScopeRealPath:      scopeRealPath,
		SessionID:            newQuotaSessionID(),
	}, nil
}

// admitWebDAVCopyMove runs engine admission for a MOVE or COPY. It renders
// nothing: callers decide. A nil admission with a nil error means "nothing to
// admit" — a missing source, or an Overwrite: F precondition the library must
// answer itself (412) — and the WebDAV library proceeds with its own answer.
func (ffs *filteredFileSystem) admitWebDAVCopyMove(ctx context.Context, r *http.Request, action, oldPath, newPath string) (*copymove.Admission, error) {
	if _, err := ffs.fs.Stat(ctx, oldPath); err != nil {
		// Missing or inaccessible source: the library reports 404/403 itself
		// before deleting anything, so there is nothing to admit.
		return nil, nil
	}
	if r != nil && r.Header.Get("Overwrite") == "F" {
		if _, err := ffs.fs.Stat(ctx, newPath); err == nil {
			// The library answers 412 without deleting or renaming, and that
			// precondition must win over any quota answer.
			return nil, nil
		}
	}

	req, err := ffs.buildWebDAVCopyMoveRequest(action, oldPath, newPath)
	if err != nil {
		return nil, err
	}
	adm, err := copymove.Admit(req)
	if err != nil {
		return nil, err
	}
	adm.DestRequestPath = path.Clean(newPath)
	adm.DestIndexPath = req.ToIndexPath
	return adm, nil
}

// renderAdmitError maps an admission failure to the preflight response. A
// non-zero status means the response is handled.
func renderAdmitError(w http.ResponseWriter, r *http.Request, err error) (int, error) {
	if errors.Is(err, copymove.ErrDescendantDenied) {
		return http.StatusForbidden, errDescendantAccessDenied
	}
	if _, ok := quota.AsError(err); ok {
		return renderQuotaError(w, r, err)
	}
	return ErrToStatus(err), err
}

// preflightWebDAVMove admits a MOVE before the library deletes an overwritten
// destination. A non-zero status means the response is handled; the admission
// is stored for Rename to consume.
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
	// The ownCloud chunked-upload staging rename is handled by
	// owncloudChunkedMove before this preflight runs, with
	// skipRenameActivityFrom set. That path bills quota on PUT and must never
	// take a copy/move admission (it would double-charge); guard here too so a
	// future reorder cannot silently admit it.
	if ffs.skipRenameActivityFrom != "" && path.Clean(requestPath) == path.Clean(ffs.skipRenameActivityFrom) {
		return 0, nil
	}
	oldPath := path.Clean("/" + strings.TrimPrefix(requestPath, "/"))

	adm, err := ffs.admitWebDAVCopyMove(r.Context(), r, "move", oldPath, newPath)
	if err != nil {
		return renderAdmitError(w, r, err)
	}
	if adm == nil {
		return 0, nil
	}
	ffs.moveAdmission = adm
	ffs.moveAdmissionOld = oldPath
	ffs.moveAdmissionNew = newPath
	return 0, nil
}

// preflightWebDAVCopy admits a COPY before the library's copyFiles runs. It
// returns the admission (possibly nil when there is nothing to admit) for the
// dispatch to finalize on success or abort on failure.
//
// Known limitation (accepted): a Depth: 0 COPY of a directory admits against
// the full source tree, but the library creates only the empty destination
// collection — so an accounted destination quota can refuse (507) a
// zero-byte request. There is no bypass: the error direction over-charges
// admission, never under. Depth-aware admission sizing (0 for Depth: 0) is
// deferred.
func preflightWebDAVCopy(w http.ResponseWriter, r *http.Request, ffs *filteredFileSystem, requestPath, prefix string) (*copymove.Admission, int, error) {
	if r.Header.Get("Destination") == "" {
		return nil, 0, nil
	}
	newPath, ok := webdavDestinationRequestPath(r, prefix)
	if !ok {
		return nil, http.StatusBadGateway, errors.New("destination is outside the WebDAV prefix")
	}
	oldPath := path.Clean("/" + strings.TrimPrefix(requestPath, "/"))
	if oldPath == newPath {
		// The library refuses a copy onto itself; leave the answer to it.
		return nil, 0, nil
	}
	adm, err := ffs.admitWebDAVCopyMove(r.Context(), r, "copy", oldPath, newPath)
	if err != nil {
		status, rerr := renderAdmitError(w, r, err)
		return nil, status, rerr
	}
	if adm != nil {
		ffs.copyAdmission = adm
	}
	return adm, 0, nil
}

// takeWebDAVMoveAdmission hands the preflight admission to Rename. It always
// clears the stored admission, and aborts it if it was taken for different
// paths than Rename sees.
func (ffs *filteredFileSystem) takeWebDAVMoveAdmission(oldPath, newPath string) *copymove.Admission {
	adm := ffs.moveAdmission
	ffs.moveAdmission = nil
	old, new := ffs.moveAdmissionOld, ffs.moveAdmissionNew
	ffs.moveAdmissionOld, ffs.moveAdmissionNew = "", ""
	if adm == nil {
		return nil
	}
	if path.Clean(old) != path.Clean(oldPath) || path.Clean(new) != path.Clean(newPath) {
		copymove.Abort(adm)
		return nil
	}
	return adm
}

// releaseWebDAVMoveAdmission settles a preflight admission that Rename never
// consumed. It is deferred by the MOVE handler, so it runs on every exit
// path. If the library already mutated the destination (its RemoveAll ran
// before Rename refused), the admission must reconcile by measure — a plain
// Abort would strand the credited destination's bytes. When nothing was
// mutated, plain Abort stands.
func releaseWebDAVMoveAdmission(ffs *filteredFileSystem) {
	if ffs.moveAdmission == nil {
		return
	}
	adm := ffs.moveAdmission
	ffs.moveAdmission = nil
	ffs.moveAdmissionOld, ffs.moveAdmissionNew = "", ""
	if ffs.destMutated {
		if err := copymove.ReconcileFailed(adm); err != nil {
			if retryErr := copymove.ReconcileFailed(adm); retryErr != nil {
				logger.Warningf("copymove reconcile after failed webdav move failed: %v (retry: %v)", err, retryErr)
			}
		}
		return
	}
	copymove.Abort(adm)
}

// owningAdmission returns the in-flight admission owning requestPath as its
// destination, or nil. RemoveAll keys its delete-accounting skip on this (M8)
// and inspects the admission (C5) so it resets only nested quotas the engine
// does not track via baseline nets.
func (ffs *filteredFileSystem) owningAdmission(requestPath string) *copymove.Admission {
	clean := path.Clean(requestPath)
	for _, adm := range []*copymove.Admission{ffs.moveAdmission, ffs.copyAdmission} {
		if adm == nil {
			continue
		}
		if adm.DestRequestPath != "" && path.Clean(adm.DestRequestPath) == clean {
			return adm
		}
	}
	if userScope, err := ffs.user.GetScopeForSourceName(ffs.source); err == nil {
		indexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
		for _, adm := range []*copymove.Admission{ffs.moveAdmission, ffs.copyAdmission} {
			if adm != nil && adm.DestIndexPath != "" && path.Clean(adm.DestIndexPath) == path.Clean(indexPath) {
				return adm
			}
		}
	}
	return nil
}
