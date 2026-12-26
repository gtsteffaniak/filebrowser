package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	commonerrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

func uploadQuotaContext(d *Context, sourceName, fullIndexPath, realPath string, r *http.Request, sessionID string, totalSize int64, hasTotalSize bool) quota.UploadContext {
	sourcePath := ""
	if sourceInfo, ok := settings.Config.Server.NameToSource[sourceName]; ok {
		sourcePath = sourceInfo.Path
	}
	principal := quota.PrincipalForUpload(d.User, d.Share.UserID, d.Share.Hash)
	shareLimit := int64(0)
	if d.Share.Hash != "" {
		shareLimit = d.Share.QuotaLimitBytes
	}
	return buildUploadQuotaContext(principal, sourceName, sourcePath, fullIndexPath, realPath, d.Share.Hash, shareLimit, sessionID, totalSize, hasTotalSize)
}

func buildUploadQuotaContext(principal *users.User, sourceName, sourcePath, fullIndexPath, realPath, shareHash string, shareLimit int64, sessionID string, totalSize int64, hasTotalSize bool) quota.UploadContext {
	ctx := quota.UploadContext{
		Principal:       principal,
		SourceName:      sourceName,
		SourcePath:      sourcePath,
		DestIndexPath:   fullIndexPath,
		DestRealPath:    realPath,
		ShareHash:       shareHash,
		ShareLimitBytes: shareLimit,
		SessionID:       sessionID,
		TotalSize:       totalSize,
		HasKnownSize:    hasTotalSize,
	}
	if realPath != "" {
		stat, err := os.Stat(realPath)
		if err == nil && !stat.IsDir() {
			ctx.PriorFileSize = stat.Size()
			ctx.HasPriorFileSize = true
		} else if os.IsNotExist(err) {
			ctx.PriorFileSize = 0
			ctx.HasPriorFileSize = true
		}
	}
	return ctx
}

var (
	errPutAccessDenied     = fmt.Errorf("access denied")
	errPutDestDirMissing   = fmt.Errorf("destination directory does not exist")
	errPutPathIsDirectory  = fmt.Errorf("path is a directory")
	errPutUpdateFailed     = fmt.Errorf("an error occurred while updating the resource")
	errPutIncompleteUpload = fmt.Errorf("upload incomplete: received bytes do not match declared size")
)

// sanitizePutPathError maps path resolution failures to generic client errors (no filesystem paths).
func sanitizePutPathError(err error) (int, error) {
	if err == nil {
		return http.StatusOK, nil
	}
	logger.Debugf("put path resolution failed: %v", err)
	if errors.Is(err, commonerrors.ErrPathEscapesScope) {
		return http.StatusForbidden, errPutAccessDenied
	}
	if strings.Contains(err.Error(), "path is a directory") {
		return http.StatusMethodNotAllowed, errPutPathIsDirectory
	}
	if os.IsNotExist(err) || errors.Is(err, commonerrors.ErrNotExist) {
		return http.StatusNotFound, errPutDestDirMissing
	}
	if strings.Contains(err.Error(), "parent path is not a directory") ||
		strings.Contains(err.Error(), "invalid file path") ||
		isMissingPutTargetError(err) {
		return http.StatusNotFound, errPutDestDirMissing
	}
	return http.StatusNotFound, errPutDestDirMissing
}

func sanitizePutWriteError(err error) (int, error) {
	if err == nil {
		return http.StatusOK, nil
	}
	logger.Debugf("put write failed: %v", err)
	return http.StatusInternalServerError, errPutUpdateFailed
}

func sanitizePutFinalizeError(err error) (int, error) {
	if err == nil {
		return http.StatusOK, nil
	}
	if strings.Contains(err.Error(), "upload incomplete") {
		return http.StatusBadRequest, errPutIncompleteUpload
	}
	return sanitizePutWriteError(err)
}

// chmodStagedPut is a variable so tests can act as a filesystem that refuses chmod.
var chmodStagedPut = os.Chmod

// copyStagedPut is a variable so tests can make the in place copy fail.
var copyStagedPut = io.Copy

// errStagedKept marks a failure after the destination was truncated: the staged file is then
// the only complete copy of the new content and must not be removed.
var errStagedKept = errors.New("staged upload kept")

// inPlaceLocks holds one lock per file being written in place. Files are matched with
// os.SameFile, not by path, because hard links give one file several paths.
var (
	inPlaceMu    sync.Mutex
	inPlaceLocks []*inPlaceLock
)

