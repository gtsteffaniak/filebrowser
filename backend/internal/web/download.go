package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
	"golang.org/x/time/rate"
)

// waitLimiterBytes applies rate limiting in chunks no larger than the limiter burst.
func waitLimiterBytes(ctx context.Context, lim *rate.Limiter, n int) error {
	for remaining := n; remaining > 0; {
		chunk := remaining
		if burst := lim.Burst(); burst > 0 && chunk > burst {
			chunk = burst
		}
		if chunk < 1 {
			chunk = 1
		}
		if err := lim.WaitN(ctx, chunk); err != nil {
			return err
		}
		remaining -= chunk
	}
	return nil
}

// throttledWriter wraps an io.Writer and rate-limits outbound bytes (streaming archives to the client).
type throttledWriter struct {
	w       io.Writer
	limiter *rate.Limiter
	ctx     context.Context
}

func newThrottledWriter(w io.Writer, limit rate.Limit, burst int, ctx context.Context) *throttledWriter {
	return &throttledWriter{
		w:       w,
		limiter: rate.NewLimiter(limit, burst),
		ctx:     ctx,
	}
}

func (tw *throttledWriter) Write(p []byte) (n int, err error) {
	n, err = tw.w.Write(p)
	if n > 0 {
		if waitErr := waitLimiterBytes(tw.ctx, tw.limiter, n); waitErr != nil && err == nil {
			err = waitErr
		}
	}
	return
}

type throttledReadSeeker struct {
	rs      io.ReadSeeker
	limiter *rate.Limiter
	ctx     context.Context
}

// NewThrottledReadSeeker rate-limits reads from an io.ReadSeeker.
func NewThrottledReadSeeker(rs io.ReadSeeker, limit rate.Limit, burst int, ctx context.Context) io.ReadSeeker {
	return &throttledReadSeeker{
		rs:      rs,
		limiter: rate.NewLimiter(limit, burst),
		ctx:     ctx,
	}
}

func (r *throttledReadSeeker) Read(p []byte) (n int, err error) {
	n, err = r.rs.Read(p)
	if n > 0 {
		if waitErr := waitLimiterBytes(r.ctx, r.limiter, n); waitErr != nil && err == nil {
			err = waitErr
		}
	}
	return
}

func (r *throttledReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return r.rs.Seek(offset, whence)
}

// downloadHandler serves the raw content of a file, multiple files, or directory in various formats.
// @Summary Download content of a file, multiple files, or directory
// @Description Returns the raw content of a file, multiple files, or a directory. Supports downloading files as archives in various formats.
// @Description
// @Description **Filename Encoding:**
// @Description - The Content-Disposition header will always include both:
// @Description   1. `filename="..."`: An ASCII-safe version of the filename for compatibility.
// @Description   2. `filename*=utf-8"...`: The full UTF-8 encoded filename (RFC 6266/5987) for modern clients.
// @Description
// @Description **Multiple Files:**
// @Description - Use repeated query parameters: `?file=file1.txt&file=file2.txt&file=file3.txt`
// @Description - This supports filenames containing commas and special characters
// @Tags Resources
// @Accept json
// @Param source query string true "Source name for the files (required)"
// @Param file query []string false "Scope-relative file paths (required unless sourceFile is used)"
// @Param sourceFile query string false "One source-relative path for a copied link, subject to the recipient's scope and permissions. Cannot be combined with file."
// @Param inline query bool false "If true, sets 'Content-Disposition' to 'inline'. Otherwise, defaults to 'attachment'."
// @Param algo query string false "Compression algorithm for archiving multiple files or directories. Options: 'zip' and 'tar.gz'. Default is 'zip'."
// @Success 200 {file} file "Raw file or directory content, or archive for multiple files"
// @Failure 202 {object} map[string]string "Modify permissions required"
// @Failure 400 {object} map[string]string "Invalid request path"
// @Failure 404 {object} map[string]string "File or directory not found"
// @Failure 500 {object} map[string]string "Internal server error"
// @Router /api/resources/download [get]
func downloadHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	query := r.URL.Query()
	source := query.Get("source")
	fileList := query["file"]

	// A copied link must identify the same item even when the recipient has
	// a different scope. Convert it back to the recipient's usual client path
	// before applying the standard download permissions and access rules.
	if paths, ok := query["sourceFile"]; ok {
		if len(paths) != 1 || len(fileList) != 0 {
			return http.StatusBadRequest, fmt.Errorf("sourceFile requires a single path and cannot be combined with file")
		}
		target, err := utils.SanitizePath(paths[0])
		if err != nil || !strings.HasPrefix(target, "/") {
			return http.StatusBadRequest, fmt.Errorf("invalid sourceFile path")
		}
		scope, err := d.User.GetScopeForSourceName(source)
		if err != nil {
			return http.StatusForbidden, errors.ErrDownloadNotAllowed
		}
		root := strings.TrimSuffix("/"+utils.CleanIndexPathSegment(scope), "/")
		if target != root && !strings.HasPrefix(target, root+"/") {
			return http.StatusNotFound, errors.ErrNotExist
		}
		relative := strings.TrimPrefix(target, root)
		return RawFilesHandler(w, r, d, source, []string{utils.JoinScopedIndexPath("/", relative)})
	}

	// Rule 1: Validate all user-provided file paths to prevent path traversal
	for i, filePath := range fileList {
		cleanPath, err := utils.SanitizePath(filePath)
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("invalid file path: %v", err)
		}
		fileList[i] = cleanPath
	}

	return RawFilesHandler(w, r, d, source, fileList)
}

