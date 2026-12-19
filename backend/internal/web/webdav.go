package web

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gtsteffaniak/go-logger/logger"
	"golang.org/x/net/webdav"

	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/copymove"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	activitydb "github.com/gtsteffaniak/filebrowser/backend/internal/database/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	commonerrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// fileInfoWrapper wraps iteminfo.ItemInfo to implement os.FileInfo
type fileInfoWrapper struct {
	iteminfo.ItemInfo
}

func (f *fileInfoWrapper) Name() string       { return f.ItemInfo.Name }
func (f *fileInfoWrapper) Size() int64        { return f.ItemInfo.Size }
func (f *fileInfoWrapper) Mode() os.FileMode  { return f.mode() }
func (f *fileInfoWrapper) ModTime() time.Time { return f.ItemInfo.ModTime }
func (f *fileInfoWrapper) IsDir() bool        { return f.Type == "directory" }
func (f *fileInfoWrapper) Sys() interface{}   { return nil }

func (f *fileInfoWrapper) mode() os.FileMode {
	if f.IsDir() {
		return os.ModeDir | fileutils.PermDir
	}
	return fileutils.PermFile
}

// filteredFileSystem wraps a webdav.FileSystem and filters directory listings using FileInfoFaster
type filteredFileSystem struct {
	fs        webdav.FileSystem
	source    string
	user      *users.User
	filePerms users.SourceFilePermissions
	httpReq   *http.Request
	// skipRenameActivityFrom suppresses the move record for the hidden staging file a chunked
	// upload is assembled under; the upload is recorded once against the real destination.
	skipRenameActivityFrom string
	// Cache FileInfoFaster results per path to avoid redundant calls within the same request
	fileInfoCache map[string]*iteminfo.ExtendedFileInfo
	// moveAdmission is the engine admission taken by preflightWebDAVMove before the
	// library deletes an overwritten destination. Rename consumes it; the handlers
	// below release it untouched if Rename never runs.
	moveAdmission    *copymove.Admission
	moveAdmissionOld string
	moveAdmissionNew string
	// copyAdmission is the engine admission for the in-flight COPY, held so
	// RemoveAll can skip delete accounting for the admission-owned
	// destination while the library copies.
	copyAdmission *copymove.Admission
	// destMutated records that a write/delete/rename reached the underlying
	// filesystem during this request. The library runs synchronously on one
	// goroutine and the ffs is built per request, so the flag needs no lock.
	// It tells the failure paths whether the destination may have changed:
	// set → ReconcileFailed (measure what is on disk); unset → plain Abort,
	// skipping a destination walk for benign pre-mutation failures
	// (423/412/409/403).
	destMutated bool
}

// getFileInfo retrieves file information with caching and access control
// requestPath should NOT include user scope - FileInfoFaster applies it internally
// This function prefers cache, then tries FileInfoFaster which applies access control
func (ffs *filteredFileSystem) getFileInfo(requestPath string, expand bool) (*iteminfo.ExtendedFileInfo, error) {
	// Initialize cache if needed
	if ffs.fileInfoCache == nil {
		ffs.fileInfoCache = make(map[string]*iteminfo.ExtendedFileInfo)
	}

	// Create cache key (don't modify requestPath itself!)
	cacheKey := requestPath
	if expand {
		cacheKey += ":expand"
	}
	if cached, found := ffs.fileInfoCache[cacheKey]; found {
		return cached, nil
	}

	// If we're looking for non-expanded but have expanded cached, we can use it
	// (expanded contains all the same info plus more)
	if !expand {
		expandedKey := requestPath + ":expand"
		if cached, found := ffs.fileInfoCache[expandedKey]; found {
			return cached, nil
		}
	}

	// Call FileInfoFaster with clean requestPath (without scope or cache suffix)
	// FileInfoFaster applies user scope internally AND enforces access control.
	// WebDAV is a sync/read surface, so listings must include hidden files
	// regardless of the user's "show hidden" UI preference.
	fileInfo, err := files.FileInfoFaster(utils.FileOptions{
		Path:              requestPath,
		Source:            ffs.source,
		Expand:            expand,
		ShowHidden:        true,
		HideFileExt:       ffs.user.HideFileExt,
		SkipExtendedAttrs: true,
		FollowSymlinks:    true,
	}, ffs.user)
	if err != nil {
		return nil, err
	}

	// Cache result using the cache key
	ffs.fileInfoCache[cacheKey] = fileInfo

	// If we got an expanded directory listing, also cache individual file entries
	// so Stat calls on those files can use the cache
	if expand && fileInfo.Type == "directory" {
		dirPath := requestPath
		// Cache each file and folder from the directory listing
		for _, file := range fileInfo.Files {
			filePath := utils.JoinPathAsUnix(dirPath, file.Name)
			// Create a minimal ExtendedFileInfo for the file (without expanding its contents)
			fileEntry := &iteminfo.ExtendedFileInfo{
				FileInfo: iteminfo.FileInfo{
					ItemInfo: file.ItemInfo,
				},
			}
			ffs.fileInfoCache[filePath] = fileEntry
		}
		for _, folder := range fileInfo.Folders {
			folderPath := utils.JoinPathAsUnix(dirPath, folder.Name)
			// Create a minimal ExtendedFileInfo for the folder (without expanding its contents)
			folderEntry := &iteminfo.ExtendedFileInfo{
				FileInfo: iteminfo.FileInfo{
					ItemInfo: folder,
				},
			}
			ffs.fileInfoCache[folderPath] = folderEntry
		}
	}

	return fileInfo, nil
}