type inPlaceLock struct {
	sync.Mutex
	info  os.FileInfo
	users int
}

// lockInPlace waits until no other in place write holds the file, so their bytes cannot mix.
func lockInPlace(info os.FileInfo) (unlock func()) {
	inPlaceMu.Lock()
	i := slices.IndexFunc(inPlaceLocks, func(l *inPlaceLock) bool { return os.SameFile(l.info, info) })
	if i < 0 {
		i = len(inPlaceLocks)
		inPlaceLocks = append(inPlaceLocks, &inPlaceLock{info: info})
	}
	lock := inPlaceLocks[i]
	lock.users++
	inPlaceMu.Unlock()
	lock.Lock()
	return func() {
		lock.Unlock()
		inPlaceMu.Lock()
		defer inPlaceMu.Unlock()
		if lock.users--; lock.users == 0 {
			inPlaceLocks = slices.DeleteFunc(inPlaceLocks, func(l *inPlaceLock) bool { return l == lock })
		}
	}
}

// overwriteInPlace copies the staged file into the existing destination and removes the staged file.
// It refuses to write if the destination is no longer the file described by want.
// before and after are the destination's sizes around this write, taken under the lock.
// admit, if set, is called with the real size before anything is changed. An error from it stops
// the write; the function it returns is called with the final size while the lock is still held.
func overwriteInPlace(stagedPath, destPath string, want os.FileInfo, admit func(before int64) (func(after int64), error)) (before, after int64, err error) {
	defer lockInPlace(want)()
	in, err := os.Open(stagedPath)
	if err != nil {
		return 0, 0, err
	}
	defer in.Close()
	// Only a regular file may be written, and a symlink could point anywhere, so look before opening.
	found, err := os.Lstat(destPath)
	if err == nil && !found.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular file", destPath)
	}
	if err != nil {
		return 0, 0, err
	}
	out, err := os.OpenFile(destPath, os.O_WRONLY|owncloudNoFollowFlag|owncloudNonBlockFlag, 0)
	if err != nil {
		return 0, 0, err
	}
	got, err := out.Stat()
	if err == nil && (!os.SameFile(want, got) || !os.SameFile(found, got)) {
		err = fmt.Errorf("%s was replaced while it was being saved", destPath)
	}
	if err == nil {
		before = got.Size()
		if admit != nil {
			var settle func(int64)
			if settle, err = admit(before); err == nil {
				// Runs before the unlock. after is the old size until something is written.
				after = before
				defer func() { settle(after) }()
			}
		}
	}
	if err == nil {
		err = out.Truncate(0)
	}
	if err != nil {
		_ = out.Close()
		return before, before, err
	}
	after, err = copyStagedPut(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		logger.Errorf("could not write %s, the new content is kept in %s: %v", destPath, stagedPath, err)
		// A failed close can mean less reached the disk than was copied.
		if left, statErr := os.Lstat(destPath); statErr == nil && os.SameFile(left, got) {
			after = left.Size()
		}
		return before, after, errors.Join(errStagedKept, err)
	}
	if err := os.Remove(stagedPath); err != nil {
		logger.Debugf("saved %s but could not remove staged file %s: %v", destPath, stagedPath, err)
	}
	return before, after, nil
}