// publicDownloadHandler serves the raw content of a file, multiple files, or directory via a public share.
// @Summary Download files from a public share
// @Description Downloads raw content from a public share. Supports single files, multiple files, or directories as archives. Enforces download limits (global or per-user) and blocks anonymous users when per-user limits are enabled.
// @Description
// @Description **Multiple Files:**
// @Description - Use repeated query parameters: `?file=file1.txt&file=file2.txt&file=file3.txt`
// @Description - This supports filenames containing commas and special characters
// @Tags Resources
// @Accept json
// @Produce octet-stream
// @Param hash query string true "Share hash for authentication"
// @Param file query []string true "File path (can be repeated for multiple files)"
// @Param inline query bool false "If true, sets 'Content-Disposition' to 'inline'. Otherwise, defaults to 'attachment'."
// @Param algo query string false "Compression algorithm for archiving multiple files or directories. Options: 'zip' and 'tar.gz'. Default is 'zip'."
// @Success 200 {file} file "Raw file or directory content, or archive for multiple files"
// @Failure 400 {object} map[string]string "Invalid request path or encoding"
// @Failure 403 {object} map[string]string "Download limit reached, anonymous access blocked, or share unavailable"
// @Failure 404 {object} map[string]string "Share not found, file not found, or share is an upload share"
// @Failure 500 {object} map[string]string "Internal server error"
// @Router /public/api/resources/download [get]
func publicDownloadHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if status, err := publicShareDownloadGate(d); err != nil {
		return status, err
	}

	files := r.URL.Query()["file"]
	if len(files) == 0 {
		files = []string{"/"}
	}

	sourceInfo, ok := settings.Config.Server.SourceMap[d.Share.SourcePath]
	if !ok {
		return http.StatusInternalServerError, fmt.Errorf("source not found for share")
	}
	actualSourceName := sourceInfo.Name

	fileList := []string{}
	for _, file := range files {
		cleanFile, err := utils.SanitizePath(file)
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("invalid file path: %v", err)
		}
		filePath := utils.JoinScopedIndexPath(d.Share.Path, cleanFile)
		fileList = append(fileList, filePath)
	}

	status, err := RawFilesHandler(w, r, d, actualSourceName, fileList)
	if err != nil {
		if err == errors.ErrDownloadNotAllowed {
			return http.StatusForbidden, errors.ErrDownloadNotAllowed
		}
		if err == errors.ErrUseMediaStream {
			return http.StatusForbidden, errors.ErrUseMediaStream
		}
		logger.Errorf("public share handler: error processing filelist: %v with error %v", files, err)
		return status, fmt.Errorf("error processing filelist: %v", files)
	}
	// Audit row is written inside RawFilesHandler via activity.RecordDownload.
	if downloadResponseRecordsActivity(status, err) {
		if recErr := state.IncrementShareDownloadCount(d.Share.Hash, d.User.Username); recErr != nil {
			logger.Errorf("public share handler: failed to increment share download count for %s: %v", d.Share.Hash, recErr)
		}
	}
	return status, nil
}

// publicShareDownloadGate enforces upload-share, disable-download, and download-counter rules for public share byte egress.
func publicShareDownloadGate(d *Context) (int, error) {
	if d.Share.ShareType == "upload" {
		return uploadShareReadNotFound()
	}
	if d.Share.DisableDownload {
		return http.StatusForbidden, fmt.Errorf("downloads are not allowed for this share")
	}
	if status, err := publicShareDownloadLimits(d); err != nil {
		return status, err
	}
	return 0, nil
}

func publicShareDownloadLimits(d *Context) (int, error) {
	if !d.Share.PerUserDownloadLimit && d.Share.DownloadsLimit > 0 && d.Share.Downloads >= d.Share.DownloadsLimit {
		return http.StatusForbidden, fmt.Errorf("share downloads limit reached")
	}
	if d.Share.PerUserDownloadLimit {
		if d.User.Username == "anonymous" {
			return http.StatusForbidden, fmt.Errorf("anonymous downloads are not allowed with per-user limits")
		}
		if d.Share.HasReachedUserLimit(d.User.Username) {
			return http.StatusForbidden, fmt.Errorf("user download limit reached for this share")
		}
	}
	return 0, nil
}

