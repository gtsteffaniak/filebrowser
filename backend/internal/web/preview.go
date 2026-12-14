package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

type FileCache interface {
	Store(ctx context.Context, key string, value []byte) error
	Load(ctx context.Context, key string) ([]byte, bool, error)
	Delete(ctx context.Context, key string) error
}

// isClientCancellation checks if an error is due to client cancellation (navigation away)
func isClientCancellation(ctx context.Context, err error) bool {
	// Check context state first
	if ctx.Err() == context.Canceled {
		return true
	}

	// Check if the error chain contains context cancellation
	return errors.Is(err, context.Canceled)
}

// nativeViewerDocExtensions are the folio document types the frontend opens in a viewer of its own
// instead of as an image rendered by the server, so they are left out of the viewer document list:
// pdf uses the browser PDF viewer in Preview.vue, epub uses epubViewer, and txt, md, htm and html
// are loaded as text and opened in the editor or markdown viewer.
var nativeViewerDocExtensions = map[string]bool{
	".pdf": true, ".epub": true,
	".txt": true, ".md": true, ".htm": true, ".html": true,
}

// viewerDocExtensions is the set of documents the viewer opens as an image rendered by the server
// through the "original" preview, with its dot-less sorted form for the frontend.
type viewerDocExtensions struct {
	officeConfigured bool
	alwaysOnlyOffice bool
	set              map[string]bool
	spa              []string
}

// viewerDocExtensionsCache holds the last built viewerDocExtensions. It is rebuilt only when the
// office settings it depends on change, so requests don't loop and sort on every call.
var viewerDocExtensionsCache atomic.Pointer[viewerDocExtensions]

// viewerDocExtensionsFor returns the cached viewer document extensions, rebuilding them when the
// office settings changed since the cached copy was built.
func viewerDocExtensionsFor() *viewerDocExtensions {
	officeConfigured := settings.OfficeIntegrationConfigured()
	alwaysOnlyOffice := settings.AlwaysUseOnlyOfficeEnabled()
	if c := viewerDocExtensionsCache.Load(); c != nil &&
		c.officeConfigured == officeConfigured && c.alwaysOnlyOffice == alwaysOnlyOffice {
		return c
	}
	c := buildViewerDocExtensions(officeConfigured, alwaysOnlyOffice)
	viewerDocExtensionsCache.Store(c)
	return c
}

// buildViewerDocExtensions derives the documents the viewer opens as a rendered image from what the
// server can actually render: the folio formats except those with their own frontend viewer, plus
// hwp and hwpx when an office converter is configured. It is empty when AlwaysUseOnlyOffice skips
// folio rendering (see iteminfo.HasDocConvertableExtension).
func buildViewerDocExtensions(officeConfigured, alwaysOnlyOffice bool) *viewerDocExtensions {
	c := &viewerDocExtensions{
		officeConfigured: officeConfigured,
		alwaysOnlyOffice: alwaysOnlyOffice,
		set:              map[string]bool{},
		spa:              []string{},
	}
	if alwaysOnlyOffice {
		return c
	}
	for ext := range iteminfo.FolioConvertable {
		if !nativeViewerDocExtensions[ext] {
			c.set[ext] = true
		}
	}
	if officeConfigured {
		c.set[".hwp"] = true
		c.set[".hwpx"] = true
	}
	c.spa = make([]string, 0, len(c.set))
	for ext := range c.set {
		c.spa = append(c.spa, strings.TrimPrefix(ext, "."))
	}
	sort.Strings(c.spa)
	return c
}