// finalizeQuotaPut validates staged bytes, moves the temp file into place, refreshes the index, and commits quota.
// The bool is true when the quota reservation should still be released by the caller.
func finalizeQuotaPut(quotaCtx quota.UploadContext, tempPath, realPath, sourceName string, written, totalSize int64, hasTotalSize bool, contentLength int64) (bool, error) {
	if err := validateReceivedBytes(written, totalSize, hasTotalSize, contentLength); err != nil {
		_ = os.Remove(tempPath)
		return true, err
	}
	replace := fileutils.MoveFile
	inPlace := false
	var settleErr error
	if info, err := os.Stat(realPath); err == nil {
		// Do not transfer setuid/setgid bits to new contents without preserving ownership.
		err = chmodStagedPut(tempPath, info.Mode().Perm())
		switch {
		case err == nil:
		case errors.Is(err, os.ErrPermission) && info.Mode()&(os.ModeSetuid|os.ModeSetgid) == 0:
			// Some filesystems refuse chmod (NFSv4 ACLs in restricted mode). Write into
			// the existing file instead, which keeps its mode and ACL.
			logger.Debugf("chmod refused for staged upload, writing %s in place: %v", realPath, err)
			inPlace = true
			replace = func(staged, dest string) (err error) {
				_, _, err = overwriteInPlace(staged, dest, info, func(before int64) (func(int64), error) {
					// The reservation was made before waiting for the lock. Resize it from
					// the size the file has now, so the limit is checked against this write.
					ctx := quotaCtx
					ctx.PriorFileSize, ctx.HasPriorFileSize = before, true
					if reserveErr := quota.ReserveUpload(ctx); reserveErr != nil {
						return nil, reserveErr
					}
					return func(after int64) { settleErr = settleInPlaceQuota(ctx, before, after) }, nil
				})
				return err
			}
		default:
			_ = os.Remove(tempPath)
			return true, err
		}
	} else if !os.IsNotExist(err) {
		_ = os.Remove(tempPath)
		return true, err
	}
	if err := replace(tempPath, realPath); err != nil {
		if !errors.Is(err, errStagedKept) {
			_ = os.Remove(tempPath)
			return true, err
		}
		if shouldRefreshIndexAfterPut(sourceName) {
			go files.RefreshIndex(sourceName, filepath.Dir(realPath), true, false) //nolint:errcheck
		}
		return settleErr != nil, err
	}
	if shouldRefreshIndexAfterPut(sourceName) {
		go files.RefreshIndex(sourceName, filepath.Dir(realPath), true, false) //nolint:errcheck
	}
	if inPlace {
		return settleErr != nil, settleErr
	}
	if err := commitUploadQuotaAfterMove(quotaCtx); err != nil {
		return false, err
	}
	return false, nil
}

// settleInPlaceQuota charges quota for the size change an in place write made, whether it
// finished or not. quotaCtx carries the size the file had under the lock.
func settleInPlaceQuota(quotaCtx quota.UploadContext, before, after int64) error {
	delta := after - before
	var err error
	// Only a planned growth holds a reservation to settle.
	if quota.UploadCommitDelta(quotaCtx) > 0 {
		if err = state.CommitQuotaActual(quotaCtx.SessionID, delta, delta); err != nil {
			// A failed commit leaves the session intact, so one retry is safe.
			err = state.CommitQuotaActual(quotaCtx.SessionID, delta, delta)
		}
	} else {
		releaseUploadQuota(quotaCtx.SessionID)
		err = state.ApplyAccountedUsageDelta(quotaCtx.Principal, quotaCtx.SourceName, quotaCtx.SourcePath, quotaCtx.DestIndexPath, quotaCtx.ShareHash, delta)
	}
	if err != nil {
		logger.Errorf("could not record quota for %s: %v", quotaCtx.DestRealPath, err)
	}
	return err
}

func shouldRefreshIndexAfterPut(sourceName string) bool {
	idx := indexing.GetIndex(sourceName)
	if idx == nil || indexing.GetIndexDB() == nil {
		return false
	}
	return !idx.Config.ResolvedRules.IndexingDisabled
}

func isMissingPutTargetError(err error) bool {
	if err == nil {
		return false
	}
	if os.IsNotExist(err) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "could not stat resolved path") ||
		strings.Contains(msg, "could not resolve symlinks")
}