// checkAccess validates if the user can access a given path
// This is used by all write operations (mkdir, delete, rename, etc.)
// Returns nil if access is allowed, error otherwise
func (ffs *filteredFileSystem) checkAccess(requestPath string) error {
	// First, validate permissions using CheckPermissions
	indexPath, _, err := files.CheckPermissions(utils.FileOptions{
		FollowSymlinks: false,
		Path:           requestPath,
		Source:         ffs.source,
		ShowHidden:     true,
	}, ffs.user)
	if err != nil {
		logger.Debugf("checkAccess: CheckPermissions denied for %s: %v", requestPath, err)
		return err
	}

	// Try to get file info to verify it's accessible
	// Use non-expanded to be faster (we just need to know if it exists and is accessible)
	_, err = ffs.getFileInfo(requestPath, false)
	if err == nil {
		// Successfully got info - access allowed
		return nil
	}

	// Handle specific error cases
	if errors.Is(err, commonerrors.ErrAccessDenied) {
		logger.Debugf("checkAccess: access explicitly denied for %s", requestPath)
		return os.ErrPermission
	}

	// CRITICAL: If item is not indexed AND not viewable, deny access
	// This prevents WebDAV from creating/modifying files in non-indexed areas
	if errors.Is(err, commonerrors.ErrNotViewable) {
		logger.Debugf("checkAccess: path not viewable for %s", requestPath)
		return os.ErrPermission
	}

	// If not indexed but potentially viewable, we need to check more carefully
	if errors.Is(err, commonerrors.ErrNotIndexed) {
		// Get the index to check viewability
		idx := indexing.GetIndex(ffs.source)
		if idx == nil {
			return fmt.Errorf("source not found")
		}

		// Check if the item is viewable using GetFileInfo (without expand)
		info, getErr := idx.GetFileInfo(indexing.FileInfoRequest{
			IndexPath:         indexPath,
			FollowSymlinks:    false,
			ShowHidden:        true,
			Expand:            false,
			SkipExtendedAttrs: true,
		})

		// If GetFileInfo succeeds, the item is viewable despite not being indexed
		if getErr == nil && info != nil {
			logger.Debugf("checkAccess: path not indexed but viewable for %s", requestPath)
			return nil // Allow access to viewable items
		}

		// Not viewable - deny access
		logger.Debugf("checkAccess: path not indexed and not viewable for %s", requestPath)
		return os.ErrPermission
	}

	// For other errors (like file not found), that's okay for new file/directory creation
	// The caller will handle whether the operation is appropriate
	logger.Debugf("checkAccess: path check returned: %v (may be acceptable for new items)", err)
	return nil
}

func (ffs *filteredFileSystem) checkDescendantAccessForRemove(requestPath string) error {
	idx := indexing.GetIndex(ffs.source)
	if idx == nil {
		return nil
	}
	userScope, err := ffs.user.GetScopeForSourceName(ffs.source)
	if err != nil {
		return err
	}
	fullIndexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
	isDir := false
	if info, statErr := ffs.fs.Stat(context.Background(), requestPath); statErr == nil {
		isDir = info.IsDir()
	}
	requested := utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory()
	if state.DescendantDenied(idx.Path, requested, ffs.user.Username) {
		return errDescendantAccessDenied
	}
	realPath, err := idx.GetRealPathForRemoval(userScope, fullIndexPath)
	if err != nil {
		if errors.Is(err, commonerrors.ErrPathEscapesScope) {
			return os.ErrPermission
		}
		return err
	}
	resolved := idx.MakeIndexPath(realPath, isDir).AsDirectory()
	if resolved.String() != requested.String() && state.DescendantDenied(idx.Path, resolved, ffs.user.Username) {
		return errDescendantAccessDenied
	}
	return nil
}

// Access-rule relocation after a rename is owned by copymove.Finalize
// (dual lexical+resolved paths, M10); Rename no longer relocates rules itself.

// checkScopePath verifies that a WebDAV request path cannot traverse a symlink
// resolving outside the user's scope. Write targets may not exist yet (the
// deepest existing ancestor is resolved); forRemoval keeps the leaf unresolved
// so a symlink entry is removed rather than followed. Returns os.ErrPermission
// on scope escapes.
func (ffs *filteredFileSystem) checkScopePath(requestPath string, forRemoval bool) error {
	idx := indexing.GetIndex(ffs.source)
	if idx == nil {
		return fmt.Errorf("source not found")
	}
	userScope, err := ffs.user.GetScopeForSourceName(ffs.source)
	if err != nil {
		return err
	}
	scopeRoot, _, err := idx.GetRealPath(strings.TrimPrefix(userScope, "/"))
	if err != nil {
		return err
	}
	resolvedPath := filepath.Clean(filepath.Join(scopeRoot, requestPath))
	relativePath, err := filepath.Rel(scopeRoot, resolvedPath)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) {
		return os.ErrPermission
	}
	fullIndexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
	if forRemoval {
		_, err = idx.GetRealPathForRemoval(userScope, fullIndexPath)
	} else {
		_, err = idx.GetRealPathForMutation(userScope, fullIndexPath)
	}
	if errors.Is(err, commonerrors.ErrPathEscapesScope) {
		return os.ErrPermission
	}
	return err
}

// checkResolvedAccess enforces per-path DENY rules on the symlink-resolved target.
func (ffs *filteredFileSystem) checkResolvedAccess(requestPath string, forRemoval bool) error {
	idx := indexing.GetIndex(ffs.source)
	if idx == nil {
		return fmt.Errorf("source not found")
	}
	userScope, err := ffs.user.GetScopeForSourceName(ffs.source)
	if err != nil {
		return err
	}
	fullIndexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
	var realPath string
	if forRemoval {
		realPath, err = idx.GetRealPathForRemoval(userScope, fullIndexPath)
	} else {
		realPath, err = idx.GetRealPathForMutation(userScope, fullIndexPath)
	}
	if err != nil {
		if errors.Is(err, commonerrors.ErrPathEscapesScope) {
			return os.ErrPermission
		}
		return err
	}
	if !state.AccessPermittedAtRealPath(idx, ffs.user.Username, realPath, access.IsDirAtRealPath(realPath)) {
		return os.ErrPermission
	}
	return nil
}

func (ffs *filteredFileSystem) requireCreatePermissionForNewFile(requestPath string) error {
	idx := indexing.GetIndex(ffs.source)
	if idx == nil {
		return fmt.Errorf("source not found")
	}
	userScope, err := ffs.user.GetScopeForSourceName(ffs.source)
	if err != nil {
		return err
	}
	fullIndexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
	realPath, err := idx.GetRealPathForMutation(userScope, fullIndexPath)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(realPath); os.IsNotExist(statErr) {
		return fmt.Errorf("create permission required")
	}
	return nil
}

// filteredFile wraps a webdav.File and filters Readdir results based on FileInfoFaster
type filteredFile struct {
	webdav.File
	fs           *filteredFileSystem
	requestPath  string    // The request path (without user scope)
	isDir        bool      // Whether this is a directory
	desiredMtime time.Time // client-requested mtime (with X-OC-Mtime header)
}