// publicShareMediaContentPolicy applies the same share view/download flags and download limits as other public content routes.
func publicShareMediaContentPolicy(d *Context) (int, error) {
	if d.Share.ShareType == "upload" {
		return http.StatusNotImplemented, fmt.Errorf("browsing is disabled for upload shares")
	}
	sourceInfo, ok := settings.Config.Server.SourceMap[d.Share.SourcePath]
	if !ok {
		return http.StatusNotFound, fmt.Errorf("source not found")
	}
	filePerms, err := effectiveFilePerms(d, sourceInfo.Name)
	if err != nil {
		return http.StatusForbidden, err
	}
	if !filePerms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view files in this source")
	}
	if !filePerms.Download {
		return http.StatusForbidden, fmt.Errorf("downloads are not allowed for this share")
	}
	return publicShareDownloadLimits(d)
}

func RawFilesHandler(w http.ResponseWriter, r *http.Request, d *Context, source string, fileList []string) (int, error) {
	if d.Share.Hash == "" {
		filePerms, err := effectiveFilePerms(d, source)
		if err != nil {
			return http.StatusForbidden, err
		}
		if !filePerms.Download {
			return http.StatusForbidden, fmt.Errorf("user is not allowed to download")
		}
	}

	if len(fileList) == 0 && d.Share.Hash == "" {
		return http.StatusBadRequest, fmt.Errorf("no files specified")
	}

	firstFilePath := fileList[0]
	var err error
	var status int
	var userscope string
	fileName := filepath.Base(firstFilePath)

	// modify all filepaths for user scope
	if d.Share.Hash == "" {
		userscope, err = d.User.GetScopeForSourceName(source)
		if err != nil {
			return http.StatusForbidden, err
		}
		for i, filePath := range fileList {
			fileList[i] = utils.JoinScopedIndexPath(userscope, filePath)
		}
	}
	firstFilePath = fileList[0]
	idx := indexing.GetIndex(source)
	if idx == nil {
		return http.StatusInternalServerError, fmt.Errorf("source %s is not available", source)
	}

	// Remember how many paths the caller originally requested. After the access filter
	// below shrinks the list, this count decides whether to serve raw vs. archive:
	// a multi-path request must always yield an archive even if only one path survives.
	originalCount := len(fileList)

	// For non-share downloads, silently filter out paths the user is denied access to.
	// Users should only download what they can see in the UI; a denied path must not
	// block the rest of the selection. If nothing remains after filtering, return 404
	// (same as a missing file) so that denied and nonexistent paths look identical.
	if d.Share.Hash == "" {
		permUser := accessCheckUsername(d)
		allowed := fileList[:0]
		for _, filePath := range fileList {
			if state.AccessPermitted(idx.Path, utils.IndexPathFromNormalized(filePath, true), permUser) {
				allowed = append(allowed, filePath)
			} else {
				logger.Debugf("download: skipping denied path for user %q", permUser)
			}
		}
		if len(allowed) == 0 {
			return realPathErrStatus(errors.ErrNotExist), errors.ErrNotExist
		}
		fileList = allowed
		firstFilePath = fileList[0]
		fileName = filepath.Base(firstFilePath)
	}

	// Build the display list from the filtered fileList so denied paths are never
	// recorded in the download activity log.
	displayFileList := ResolveDisplayFileList(d, source, fileList)

	var isDir bool
	if d.Share.Hash != "" {
		if d.Share.Path == "" {
			return http.StatusForbidden, fmt.Errorf("share has no path scope")
		}
		_, isDir, err = idx.GetRealPathScoped(d.Share.Path, firstFilePath)
	} else {
		_, isDir, err = idx.GetRealPathScoped(userscope, firstFilePath)
	}
	if err != nil {
		s := realPathErrStatus(err)
		if s == http.StatusNotFound {
			return s, errors.ErrNotExist
		}
		return s, err
	}

	if len(fileList) == 1 && !isDir && originalCount == 1 {
		forceInline := false
		forceInline, err = resolveDownloadInlineDisposition(fileName, r.URL.Query().Get("inline") == "true")
		if err != nil {
			return http.StatusForbidden, err
		}
		status, err = ServeSingleFile(w, r, d, source, firstFilePath, fileName, ServeSingleFileOptions{ForceInline: forceInline})
		if downloadResponseRecordsActivity(status, err) {
			activity.RecordDownload(r, toActor(d), source, displayFileList)
		}
		return status, err
	}

	status, err = BuildAndStreamArchive(w, r, d, source, fileList)
	if status == 0 && err == nil {
		status = http.StatusOK
	}
	if downloadResponseRecordsActivity(status, err) {
		activity.RecordDownload(r, toActor(d), source, displayFileList)
	}
	return status, err
}

func resolveDownloadInlineDisposition(fileName string, inlineRequested bool) (bool, error) {
	if !IsMediaStreamFile(fileName) {
		return inlineRequested, nil
	}
	if inlineRequested {
		return false, errors.ErrUseMediaStream
	}
	return false, nil
}

func downloadResponseRecordsActivity(status int, err error) bool {
	return err == nil && status >= http.StatusOK && status < http.StatusMultipleChoices
}