// isViewerOriginalPreview reports whether a preview request is the viewer opening a file the browser can't
// display by itself (camera RAW, HEIC/HEIF, rendered documents). Unlike a thumbnail, without it the file can't
// be opened at all, so it is served even when thumbnails are disabled. Documents pass when their extension is
// in the viewer document list served to the frontend as globalVars.docPreviewExtensions, so the list and this
// gate agree.
func isViewerOriginalPreview(previewSize, fileName, fileType string) bool {
	if previewSize != "original" {
		return false
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	if iteminfo.IsRawImage(ext) {
		return true
	}
	if fileType == "image/heic" || fileType == "image/heif" {
		return true
	}
	return viewerDocExtensionsFor().set[ext]
}

// previewHandler handles the preview request for images.
// @Summary Get image preview
// @Description Returns a preview image based on the requested path and size.
// @Tags Resources
// @Accept json
// @Produce json
// @Param path query string true "File path of the image to preview"
// @Param size query string false "Preview size ('small' or 'large'). Default is based on server settings.Config."
// @Success 200 {file} file "Preview image content"
// @Failure 202 {object} map[string]string "Download permissions required"
// @Failure 400 {object} map[string]string "Invalid request path"
// @Failure 404 {object} map[string]string "File not found"
// @Failure 415 {object} map[string]string "Unsupported file type for preview"
// @Failure 500 {object} map[string]string "Internal server error"
// @Failure 501 {object} map[string]string "Preview generation not implemented"
// @Router /api/resources/preview [get]
func previewHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	previewsDisabled := settings.Config.Server.DisablePreviews
	// Only the viewer's "original" requests can pass when previews are disabled (checked below once the file is known).
	if previewsDisabled && r.URL.Query().Get("size") != "original" {
		return http.StatusNotImplemented, fmt.Errorf("preview is disabled")
	}
	path := r.URL.Query().Get("path")
	source := r.URL.Query().Get("source")
	if path == "" {
		return http.StatusBadRequest, fmt.Errorf("invalid request path")
	}
	if source == "" {
		return http.StatusBadRequest, fmt.Errorf("source is required")
	}
	filePerms, err := effectiveFilePerms(d, source)
	if err != nil {
		return http.StatusForbidden, err
	}
	if !filePerms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view files in this source")
	}
	fileInfo, err := files.FileInfoFaster(utils.FileOptions{
		Path:           path,
		Source:         source,
		AlbumArt:       true, // Extract album art for audio previews
		Expand:         true,
		FollowSymlinks: true,
	}, d.User)
	if err != nil {
		logger.Errorf("error getting file info: %v", err)
		return ErrToStatus(err), err
	}
	d.FileInfo = *fileInfo
	if previewsDisabled && !isViewerOriginalPreview(r.URL.Query().Get("size"), fileInfo.Name, fileInfo.Type) {
		return http.StatusNotImplemented, fmt.Errorf("preview is disabled")
	}
	status, err := PreviewHelperFunc(w, r, d)
	if err != nil {
		// Error already logged in PreviewHelperFunc or its callees
		return ErrToStatus(err), err
	}
	return status, nil
}

// publicPreviewHandler handles the preview request for images from public shares.
// @Summary Get image/video preview from a public share
// @Description Returns a preview (thumbnail) for images or videos accessible via a public share. Preview generation can be disabled globally or per-share. Not available for upload-only shares.
// @Tags Resources
// @Accept json
// @Produce image/jpeg
// @Param hash query string true "Share hash for authentication"
// @Param path query string true "File path within the share to preview"
// @Param size query string false "Preview size: 'small' or 'large'. Default is based on server settings.Config."
// @Success 200 {file} file "Preview image content (JPEG)"
// @Failure 403 {object} map[string]string "Share unavailable or access denied"
// @Failure 404 {object} map[string]string "File not found, preview not available, or share is an upload share"
// @Failure 500 {object} map[string]string "Internal server error"
// @Failure 501 {object} map[string]string "Previews disabled globally or for this share"
// @Router /public/api/resources/preview [get]
func publicPreviewHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	// Checked first so an upload share answers the same whether previews are enabled or not.
	if d.Share.ShareType == "upload" {
		return uploadShareReadNotFound()
	}
	previewSize := r.URL.Query().Get("size")
	if (settings.Config.Server.DisablePreviews || d.Share.DisableThumbnails) &&
		!isViewerOriginalPreview(previewSize, d.FileInfo.Name, d.FileInfo.Type) {
		return http.StatusNotImplemented, fmt.Errorf("preview is disabled")
	}
	status, err := PreviewHelperFunc(w, r, d)
	if err != nil {
		logger.Errorf("public preview handler: error getting preview with error %v", err)
		return http.StatusNotFound, fmt.Errorf("preview not available for this item")
	}
	return status, err
}

func shouldServeOriginalPreview(ext string, resizable bool, realPath, previewSize string, fileSize int64) bool {
	if !resizable {
		return false
	}
	// HEIC/TIFF still need conversion for reliable web display.
	switch ext {
	case ".heic", ".heif", ".jxl", ".tiff", ".tif":
		return false
	}
	const maxSizeForOriginal = 256 * 1024 // 256KB
	if settings.Config.Server.DisableResize || fileSize < maxSizeForOriginal {
		return true
	}
	return preview.ShouldServeOriginalImage(realPath, previewSize)
}