// DeadProps exposes filesystem quota as server-owned properties on the WebDAV root.
func (ff *filteredFile) DeadProps() (map[xml.Name]webdav.Property, error) {
	props := make(map[xml.Name]webdav.Property)
	if ff.requestPath != "" && ff.requestPath != "/" {
		return props, nil
	}
	userScope, err := ff.fs.user.GetScopeForSourceName(ff.fs.source)
	if err != nil || path.Clean(userScope) != "/" {
		return props, nil
	}
	info, err := indexing.GetIndexInfo(ff.fs.source, false)
	if err != nil {
		logger.Debugf("webdav quota: unable to load index info for %s: %v", ff.fs.source, err)
		return props, nil
	}
	if info.DiskTotalRoot == 0 || info.UsedDiskRoot > info.DiskTotalRoot {
		return props, nil
	}
	used := strconv.FormatUint(info.UsedDiskRoot, 10)
	available := strconv.FormatUint(info.DiskTotalRoot-info.UsedDiskRoot, 10)
	for _, value := range []struct {
		name  string
		value string
	}{{"quota-used-bytes", used}, {"quota-available-bytes", available}} {
		name := xml.Name{Space: "DAV:", Local: value.name}
		props[name] = webdav.Property{XMLName: name, InnerXML: []byte(value.value)}
	}
	return props, nil
}

// Patch allows Rclone's DAV:lastmodified property while keeping server quota
// properties read-only. Property values are validated before any mutation.
func (ff *filteredFile) Patch(patches []webdav.Proppatch) ([]webdav.Propstat, error) {
	type result struct {
		prop   webdav.Property
		status int
	}
	var results []result
	var mtime *time.Time
	valid := true
	operationStatus := 0
	for _, patch := range patches {
		for _, prop := range patch.Props {
			status := http.StatusForbidden
			if prop.XMLName.Space == "DAV:" && prop.XMLName.Local == "lastmodified" {
				if !ff.fs.filePerms.Modify {
					status = http.StatusForbidden
				} else if _, err := denyIfSourceReadOnly(ff.fs.source); err != nil {
					status = http.StatusForbidden
				} else if seconds, err := strconv.ParseInt(strings.TrimSpace(string(prop.InnerXML)), 10, 64); err != nil {
					status = http.StatusConflict
				} else if value, ok := webDAVLastModifiedTime(seconds); !ok {
					status = http.StatusConflict
				} else if !webDAVFileMtimeRepresentable(value) {
					status = http.StatusConflict
				} else {
					mtime = &value
					status = http.StatusOK
				}
			}
			results = append(results, result{prop: webdav.Property{XMLName: prop.XMLName}, status: status})
			if status != http.StatusOK {
				valid = false
			}
		}
	}
	if len(results) == 0 {
		return nil, nil
	}
	if valid && mtime != nil {
		idx := indexing.GetIndex(ff.fs.source)
		userScope, err := ff.fs.user.GetScopeForSourceName(ff.fs.source)
		if err != nil {
			valid = false
			operationStatus = http.StatusForbidden
		} else if idx == nil {
			valid = false
			operationStatus = http.StatusNotFound
		} else {
			fullIndexPath := utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(ff.requestPath, "/"))
			err := ff.fs.checkResolvedAccess(ff.requestPath, false)
			var realPath string
			if err == nil {
				realPath, err = idx.GetRealPathForMutation(userScope, fullIndexPath)
			}
			if err != nil {
				valid = false
				operationStatus = webDAVPropertyErrorStatus(err)
			} else if openedFile, ok := ff.File.(*os.File); !ok {
				valid = false
				operationStatus = http.StatusInternalServerError
			} else if originalInfo, err := webDAVFileStat(openedFile); err != nil {
				valid = false
				operationStatus = webDAVPropertyErrorStatus(err)
			} else if !webDAVFileMtimeRepresentable(originalInfo.ModTime()) {
				valid = false
				operationStatus = http.StatusConflict
			} else if err := webDAVSetFileMtime(openedFile, *mtime); err != nil {
				valid = false
				operationStatus = webDAVChtimesErrorStatus(err)
			} else if updatedInfo, err := webDAVFileStat(openedFile); err != nil {
				valid = false
				operationStatus = http.StatusInternalServerError
				if restoreErr := restoreWebDAVModificationTime(openedFile, originalInfo.ModTime()); restoreErr != nil {
					logger.Errorf("failed to restore mtime after WebDAV timestamp verification error for %s: %v", realPath, restoreErr)
					operationStatus = http.StatusInternalServerError
				}
			} else if !updatedInfo.ModTime().Equal(*mtime) {
				valid = false
				operationStatus = http.StatusConflict
				if restoreErr := restoreWebDAVModificationTime(openedFile, originalInfo.ModTime()); restoreErr != nil {
					logger.Errorf("failed to restore mtime after unsupported WebDAV timestamp for %s: %v", realPath, restoreErr)
					operationStatus = http.StatusInternalServerError
				}
			} else if shouldRefreshIndexAfterPut(ff.fs.source) {
				go files.RefreshIndex(ff.fs.source, filepath.Dir(realPath), true, false) //nolint:errcheck
			}
		}
	}
	propStats := make(map[int][]webdav.Property)
	for _, result := range results {
		status := result.status
		if valid && status == http.StatusOK {
			propStats[http.StatusOK] = append(propStats[http.StatusOK], result.prop)
		} else if !valid && status == http.StatusOK {
			if operationStatus != 0 {
				propStats[operationStatus] = append(propStats[operationStatus], result.prop)
			} else {
				propStats[http.StatusFailedDependency] = append(propStats[http.StatusFailedDependency], result.prop)
			}
		} else {
			propStats[status] = append(propStats[status], result.prop)
		}
	}
	var propstats []webdav.Propstat
	for status, props := range propStats {
		propstats = append(propstats, webdav.Propstat{Props: props, Status: status})
	}
	return propstats, nil
}

var webDAVFileStat = func(file *os.File) (os.FileInfo, error) {
	return file.Stat()
}

var webDAVSetFileMtime = setWebDAVFileMtime

// The accepted seconds are bounded both by the Linux 32-bit timespec minimum
// and by time.Time.UnixNano's documented range.
const minWebDAVLastModifiedUnixSeconds int64 = -1 << 31
const maxWebDAVLastModifiedUnixSeconds int64 = (1<<63 - 1) / int64(time.Second)

func webDAVLastModifiedTime(seconds int64) (time.Time, bool) {
	if seconds < minWebDAVLastModifiedUnixSeconds || seconds > maxWebDAVLastModifiedUnixSeconds {
		return time.Time{}, false
	}
	value := time.Unix(seconds, 0)
	if value.IsZero() || value.Unix() != seconds {
		return time.Time{}, false
	}
	if _, ok := webDAVUnixNano(value); !ok {
		return time.Time{}, false
	}
	return value, true
}

const (
	minWebDAVUnixNanoSeconds   int64 = -9_223_372_037
	minWebDAVUnixNanoRemainder       = 145_224_192
	maxWebDAVUnixNanoSeconds   int64 = 9_223_372_036
	maxWebDAVUnixNanoRemainder       = 854_775_807
)