// putResourceWithQuota writes PUT body bytes with upload-style quota reserve/commit on the destination path.
// boundIndexPath limits symlink resolution to the caller's scope ("" or "/" = source root only).
func putResourceWithQuota(w http.ResponseWriter, r *http.Request, d *Context, sourceName, boundIndexPath, fullIndexPath string) (int, error) {
	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		return http.StatusNotFound, fmt.Errorf("source not found")
	}
	realPath, err := idx.GetRealPathForMutation(boundIndexPath, fullIndexPath)
	if err != nil {
		return sanitizePutPathError(err)
	}
	permUser := accessCheckUsername(d)
	if !state.AccessPermittedAtRealPath(idx, permUser, realPath, access.IsDirAtRealPath(realPath)) {
		return http.StatusForbidden, fmt.Errorf("access denied to path %s", fullIndexPath)
	}
	if stat, statErr := os.Stat(realPath); statErr == nil && stat.IsDir() {
		return http.StatusMethodNotAllowed, errPutPathIsDirectory
	}

	totalSize, hasTotalSize, err := parsePutTotalSize(r)
	if err != nil {
		return http.StatusBadRequest, err
	}

	sessionID := newQuotaSessionID()
	quotaCtx := uploadQuotaContext(d, sourceName, fullIndexPath, realPath, r, sessionID, totalSize, hasTotalSize)
	quotaReserved := false
	defer func() {
		if quotaReserved {
			releaseUploadQuota(sessionID)
		}
	}()

	if quotaErr := checkUploadQuota(quotaCtx); quotaErr != nil {
		return renderQuotaError(w, r, quotaErr)
	}
	quotaReserved = true

	if err = os.MkdirAll(filepath.Dir(realPath), fileutils.EffectiveDirPerm()); err != nil {
		return sanitizePutWriteError(err)
	}

	tempFilePath := uploadTempPath(realPath, sessionID)
	outFile, err := os.OpenFile(tempFilePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileutils.PermFile)
	if err != nil {
		return sanitizePutWriteError(err)
	}

	written, copyErr := io.Copy(outFile, r.Body)
	closeErr := outFile.Close()
	if copyErr != nil {
		_ = os.Remove(tempFilePath)
		return sanitizePutWriteError(copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tempFilePath)
		return sanitizePutWriteError(closeErr)
	}

	stillReserved, finalizeErr := finalizeQuotaPut(quotaCtx, tempFilePath, realPath, sourceName, written, totalSize, hasTotalSize, r.ContentLength)
	if finalizeErr != nil {
		if !stillReserved {
			quotaReserved = false
		}
		if _, ok := quota.AsError(finalizeErr); ok {
			return renderQuotaError(w, r, finalizeErr)
		}
		return sanitizePutFinalizeError(finalizeErr)
	}
	quotaReserved = false
	return http.StatusOK, nil
}

func checkUploadQuota(ctx quota.UploadContext) error {
	if err := quota.CheckUploadLength(ctx); err != nil {
		return err
	}
	return quota.ReserveUpload(ctx)
}

func commitUploadQuotaAfterMove(ctx quota.UploadContext) error {
	if err := quota.CommitUpload(ctx); err != nil {
		logger.Warningf("quota commit after upload failed, retrying: %v", err)
		delta := quota.UploadCommitDelta(ctx)
		if retryErr := state.ForceCommitSessionQuota(ctx.SessionID, delta); retryErr != nil {
			return retryErr
		}
	}
	return nil
}

func newQuotaSessionID() string {
	return uuid.New().String()
}

func releaseUploadQuota(sessionID string) {
	quota.ReleaseUpload(sessionID)
}

// Copy/move admission is owned by internal/copymove (Admit/Finalize/Abort);
// the REST and WebDAV adapters build copymove.Request values directly. The
// quota.CopyMoveContext API remains for its own unit tests.

// renderQuotaError writes a JSON quota error response.
func renderQuotaError(w http.ResponseWriter, r *http.Request, err error) (int, error) {
	qe, ok := quota.AsError(err)
	if !ok {
		return ErrToStatus(err), err
	}
	status := http.StatusInsufficientStorage
	if qe.Code == quota.CodeLengthRequired {
		status = http.StatusBadRequest
	}
	payload := map[string]interface{}{
		"code":          qe.Code,
		"quotaKind":     qe.QuotaKind,
		"limitBytes":    qe.LimitBytes,
		"usedBytes":     qe.UsedBytes,
		"reservedBytes": qe.ReservedBytes,
		"message":       qe.DisplayMessage(),
	}
	status, renderErr := RenderJSON(w, r, payload, status)
	if renderErr != nil {
		return status, renderErr
	}
	return status, nil
}

func prepareDeleteQuotaAdjustments(d *Context, sourceName, fullIndexPath string, fileInfo *iteminfo.ExtendedFileInfo) state.DeleteAdjustments {
	sourceInfo, ok := settings.Config.Server.NameToSource[sourceName]
	if !ok || fileInfo == nil {
		return state.DeleteAdjustments{}
	}
	principal := quota.PrincipalForUpload(d.User, d.Share.UserID, d.Share.Hash)
	isDir := fileInfo.Type == "directory"
	var deleteBytes int64
	if isDir {
		deleteBytes, _ = state.IndexedPathBytes(sourceName, fullIndexPath, true)
	} else {
		deleteBytes = fileInfo.Size
	}
	return state.PrepareAccountedDelete(principal, sourceName, sourceInfo.Path, fullIndexPath, d.Share.Hash, isDir, deleteBytes)
}

func applyDeleteQuotaAdjustments(adj state.DeleteAdjustments) {
	if err := state.ApplyAccountedDelete(adj); err != nil {
		logger.Warningf("quota adjust after delete failed: %v", err)
	}
}