// serveSVGPreview serves an SVG unchanged. The CSP stops scripts, external loads and
// framing even when the URL is opened directly instead of through an <img> tag.
func serveSVGPreview(w http.ResponseWriter, r *http.Request, file iteminfo.ExtendedFileInfo) (int, error) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	return rawFileHandler(w, r, file)
}

func rawFileHandler(w http.ResponseWriter, r *http.Request, file iteminfo.ExtendedFileInfo) (int, error) {
	fd, err := os.Open(file.RealPath)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	defer fd.Close()

	SetContentDisposition(w, r, file.Name, false)

	w.Header().Set("Cache-Control", "private")
	http.ServeContent(w, r, file.Name, file.ModTime, fd)
	return 0, nil
}

// getDirectoryPreview returns the previewable file at the given frame index (0–3) for motion preview.
// atPercentage maps to frame: 0→0, 1–25→1, 26–50→2, 51–100→3. The returned file is frameIndex % n where n is the number of previewable items.
func getDirectoryPreview(ctx context.Context, r *http.Request, d *Context, frameIndex int) (*iteminfo.ExtendedFileInfo, error) {
	// Build list of previewable item names in stable order (same as d.FileInfo.Files)
	var previewableNames []string
	for _, item := range d.FileInfo.Files {
		if !iteminfo.ShouldBubbleUpToFolderPreview(item.ItemInfo) {
			continue
		}
		previewableNames = append(previewableNames, item.Name)
	}
	if len(previewableNames) == 0 {
		return nil, fmt.Errorf("no previewable files found in directory")
	}
	// Cycle: 1 image → always 0; 2 images → 0,1,0,1; 3 → 0,1,2,0; 4 → 0,1,2,3
	index := frameIndex % len(previewableNames)
	name := previewableNames[index]

	source := d.FileInfo.Source
	path := utils.JoinPathAsUnix(d.FileInfo.Path, name)
	user := d.User
	if d.Share.Hash != "" {
		sourceInfo, ok := settings.Config.Server.SourceMap[d.Share.SourcePath]
		if !ok {
			return nil, fmt.Errorf("source not found for share")
		}
		source = sourceInfo.Name
		path = d.IndexPath + name
		user = d.ShareUser
	}
	// AlbumArt is needed for audio previews; Metadata is intentionally left off.
	// Thumbnails only read the file identity, so requesting full metadata would
	// force an ffprobe probe and a subtitle scan per frame on the fast path.
	fileInfo, err := files.FileInfoFaster(
		utils.FileOptions{
			Path:           path,
			Source:         source,
			AlbumArt:       true,
			FollowSymlinks: true,
		}, user)
	if err != nil {
		return nil, err
	}
	if d.Share.Hash != "" {
		idx := indexing.GetIndex(source)
		if idx == nil {
			return nil, fmt.Errorf("source not available")
		}
		userScope, scopeErr := d.ShareUser.GetScopeForSourceName(source)
		if scopeErr != nil {
			return nil, scopeErr
		}
		shareRel := strings.TrimPrefix(d.Share.Path, userScope)
		bound := utils.JoinScopedIndexPath(userScope, shareRel)
		childIndexPath := utils.JoinScopedIndexPath(userScope, path)
		realPath, _, rerr := idx.GetRealPathScoped(bound, childIndexPath)
		if rerr != nil {
			if index != 0 {
				return getDirectoryPreview(ctx, r, d, 0)
			}
			return nil, rerr
		}
		fileInfo.RealPath = realPath
	}
	tempCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, previewErr := preview.GetPreviewForFile(tempCtx, *fileInfo, "small", "", 0)
	cancel()
	if previewErr != nil {
		if !errors.Is(previewErr, context.Canceled) && !errors.Is(previewErr, context.DeadlineExceeded) {
			logger.Debugf("Skipping preview file in directory '%s': %s (error: %v)", d.FileInfo.Name, name, previewErr)
			// Fallback: try first item (frame 0) once so atPercentage=0 still works when another frame fails
			if index != 0 {
				return getDirectoryPreview(ctx, r, d, 0)
			}
		}
		return nil, previewErr
	}
	return fileInfo, nil
}