func webDAVUnixNano(value time.Time) (int64, bool) {
	seconds := value.Unix()
	nanoseconds := int64(value.Nanosecond())
	if seconds < minWebDAVUnixNanoSeconds || seconds > maxWebDAVUnixNanoSeconds {
		return 0, false
	}
	if seconds == minWebDAVUnixNanoSeconds && nanoseconds < minWebDAVUnixNanoRemainder {
		return 0, false
	}
	if seconds == maxWebDAVUnixNanoSeconds && nanoseconds > maxWebDAVUnixNanoRemainder {
		return 0, false
	}
	return value.UnixNano(), true
}

func restoreWebDAVModificationTime(file *os.File, original time.Time) error {
	if err := webDAVSetFileMtime(file, original); err != nil {
		return fmt.Errorf("file descriptor timestamp restore failed: %w", err)
	}
	info, err := webDAVFileStat(file)
	if err != nil {
		return fmt.Errorf("file descriptor restore verification failed: %w", err)
	}
	if !info.ModTime().Equal(original) {
		return fmt.Errorf("mtime restore verification got %v, want %v", info.ModTime(), original)
	}
	return nil
}

func webDAVChtimesErrorStatus(err error) int {
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EOVERFLOW) || errors.Is(err, syscall.ERANGE) {
		return http.StatusConflict
	}
	return webDAVPropertyErrorStatus(err)
}

func webDAVPropertyErrorStatus(err error) int {
	switch {
	case errors.Is(err, os.ErrPermission), errors.Is(err, commonerrors.ErrPathEscapesScope), errors.Is(err, commonerrors.ErrAccessDenied), errors.Is(err, commonerrors.ErrNotViewable):
		return http.StatusForbidden
	case errors.Is(err, os.ErrNotExist), errors.Is(err, commonerrors.ErrNotIndexed):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// closes the file and if a client-requested mtime was captured for a new file, applies it after the write completes
func (ff *filteredFile) Close() error {
	err := ff.File.Close()
	if err != nil {
		return err
	}
	if !ff.desiredMtime.IsZero() {
		dir, ok := ff.fs.fs.(webdav.Dir)
		if ok {
			realPath := filepath.Join(string(dir), filepath.FromSlash(ff.requestPath))
			if chtimesErr := os.Chtimes(realPath, time.Now(), ff.desiredMtime); chtimesErr != nil {
				logger.Errorf("failed to set mtime on %s: %v", realPath, chtimesErr)
			}
		}
	}
	return nil
}

func (ff *filteredFile) Readdir(count int) ([]os.FileInfo, error) {
	// If not a directory, use the underlying file's Readdir
	if !ff.isDir {
		return ff.File.Readdir(count)
	}

	// Pass the requestPath (without scope) to getCachedFileInfo
	// FileInfoFaster will apply the user's scope internally
	fileInfo, err := ff.fs.getFileInfo(ff.requestPath, true)
	if err != nil {
		logger.Debugf("readdir: getFileInfo failed for requestPath=%s: %v", ff.requestPath, err)
		// Handle errors gracefully - return empty directory for access/indexing issues
		// This is especially important when user's scope points to a non-viewable directory
		if errors.Is(err, commonerrors.ErrAccessDenied) ||
			errors.Is(err, commonerrors.ErrNotIndexed) ||
			errors.Is(err, commonerrors.ErrNotViewable) {
			logger.Debugf("readdir: access issue for %s: %v - returning empty", ff.requestPath, err)
			return []os.FileInfo{}, nil
		}
		// Other errors - propagate them
		return nil, err
	}

	// Build os.FileInfo list directly from FileInfoFaster's filtered results
	// No need to read from underlying filesystem - FileInfoFaster already filtered by permissions
	entries := make([]os.FileInfo, 0, len(fileInfo.Files)+len(fileInfo.Folders))

	// Add folders first (common convention)
	for _, folder := range fileInfo.Folders {
		entries = append(entries, &fileInfoWrapper{ItemInfo: folder})
	}

	// Add files
	for _, file := range fileInfo.Files {
		entries = append(entries, &fileInfoWrapper{ItemInfo: file.ItemInfo})
	}

	// Handle count parameter
	if count > 0 && len(entries) > count {
		return entries[:count], nil
	}
	return entries, nil
}

// quotaPutFile stages WebDAV PUT writes through a temp file when storage quotas apply.
type quotaPutFile struct {
	*filteredFile
	tempPath      string
	written       int64
	writeErr      error
	quotaCtx      quota.UploadContext
	quotaReserved bool
	totalSize     int64
	hasTotalSize  bool
	contentLength int64
	sourceName    string
	realPath      string
}

func (f *quotaPutFile) Write(p []byte) (int, error) {
	n, err := f.File.Write(p)
	f.written += int64(n)
	if err != nil {
		f.writeErr = err
	}
	return n, err
}

func (f *quotaPutFile) Close() error {
	if f.tempPath == "" {
		return f.filteredFile.Close()
	}

	if err := f.File.Close(); err != nil {
		_ = os.Remove(f.tempPath)
		if f.quotaReserved {
			releaseUploadQuota(f.quotaCtx.SessionID)
		}
		return err
	}

	if f.writeErr != nil {
		_ = os.Remove(f.tempPath)
		if f.quotaReserved {
			releaseUploadQuota(f.quotaCtx.SessionID)
		}
		return f.writeErr
	}

	stillReserved, finalizeErr := finalizeQuotaPut(f.quotaCtx, f.tempPath, f.realPath, f.sourceName, f.written, f.totalSize, f.hasTotalSize, f.contentLength)
	if finalizeErr != nil {
		if f.quotaReserved && stillReserved {
			releaseUploadQuota(f.quotaCtx.SessionID)
		}
		if !stillReserved {
			f.quotaReserved = false
		}
		return finalizeErr
	}
	f.quotaReserved = false

	if !f.desiredMtime.IsZero() {
		if chtimesErr := os.Chtimes(f.realPath, time.Now(), f.desiredMtime); chtimesErr != nil {
			logger.Errorf("failed to set mtime on %s: %v", f.realPath, chtimesErr)
		}
	}
	return nil
}

func (ffs *filteredFileSystem) sourceFilePerms() users.SourceFilePermissions {
	return ffs.filePerms
}

func (ffs *filteredFileSystem) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if !ffs.sourceFilePerms().Create {
		return fmt.Errorf("create permission required")
	}

	// Check access before creating directory
	if err := ffs.checkAccess(name); err != nil {
		logger.Debugf("Mkdir: access denied for %s: %v", name, err)
		return err
	}

	if err := ffs.checkScopePath(name, false); err != nil {
		logger.Debugf("Mkdir: scope check denied for %s: %v", name, err)
		return err
	}
	if err := ffs.checkResolvedAccess(name, false); err != nil {
		return err
	}

	ffs.destMutated = true
	if err := ffs.fs.Mkdir(ctx, name, perm); err != nil {
		return err
	}
	activity.RecordWebDAVUser(ffs.httpReq, ffs.user, activitydb.Entry{
		EventType: activitydb.EventUpload,
		Source:    ffs.source,
		Path:      name + "/",
		Details: activitydb.Details{
			Source: ffs.source,
			Path:   name + "/",
		},
	})
	return nil
}

func (ffs *filteredFileSystem) OpenFile(ctx context.Context, requestPath string, flag int, perm os.FileMode) (webdav.File, error) {
	isProppatch := ffs.httpReq != nil && ffs.httpReq.Method == "PROPPATCH"
	if isProppatch && flag&os.O_RDWR != 0 {
		flag = webDAVProppatchOpenFlags(flag)
	}
	// Check if this is a write operation
	isWrite := !isProppatch && ((flag&os.O_WRONLY) != 0 || (flag&os.O_RDWR) != 0 || (flag&os.O_CREATE) != 0)
	isReplaceWrite := isWrite && ((flag&os.O_TRUNC) != 0 || (flag&os.O_CREATE) != 0)

	if isWrite {
		// Check user permissions first
		if !ffs.sourceFilePerms().Create && !ffs.sourceFilePerms().Modify {
			return nil, fmt.Errorf("write permission required")
		}

		// For write operations, check access
		if err := ffs.checkAccess(requestPath); err != nil {
			logger.Debugf("OpenFile: write access denied for %s: %v", requestPath, err)
			return nil, err
		}

		// A symlinked component must not carry the write outside the scope
		if err := ffs.checkScopePath(requestPath, false); err != nil {
			logger.Debugf("OpenFile: scope check denied for %s: %v", requestPath, err)
			return nil, err
		}
		if err := ffs.checkResolvedAccess(requestPath, false); err != nil {
			return nil, err
		}

		if (flag&os.O_CREATE) != 0 && !ffs.sourceFilePerms().Create {
			if err := ffs.requireCreatePermissionForNewFile(requestPath); err != nil {
				return nil, err
			}
		}
	} else {
		// A symlinked component must not carry the read outside the scope
		if err := ffs.checkScopePath(requestPath, false); errors.Is(err, os.ErrPermission) {
			logger.Debugf("OpenFile: read denied by scope for %s", requestPath)
			return nil, os.ErrPermission
		}
		if err := ffs.checkResolvedAccess(requestPath, false); err != nil {
			return nil, err
		}
	}

	var desiredMtime time.Time
	if isReplaceWrite && ffs.httpReq != nil && flag&os.O_CREATE != 0 {
		if raw := ffs.httpReq.Header.Get("X-OC-Mtime"); raw != "" {
			if seconds, parseErr := strconv.ParseFloat(raw, 64); parseErr == nil {
				desiredMtime = time.Unix(int64(seconds), 0)
			} else {
				logger.Debugf("OpenFile: invalid X-OC-Mtime header %q for %s: %v", raw, requestPath, parseErr)
			}
		}
	}

	// During a WebDAV COPY the engine owns quota (admit before copyFiles,
	// Finalize after): COPY requests carry no Content-Length, so the upload
	// branch below would refuse the write outright (unknown size under quota)
	// and, staging through a temp file, double-charge if it didn't. Writes go
	// straight to the destination; copyAdmission is set only for the library
	// COPY window and cleared by the dispatch.
	if isReplaceWrite && ffs.httpReq != nil && ffs.copyAdmission == nil {
		userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source)
		if scopeErr == nil {
			rel := strings.TrimPrefix(requestPath, "/")
			fullIndexPath := utils.JoinScopedIndexPath(userScope, rel)
			idx := indexing.GetIndex(ffs.source)
			if idx != nil {
				sourcePath := idx.Path
				if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
					sourcePath = sourceInfo.Path
				}
				principal := quota.PrincipalForUpload(ffs.user, 0, "")
				if state.HasApplicableQuotas(principal, sourcePath, fullIndexPath, "", 0) {
					realPath, pathErr := idx.GetRealPathForMutation(userScope, fullIndexPath)
					if pathErr != nil {
						_, clientErr := sanitizePutPathError(pathErr)
						return nil, clientErr
					}
					if stat, statErr := os.Stat(realPath); statErr == nil && stat.IsDir() {
						return nil, fmt.Errorf("path is a directory")
					}
					totalSize, hasTotalSize, sizeErr := parsePutTotalSize(ffs.httpReq)
					if sizeErr != nil {
						return nil, sizeErr
					}
					sessionID := newQuotaSessionID()
					quotaCtx := buildUploadQuotaContext(principal, ffs.source, sourcePath, fullIndexPath, realPath, "", 0, sessionID, totalSize, hasTotalSize)
					if quotaErr := checkUploadQuota(quotaCtx); quotaErr != nil {
						return nil, quotaErr
					}

					if err := os.MkdirAll(filepath.Dir(realPath), fileutils.EffectiveDirPerm()); err != nil {
						return nil, err
					}
					tempPath := uploadTempPath(realPath, sessionID)
					tempFile, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileutils.PermFile)
					if err != nil {
						releaseUploadQuota(sessionID)
						return nil, err
					}

					return &quotaPutFile{
						filteredFile: &filteredFile{
							File:         tempFile,
							fs:           ffs,
							requestPath:  requestPath,
							isDir:        false,
							desiredMtime: desiredMtime,
						},
						tempPath:      tempPath,
						quotaCtx:      quotaCtx,
						quotaReserved: true,
						totalSize:     totalSize,
						hasTotalSize:  hasTotalSize,
						contentLength: ffs.httpReq.ContentLength,
						sourceName:    ffs.source,
						realPath:      realPath,
					}, nil
				}
			}
		}
	}

	if isWrite {
		ffs.destMutated = true
	}
	file, err := ffs.fs.OpenFile(ctx, requestPath, flag, perm)
	if err != nil {
		return nil, err
	}

	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}

	// Wrap the file to filter directory listings
	// name is the request path (without user scope)
	return &filteredFile{
		File:         file,
		fs:           ffs,
		requestPath:  requestPath,
		isDir:        stat.IsDir(),
		desiredMtime: desiredMtime,
	}, nil
}