func PreviewHelperFunc(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	ctx := r.Context()
	if d.Ctx != nil {
		ctx = d.Ctx
	}

	previewSize := r.URL.Query().Get("size")
	if !(previewSize == "large" || previewSize == "original" || previewSize == "xlarge") {
		previewSize = "small"
	}
	if !d.FileInfo.HasPreview {
		return http.StatusBadRequest, fmt.Errorf("this item does not have a preview")
	}

	seekPercentage := 0
	percentage := r.URL.Query().Get("atPercentage")
	if percentage != "" {
		var err error
		seekPercentage, err = strconv.Atoi(percentage)
		if err != nil {
			seekPercentage = 0
		}
		if seekPercentage < 0 || seekPercentage > 100 {
			seekPercentage = 0
		}
	}

	// For directories: map atPercentage to frame index 0–3 for motion preview (cycle over previewable items)
	var dirFrameIndex int
	if d.FileInfo.Type == "directory" {
		switch {
		case seekPercentage <= 0:
			dirFrameIndex = 0
		case seekPercentage <= 25:
			dirFrameIndex = 1
		case seekPercentage <= 50:
			dirFrameIndex = 2
		default:
			dirFrameIndex = 3
		}
		fileInfo, err := getDirectoryPreview(ctx, r, d, dirFrameIndex)
		if err != nil {
			if isClientCancellation(ctx, err) {
				return http.StatusOK, nil
			}
			if ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) {
				return http.StatusRequestTimeout, fmt.Errorf("preview generation timed out")
			}
			logger.Errorf("error getting directory preview: %v", err)
			return http.StatusInternalServerError, err
		}
		d.FileInfo = *fileInfo
		seekPercentage = 0
	}

	SetContentDisposition(w, r, d.FileInfo.Name, false)
	isImage := strings.HasPrefix(d.FileInfo.Type, "image")
	ext := strings.ToLower(filepath.Ext(d.FileInfo.Name))
	resizable := iteminfo.ResizableImageTypes[ext]

	// SVG is served as the original file: browsers render it natively and no raster conversion is needed.
	if ext == ".svg" && isImage {
		return serveSVGPreview(w, r, d.FileInfo)
	}

	// For small displayable images (jpg, png, etc.) serve the original to avoid processing.
	// Also serve the original when dimensions already fit the requested preview size.
	if isImage && shouldServeOriginalPreview(ext, resizable, d.FileInfo.RealPath, previewSize, d.FileInfo.Size) {
		return rawFileHandler(w, r, d.FileInfo)
	}

	officeUrl := ""
	if d.FileInfo.OnlyOfficeId != "" {
		pathUrl := fmt.Sprintf("/api/resources/download?file=%s&source=%s", url.QueryEscape(d.FileInfo.Path), url.QueryEscape(d.FileInfo.Source))
		pathUrl = pathUrl + "&auth=" + d.Token
		if settings.Config.Http.InternalUrl != "" {
			officeUrl = settings.Config.Http.InternalUrl + pathUrl
		} else {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			officeUrl = scheme + "://" + r.Host + pathUrl
		}
	}
	previewImg, err := preview.GetPreviewForFile(ctx, d.FileInfo, previewSize, officeUrl, seekPercentage)
	if err != nil {
		// Check if it was a context cancellation (client navigated away)
		if isClientCancellation(ctx, err) {
			// Return 200 to avoid error logging - client cancellation is normal
			return http.StatusOK, nil
		}

		// Check if it was a context timeout (server-side timeout)
		if ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) {
			logger.Errorf("Preview timeout for file '%s' after 15 seconds", d.FileInfo.Name)
			return http.StatusRequestTimeout, fmt.Errorf("preview generation timed out after 15 seconds")
		}

		// Log detailed error information for actual server errors
		logger.Errorf("Preview generation failed for file '%s' (type: %s, size: %s, seek: %d%%): %v",
			d.FileInfo.Name, d.FileInfo.Type, previewSize, seekPercentage, err)

		return http.StatusInternalServerError, err
	}
	w.Header().Set("Cache-Control", "private")
	// Embedded previews can be returned unchanged (PNG, GIF, WebP), so sniff the bytes
	// instead of assuming JPEG. Generated previews are JPEG and sniff as such.
	contentType := http.DetectContentType(previewImg)
	if !strings.HasPrefix(contentType, "image/") {
		contentType = "image/jpeg"
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, d.FileInfo.Name+"-preview.jpg", d.FileInfo.ModTime, bytes.NewReader(previewImg))
	return 0, nil
}