func (ffs *filteredFileSystem) RemoveAll(ctx context.Context, requestPath string) error {
	if !ffs.sourceFilePerms().Delete {
		return fmt.Errorf("delete permission required")
	}

	// Check access before deleting
	if err := ffs.checkAccess(requestPath); err != nil {
		logger.Debugf("RemoveAll: access denied for %s: %v", requestPath, err)
		return err
	}
	if err := ffs.checkDescendantAccessForRemove(requestPath); err != nil {
		return err
	}
	if err := ffs.checkScopePath(requestPath, true); err != nil {
		logger.Debugf("RemoveAll: scope check denied for %s: %v", requestPath, err)
		return err
	}
	// The API delete path frees the deleted bytes from the quota counters. Do the same
	// here: a WebDAV DELETE, and the MOVE/COPY over an existing destination that the
	// WebDAV library implements as RemoveAll + Rename/copy.
	//
	// Exception (M8): when an in-flight engine admission owns this destination path,
	// its replacement was already credited per-meter at admission, so the delete
	// accounting must be skipped — applying it would subtract the same bytes twice.
	// The skip keys strictly on the admission-owned destination path (request path
	// for the library's MOVE/COPY shapes, index path for every shape), never on the
	// ownCloud chunked-upload staging flag: chunk files were charged on PUT and
	// their deletes must keep freeing quota.
	owningAdm := ffs.owningAdmission(requestPath)
	skipDeleteAccounting := owningAdm != nil
	if skipDeleteAccounting {
		logger.Debugf("RemoveAll: destination %s is owned by an in-flight copy/move admission; replacement already credited, skipping delete accounting", requestPath)
	}

	// The counters and the index speak source-relative paths, while requestPath is
	// relative to the user's scope, so join the scope the way OpenFile does.
	indexPath := requestPath
	if userScope, scopeErr := ffs.user.GetScopeForSourceName(ffs.source); scopeErr == nil {
		indexPath = utils.JoinScopedIndexPath(userScope, strings.TrimPrefix(requestPath, "/"))
	}

	var deleteBytes int64
	var isDir bool
	if info, err := ffs.fs.Stat(ctx, requestPath); err != nil {
		logger.Debugf("RemoveAll: cannot stat %s before deleting, quota not adjusted: %v", requestPath, err)
	} else if info.IsDir() {
		isDir = true
		deleteBytes, _ = state.IndexedPathBytes(ffs.source, indexPath, true)
	} else {
		deleteBytes = info.Size()
	}

	// Collect the adjustments before deleting: a directory delete also has to release
	// folder quotas nested under it, and their sizes come from the index.
	//
	// Admission-owned destinations (M8) skip the covering Deltas — the
	// admission already credited the replaced bytes per meter. But nested
	// folder quotas rooted inside the overwritten directory must still be
	// reset (C5): their counters held the deleted destination's bytes and
	// would otherwise keep them forever. The exception: quotas the owning
	// admission itself tracks (C4) settle via its baseline nets at
	// Finalize/ReconcileFailed, so resetting them here too would
	// double-relieve the replaced bytes.
	var adjustments state.DeleteAdjustments
	if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
		adjustments = state.PrepareAccountedDelete(ffs.user, ffs.source, sourceInfo.Path, indexPath, "", isDir, deleteBytes)
	}

	ffs.destMutated = true
	if err := ffs.fs.RemoveAll(ctx, requestPath); err != nil {
		return err
	}
	if skipDeleteAccounting {
		// Never reset a quota covering the destination itself (including one
		// rooted at ToIndexPath — admission credited and settles it) or a
		// nested quota the admission tracks (settled via C4 baseline nets).
		covering := map[string]bool{}
		if sourceInfo, ok := settings.Config.Server.NameToSource[ffs.source]; ok {
			for _, fq := range state.ApplicableFolderQuotas(sourceInfo.Path, owningAdm.Req.ToIndexPath, ffs.user.ID) {
				covering[fq.ID] = true
			}
		}
		resets := adjustments.Resets[:0]
		for _, id := range adjustments.Resets {
			if !covering[id] && !owningAdm.TracksNestedQuota(id) {
				resets = append(resets, id)
			}
		}
		if len(resets) > 0 {
			if err := state.ApplyAccountedDelete(state.DeleteAdjustments{Resets: resets}); err != nil {
				logger.Warningf("quota reset after webdav delete failed: %v", err)
			}
		}
	} else if err := state.ApplyAccountedDelete(adjustments); err != nil {
		logger.Warningf("quota adjust after webdav delete failed: %v", err)
	}
	activity.RecordWebDAVUser(ffs.httpReq, ffs.user, activitydb.Entry{
		EventType: activitydb.EventDelete,
		Source:    ffs.source,
		Path:      requestPath,
		Details: activitydb.Details{
			Source: ffs.source,
			Path:   requestPath,
		},
	})
	return nil
}

func (ffs *filteredFileSystem) Rename(ctx context.Context, oldPath, newPath string) error {
	if !ffs.sourceFilePerms().Modify {
		return fmt.Errorf("modify permission required")
	}

	// Check access for both old and new paths
	if err := ffs.checkAccess(oldPath); err != nil {
		logger.Debugf("Rename: access denied for source %s: %v", oldPath, err)
		return err
	}

	if err := ffs.checkAccess(newPath); err != nil {
		logger.Debugf("Rename: access denied for destination %s: %v", newPath, err)
		return err
	}

	// Neither the moved entry nor the destination may resolve through a
	// symlink outside the scope.
	if err := ffs.checkScopePath(oldPath, true); err != nil {
		logger.Debugf("Rename: scope check denied for source %s: %v", oldPath, err)
		return err
	}
	if err := ffs.checkScopePath(newPath, false); err != nil {
		logger.Debugf("Rename: scope check denied for destination %s: %v", newPath, err)
		return err
	}

	skipCopyMoveQuota := ffs.skipRenameActivityFrom != "" && oldPath == ffs.skipRenameActivityFrom

	// Preflight admits the move (descendant matrix + quota, M11) before the library
	// deletes an overwritten destination. Reuse that admission here. Only when no
	// admission exists — a direct Rename call outside the MOVE handler, e.g. the
	// library's internal staging rename — does Rename admit on its own.
	var admission *copymove.Admission
	if adm := ffs.takeWebDAVMoveAdmission(oldPath, newPath); adm != nil {
		admission = adm
	} else if !skipCopyMoveQuota {
		adm, admitErr := ffs.admitWebDAVCopyMove(ctx, ffs.httpReq, "move", oldPath, newPath)
		if admitErr != nil {
			if errors.Is(admitErr, copymove.ErrDescendantDenied) {
				return errDescendantAccessDenied
			}
			if _, ok := quota.AsError(admitErr); ok {
				return admitErr
			}
			if errors.Is(admitErr, os.ErrPermission) {
				return os.ErrPermission
			}
			return admitErr
		}
		if adm != nil {
			admission = adm
			// Expose through the same slot preflight uses so the library's
			// RemoveAll(destination) during this rename sees the owned path.
			ffs.moveAdmission = admission
			ffs.moveAdmissionOld = path.Clean(oldPath)
			ffs.moveAdmissionNew = path.Clean(newPath)
		}
	}
	if admission != nil {
		defer func() {
			// Rename consumed the admission; clear the slot so the handler's
			// deferred release is a no-op and the owned-path skip cannot leak
			// into a later operation on this filesystem.
			if ffs.moveAdmission == admission {
				ffs.moveAdmission = nil
				ffs.moveAdmissionOld, ffs.moveAdmissionNew = "", ""
			}
		}()
	}

	ffs.destMutated = true
	if err := ffs.fs.Rename(ctx, oldPath, newPath); err != nil {
		// The library deleted any overwritten destination before this
		// rename ran, and this function's deferred slot-clear makes the
		// handler's release a no-op — so this branch owns the settle.
		// Reconcile by measure instead of aborting: the destination's
		// credited bytes must be released when the rename failed after
		// the delete.
		if reconcileErr := copymove.ReconcileFailed(admission); reconcileErr != nil {
			if retryErr := copymove.ReconcileFailed(admission); retryErr != nil {
				logger.Warningf("copymove reconcile after failed webdav rename failed: %v (retry: %v)", reconcileErr, retryErr)
			}
		}
		return err
	}
	// Finalize: commit-time re-measure (M9), source-leg debit, dual-path rule
	// relocation (M10), share reconciliation — engine-owned. The chunked-upload
	// staging rename intentionally skips all of it (billed on PUT).
	if admission != nil {
		if finalizeErr := copymove.Finalize(admission); finalizeErr != nil {
			// One bounded retry: a failed re-measure/commit retains the
			// reservation and Finalize is idempotent across legs.
			if retryErr := copymove.Finalize(admission); retryErr != nil {
				logger.Warningf("copymove finalize after webdav move failed: %v (retry: %v)", finalizeErr, retryErr)
			}
		}
	}
	if ffs.skipRenameActivityFrom != "" && oldPath == ffs.skipRenameActivityFrom {
		return nil
	}
	activity.RecordWebDAVUser(ffs.httpReq, ffs.user, activitydb.Entry{
		EventType:  activitydb.EventMove,
		Source:     ffs.source,
		Path:       oldPath,
		TargetPath: newPath,
		Details: activitydb.Details{
			Source:     ffs.source,
			Path:       oldPath,
			TargetPath: newPath,
		},
	})
	return nil
}

func (ffs *filteredFileSystem) Stat(ctx context.Context, requestPath string) (os.FileInfo, error) {
	// A symlinked component must not carry the stat outside the scope
	if err := ffs.checkScopePath(requestPath, false); errors.Is(err, os.ErrPermission) {
		return nil, os.ErrPermission
	}

	// Try to get file info (uses cache if available, FileInfoFaster otherwise)
	_, err := ffs.getFileInfo(requestPath, false)
	if err == nil {
		// Successfully got info - use underlying filesystem
		return ffs.fs.Stat(ctx, requestPath)
	}

	// Handle specific error cases
	if errors.Is(err, commonerrors.ErrAccessDenied) || errors.Is(err, commonerrors.ErrNotViewable) {
		return nil, os.ErrPermission
	}

	// For not indexed, check if it's viewable
	if errors.Is(err, commonerrors.ErrNotIndexed) {
		// Use checkAccess to determine if viewable
		if accessErr := ffs.checkAccess(requestPath); accessErr != nil {
			return nil, os.ErrPermission
		}
		// Viewable - allow underlying filesystem
		return ffs.fs.Stat(ctx, requestPath)
	}

	// For other errors (like file not found), let underlying filesystem handle it
	return ffs.fs.Stat(ctx, requestPath)
}

// webDAVHandler serves WebDAV requests.
func webDAVHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	source := r.PathValue("source")
	filePerms, err := effectiveFilePerms(d, source)
	if err != nil {
		return http.StatusForbidden, err
	}
	if status, permErr := webDAVMethodPermission(r.Method, filePerms); permErr != nil {
		return status, permErr
	}
	if isWebDAVWriteMethod(r.Method) {
		if status, roErr := denyIfSourceReadOnly(source); roErr != nil {
			return status, roErr
		}
	}
	requestPath := utils.AddTrailingSlashIfNotExists(r.PathValue("path"))
	if !strings.HasPrefix(requestPath, "/") {
		requestPath = "/" + requestPath
	}
	_, userScope, err := files.CheckPermissions(utils.FileOptions{
		FollowSymlinks: false,
		Path:           requestPath,
		Source:         source,
		ShowHidden:     true,
		HideFileExt:    d.User.HideFileExt,
	}, d.User)
	if err != nil {
		return http.StatusForbidden, err
	}

	idx := indexing.GetIndex(source)
	if idx == nil {
		return http.StatusNotFound, fmt.Errorf("source %s not found", source)
	}

	// Get the user's scope to determine the WebDAV root directory
	// Resolve the scope path to get the real filesystem root for WebDAV
	// This is the root directory that WebDAV will use to resolve relative paths.
	// userScope is an index path (e.g. "/", "/public"); strip the leading "/" so
	// filepath.Join inside GetRealPath does not treat it as a host-absolute path
	// and discard idx.Path (e.g. Join(sourceRoot, "/") would become "/").
	scopeRel := strings.TrimPrefix(userScope, "/")
	scopePath, _, err := idx.GetRealPath(scopeRel)
	if err != nil {
		return http.StatusNotFound, err
	}

	// Construct the WebDAV prefix from BaseURL
	webDavPrefix := settings.Config.Http.BaseURL + "dav"
	prefix := webDavPrefix + "/" + source
	// Wrap the filesystem to filter directory listings using FileInfoFaster
	// We pass requestPath (without scope) to FileInfoFaster, which applies scope internally
	filteredFS := &filteredFileSystem{
		fs:        webdav.Dir(scopePath),
		source:    source,
		user:      d.User,
		filePerms: filePerms,
		httpReq:   r,
	}

	if r.Method == http.MethodOptions {
		return writeWebDAVOptions(w, r, filteredFS, prefix, filePerms)
	}

	wd := &webdav.Handler{
		Prefix:     prefix,
		FileSystem: filteredFS,
		LockSystem: idx.WebdavLock,
		Logger: func(req *http.Request, err error) {
			if err != nil {
				errStr := err.Error()
				// Filter out expected/benign errors that don't indicate actual failures
				if strings.Contains(errStr, "no such file or directory") ||
					strings.Contains(errStr, "skip this directory") {
					return
				}
				logger.Errorf("webdav handler failed on path %s: %s", req.URL.Path, err)
			}
		},
	}

	// ownCloud-style chunked upload: the client PUTs `<name>-chunk-<n>` files as ordinary uploads
	// and finishes by moving the last chunk to `<name>`; the chunks are concatenated here, and the
	// final placement is left to the handler below so locks and `Overwrite` keep working.
	if r.Method == "MOVE" {
		if handled, status, err := owncloudChunkedMove(w, r, wd, filteredFS, requestPath, scopePath, prefix); handled {
			if status != 0 {
				return status, err
			}
			return 0, nil
		}
		// Admit the destination quota before the library can delete an overwritten destination.
		if status, err := preflightWebDAVMove(w, r, filteredFS, requestPath, prefix); status != 0 {
			return status, err
		}
		// Releases the preflight reservation if the library returns without calling Rename.
		defer releaseWebDAVMoveAdmission(filteredFS)
	}
	if r.Method == "COPY" {
		// Admit before the library copies: descendant matrix (M5/M11 at this
		// surface) and destination quota with per-meter overwrite credit (M8).
		// COPY requests carry no Content-Length, so the upload-quota branch in
		// OpenFile charges nothing during copyFiles; the engine Finalize is the
		// sole quota charger for the copy.
		admission, status, err := preflightWebDAVCopy(w, r, filteredFS, requestPath, prefix)
		if status != 0 {
			return status, err
		}
		defer func() { filteredFS.copyAdmission = nil }()

		srcRealPath := filepath.Join(scopePath, requestPath)
		sw := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
		wd.ServeHTTP(sw, r)
		if sw.status >= 300 {
			// The library may have partially written the destination
			// (or deleted an overwritten one) before failing. When a
			// mutation reached disk, reconcile by measure; the flag
			// keeps benign pre-mutation refusals (423/412/409/403) on
			// the plain-Abort path with no destination walk.
			if filteredFS.destMutated {
				if reconcileErr := copymove.ReconcileFailed(admission); reconcileErr != nil {
					if retryErr := copymove.ReconcileFailed(admission); retryErr != nil {
						logger.Warningf("copymove reconcile after failed webdav copy failed: %v (retry: %v)", reconcileErr, retryErr)
					}
				}
			} else {
				copymove.Abort(admission)
			}
			return 200, nil
		}
		if destRealPath, ok := resolveDestination(r, prefix, scopePath); ok {
			if err := fileutils.PreserveModTimes(srcRealPath, destRealPath); err != nil {
				logger.Debugf("could not preserve modification time on webdav copy: %v", err)
			}
		}
		if admission != nil {
			if finalizeErr := copymove.Finalize(admission); finalizeErr != nil {
				if retryErr := copymove.Finalize(admission); retryErr != nil {
					logger.Warningf("copymove finalize after webdav copy failed: %v (retry: %v)", finalizeErr, retryErr)
				}
			}
		}
		return 200, nil
	}
	wd.ServeHTTP(w, r)
	return 200, nil // errors and responses (XML-formatted) are handled by webdav handler
}

// writeWebDAVOptions answers OPTIONS directly so the Allow/DAV headers reflect
// the methods this server actually supports and the user's permissions, instead
// of the webdav library's hardcoded advertisement (which includes LOCK etc.).
func writeWebDAVOptions(w http.ResponseWriter, r *http.Request, ffs *filteredFileSystem, prefix string, perms users.SourceFilePermissions) (int, error) {
	rest, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok || (rest != "" && rest[0] != '/') {
		return http.StatusNotFound, fmt.Errorf("request path %q outside webdav prefix %q", r.URL.Path, prefix)
	}
	requestPath := path.Clean("/" + rest)

	var candidates []string
	fi, err := ffs.Stat(r.Context(), requestPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if errors.Is(err, os.ErrPermission) {
			return http.StatusForbidden, err
		}
		return http.StatusInternalServerError, err
	}
	if err != nil {
		candidates = []string{http.MethodPut, "MKCOL"}
	} else if fi.IsDir() {
		candidates = []string{"PROPFIND", "PROPPATCH", http.MethodDelete, "COPY", "MOVE"}
	} else {
		candidates = []string{http.MethodGet, http.MethodHead, "PROPFIND", "PROPPATCH", http.MethodPut, http.MethodDelete, "COPY", "MOVE"}
	}

	_, roErr := denyIfSourceReadOnly(ffs.source)
	allowed := []string{http.MethodOptions}
	for _, m := range candidates {
		if roErr != nil && isWebDAVWriteMethod(m) {
			continue
		}
		if _, err := webDAVMethodPermission(m, perms); err == nil {
			allowed = append(allowed, m)
		}
	}

	w.Header().Set("Allow", strings.Join(allowed, ", "))
	w.Header().Set("DAV", "1")
	w.Header().Set("MS-Author-Via", "DAV")
	w.WriteHeader(http.StatusOK)
	return http.StatusOK, nil
}

func isWebDAVWriteMethod(method string) bool {
	switch method {
	case "MKCOL", http.MethodPut, http.MethodDelete, "COPY", "MOVE":
		return true
	default:
		return false
	}
}

func webDAVMethodPermission(method string, perms users.SourceFilePermissions) (int, error) {
	switch method {
	case "PROPFIND", "PROPPATCH", http.MethodOptions:
		if !perms.View {
			return http.StatusForbidden, fmt.Errorf("view permission required")
		}
	case http.MethodGet, http.MethodHead:
		if !perms.Download {
			return http.StatusForbidden, fmt.Errorf("download permission required")
		}
	case "MKCOL":
		if !perms.Create {
			return http.StatusForbidden, fmt.Errorf("create permission required")
		}
	case http.MethodPut:
		if !perms.Modify {
			return http.StatusForbidden, fmt.Errorf("modify permission required")
		}
	case http.MethodDelete:
		if !perms.Delete {
			return http.StatusForbidden, fmt.Errorf("delete permission required")
		}
	case "COPY":
		if !perms.Download || !perms.Create {
			return http.StatusForbidden, fmt.Errorf("copy permission required")
		}
	case "MOVE":
		if !perms.Modify {
			return http.StatusForbidden, fmt.Errorf("modify permission required")
		}
	default:
		return http.StatusForbidden, fmt.Errorf("webdav method %s not permitted", method)
	}
	return 0, nil
}

// statusResponseWriter records the status code written by the wrapped handler
type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusResponseWriter) WriteHeader(status int) {
	sw.status = status
	sw.ResponseWriter.WriteHeader(status)
}

// resolveDestination resolves the real fs path when doing a copy request
func resolveDestination(r *http.Request, prefix, scopePath string) (string, bool) {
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
	return filepath.Join(scopePath, rel), true
}
