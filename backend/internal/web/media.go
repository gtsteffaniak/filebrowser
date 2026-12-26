package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/gomedia"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/transcoding"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// subtitlesHandler handles subtitle requests for both external files and embedded streams
// @Summary Get subtitle content
// @Description Returns raw subtitle content from external files or embedded streams
// @Tags Media
// @Accept json
// @Produce text/plain
// @Param path query string true "Index path to the video file"
// @Param source query string true "Source name for the desired source"
// @Param name query string true "Subtitle track name (filename for external, descriptive name for embedded)"
// @Param embedded query bool false "Whether this is an embedded stream (true) or external file (false), defaults to false"
// @Success 200 {string} string "Raw subtitle content in original format"
// @Failure 400 {object} map[string]string "Bad request"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Resource not found"
// @Failure 500 {object} map[string]string "Internal server error"
// @Router /api/media/subtitles [get]
func subtitlesHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	name := r.URL.Query().Get("name")
	path := r.URL.Query().Get("path")
	source := r.URL.Query().Get("source")
	embedded := r.URL.Query().Get("embedded") == "true"

	if name == "" {
		return http.StatusBadRequest, fmt.Errorf("name parameter is required")
	}
	if path == "" {
		return http.StatusBadRequest, fmt.Errorf("path parameter is required")
	}

	filePerms, err := effectiveFilePerms(d, source)
	if err != nil {
		return http.StatusForbidden, err
	}
	if !filePerms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view files in this source")
	}

	fileUser := d.User
	var fileOpts utils.FileOptions

	if d.Share.Hash != "" {
		source = d.Share.GetSourceName()
		if source == "" {
			return http.StatusNotFound, fmt.Errorf("source not found")
		}
		path = d.IndexPath
		fileUser = d.ShareUser
		fileOpts = utils.FileOptions{
			Path:                     path,
			Source:                   source,
			Expand:                   true,
			Content:                  false,
			Metadata: true,
			ShowHidden: d.Share.ShowHidden,
			HideFileExt:              d.User.HideFileExt,
			FollowSymlinks:           false,
			SkipExtendedAttrs:        false,
		}
	} else {
		if source == "" {
			return http.StatusBadRequest, fmt.Errorf("source is required")
		}
		fileOpts = utils.FileOptions{
			FollowSymlinks:           true,
			Path:                     path,
			Source:                   source,
			Expand:                   true,
			Content:                  false,
			Metadata: true,
			ShowHidden: d.User.ShowHidden,
			HideFileExt:              d.User.HideFileExt,
			SkipExtendedAttrs:        false,
		}
	}

	fileInfo, err := files.FileInfoFaster(fileOpts, fileUser)
	if err != nil {
		return ErrToStatus(err), err
	}
	if !strings.HasPrefix(fileInfo.Type, "video") {
		return http.StatusNotFound, fmt.Errorf("file is not a video")
	}

	track := findSubtitleTrack(fileInfo.Subtitles, name, embedded)
	if track == nil {
		return http.StatusNotFound, fmt.Errorf("subtitle track '%s' not found", name)
	}

	var content string
	if !embedded {
		var subtitlePath string
		idx := indexing.GetIndex(source)
		if idx == nil {
			return http.StatusInternalServerError, fmt.Errorf("source %s is not available", source)
		}
		sidecarOpts := utils.FileOptions{
			Username:   fileUser.Username,
			SidecarDir: filepath.Dir(fileInfo.RequestedPath),
			SharePath:  d.Share.Path,
		}
		if !files.SidecarAllowed(idx, sidecarOpts, filepath.Join(filepath.Dir(fileInfo.RealPath), filepath.Base(track.Name))) {
			return http.StatusForbidden, fmt.Errorf("access denied")
		}
		if d.Share.Hash != "" {
			if d.Share.Path == "" {
				return http.StatusForbidden, fmt.Errorf("share has no path scope")
			}
			bound, sidecarIndexPath, scopeErr := shareSubtitleSidecarIndexPaths(d, source, path, track.Name)
			if scopeErr != nil {
				return http.StatusForbidden, scopeErr
			}
			subtitlePath, _, err = idx.GetRealPathScoped(bound, sidecarIndexPath)
			if err != nil {
				return realPathErrStatus(err), err
			}
			if !state.AccessPermittedAtRealPath(idx, d.ShareUser.Username, subtitlePath, false) || !idx.IsRealPathViewable(subtitlePath) {
				return http.StatusForbidden, fmt.Errorf("access denied")
			}
		} else {
			subtitlePath = filepath.Join(filepath.Dir(fileInfo.RealPath), filepath.Base(track.Name))
		}
		content, err = utils.GetSubtitleSidecarContent(subtitlePath)
		if err != nil {
			if errors.Is(err, utils.ErrSubtitleSidecarNotRegular) {
				return http.StatusForbidden, err
			}
			return http.StatusInternalServerError, fmt.Errorf("failed to get subtitle sidecar content: %v", err)
		}
	} else {
		if track.Index == nil {
			return http.StatusNotFound, fmt.Errorf("embedded subtitle track '%s' not found", name)
		}
		if ffmpeg.IsBitmapSubtitleCodec(track.Codec) {
			return http.StatusUnsupportedMediaType, fmt.Errorf("bitmap subtitle track '%s' cannot be converted to WebVTT", name)
		}
		if startParam := r.URL.Query().Get("start"); startParam != "" {
			start, parseErr := strconv.Atoi(startParam)
			const n = transcoding.SubtitleWindowSeconds
			if parseErr != nil || start < 0 || start > int(1e8) || start%n != 0 {
				return http.StatusBadRequest, fmt.Errorf("invalid subtitle window")
			}
			if ctxErr := r.Context().Err(); ctxErr != nil {
				return http.StatusRequestTimeout, ctxErr
			}
			content, err = transcoding.ReadSubtitleWindow(r.Context(), fileInfo.RealPath, *track.Index, start)
			if err != nil {
				if r.Context().Err() != nil {
					return http.StatusRequestTimeout, r.Context().Err()
				}
				return http.StatusInternalServerError, fmt.Errorf("failed to extract subtitle window: %w", err)
			}
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
			w.Header().Set("Cache-Control", "private, no-store")
			_, err = w.Write([]byte(content))
			return http.StatusOK, err
		}
		// go-media fast path (MKV, WebM, MP4). Falls back to ffmpeg when unsupported or failed.
		legacy := func() (string, bool) {
			svc := ffmpeg.Get()
			if svc == nil {
				return "", false
			}
			// Shadow ffmpeg runs after the fast path; bound it so a detached request cannot
			// leave extraction running indefinitely (sync fallback still uses r.Context()).
			// WithoutCache: compare against a fresh extraction, not the value go-media stored.
			legacyCtx, cancel := context.WithTimeout(mediacache.WithoutCache(context.WithoutCancel(r.Context())), time.Minute)
			defer cancel()
			vtt, extractErr := svc.ExtractSubtitle(legacyCtx, fileInfo.RealPath, *track.Index)
			return vtt, extractErr == nil
		}
		if vtt, ok := gomedia.ExtractSubtitle(fileInfo.RealPath, *track.Index, legacy); ok {
			content = vtt
		} else {
			svc := ffmpeg.Get()
			if svc == nil {
				return http.StatusInternalServerError, fmt.Errorf("ffmpeg service not available")
			}
			content, err = svc.ExtractSubtitle(r.Context(), fileInfo.RealPath, *track.Index)
			if err != nil {
				return http.StatusInternalServerError, fmt.Errorf("failed to extract embedded subtitle: %v", err)
			}
		}
	}

	// Return raw content with appropriate content type
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private")
	http.ServeContent(w, r, name, time.Now(), bytes.NewReader([]byte(content)))
	return http.StatusOK, nil
}

func findSubtitleTrack(subtitles []utils.SubtitleTrack, name string, embedded bool) *utils.SubtitleTrack {
	for i := range subtitles {
		sub := &subtitles[i]
		if sub.Name == name && sub.Embedded == embedded {
			return sub
		}
	}
	return nil
}

// shareSubtitleSidecarIndexPaths maps middleware IndexPath (user-scope-relative) and Share.Path
// to scoped index paths for sidecar containment (see publicDeleteHandler).
func shareSubtitleSidecarIndexPaths(d *Context, sourceName, videoIndexPath, sidecarFileName string) (bound, sidecarIndexPath string, err error) {
	userScope, scopeErr := d.ShareUser.GetScopeForSourceName(sourceName)
	if scopeErr != nil || userScope == "" {
		return "", "", fmt.Errorf("user has no access to source: %s", sourceName)
	}
	if d.Share.Path == "" {
		return "", "", fmt.Errorf("share has no path scope")
	}
	shareRel := strings.TrimPrefix(d.Share.Path, userScope)
	bound = utils.JoinScopedIndexPath(userScope, shareRel)
	videoRel := strings.Trim(strings.TrimSpace(videoIndexPath), "/")
	fullVideo := utils.JoinScopedIndexPath(userScope, videoRel)
	if strings.TrimSuffix(bound, "/") == strings.TrimSuffix(fullVideo, "/") {
		parent := utils.GetParentDirectoryPath(strings.TrimSuffix(bound, "/"))
		if parent == "" {
			parent = "/"
		}
		bound = parent
	}
	sidecarIndexPath = utils.JoinPathAsUnix(
		utils.GetParentDirectoryPath(strings.TrimSuffix(fullVideo, "/")),
		filepath.Base(sidecarFileName),
	)
	return bound, sidecarIndexPath, nil
}

// metadataHandler returns the same directory resource shape as GET /api/resources with metadata enabled,
// for client-side patching after a fast listing load.
// @Summary Directory with media metadata
// @Description Same ExtendedFileInfo as resources GET with metadata=true (typically used for directories).
// @Tags Media
// @Accept json
// @Produce json
// @Param path query string true "Path to the directory or file"
// @Param source query string true "Source name"
// @Param albumArt query bool false "When true, include embedded album art bytes in audio metadata"
// @Success 200 {object} iteminfo.ExtendedFileInfo
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /api/media/metadata [get]
func metadataHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	path := r.URL.Query().Get("path")
	source := r.URL.Query().Get("source")
	filePerms, err := effectiveFilePerms(d, source)
	if err != nil {
		return http.StatusForbidden, err
	}
	if !filePerms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view files in this source")
	}
	albumArt := r.URL.Query().Get("albumArt") == "true"
	fileInfo, err := files.FileInfoFaster(utils.FileOptions{
		FollowSymlinks:           true,
		Path:                     path,
		Source:                   source,
		Expand:                   true,
		Content:                  false,
		Metadata: true,
		AlbumArt: albumArt,
		ShowHidden: d.User.ShowHidden,
		HideFileExt:              d.User.HideFileExt,
		SkipExtendedAttrs:        false,
		ShowSharedAttr:           true,
	}, d.User)
	if err != nil {
		return ErrToStatus(err), err
	}
	return RenderJSON(w, r, fileInfo)
}

// publicMetadataHandler is the share-link variant of metadataHandler.
// @Summary Directory with media metadata (public share)
// @Tags Media
// @Produce json
// @Param hash query string true "Share hash"
// @Param path query string false "Path within the share"
// @Param albumArt query bool false "When true, include embedded album art bytes in audio metadata (heavier)"
// @Success 200 {object} iteminfo.ExtendedFileInfo
// @Router /public/api/media/metadata [get]
func publicMetadataHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if d.Share.ShareType == "upload" {
		return http.StatusNotImplemented, fmt.Errorf("browsing is disabled for upload shares")
	}
	path := r.URL.Query().Get("path")
	albumArt := r.URL.Query().Get("albumArt") == "true"
	sourceCfg, ok := settings.Config.Server.SourceMap[d.Share.SourcePath]
	if !ok {
		return http.StatusNotFound, fmt.Errorf("source not found")
	}
	fileInfo, err := files.FileInfoFaster(utils.FileOptions{
		Path:                     d.IndexPath,
		Source:                   sourceCfg.Name,
		Expand:                   true,
		Content:                  false,
		Metadata: true,
		AlbumArt: albumArt,
		ShowHidden: d.Share.ShowHidden,
		HideFileExt:              d.User.HideFileExt,
		FollowSymlinks:           false,
		SharePath:                d.Share.Path,
	}, d.ShareUser)
	if err != nil {
		return ErrToStatus(err), err
	}
	fileInfo.Path = utils.AddTrailingSlashIfNotExists(path)
	hideBlockedLyrics(d, fileInfo)
	return RenderJSON(w, r, fileInfo)
}

func hideBlockedLyrics(d *Context, info *iteminfo.ExtendedFileInfo) {
	if _, err := publicShareMediaContentPolicy(d); err == nil {
		return
	}
	if info.Metadata != nil {
		info.Metadata.HasLyrics = false
	}
	for _, item := range info.Files {
		if item.Metadata != nil {
			item.Metadata.HasLyrics = false
		}
	}
}

// lyricsHandler returns raw lyrics text for an audio file with its format.
// @Summary Get lyrics for an audio file
// @Description Returns raw lyrics text and its format (yaml, yml, ttml, elrc, lrc, srt, vtt, embedded) from a sidecar file or embedded tags.
// @Tags Media
// @Accept json
// @Produce json
// @Param path query string true "Path to the directory or file"
// @Param source query string true "Source name"
// @Success 200 {object} map[string]interface{} "Raw lyrics text and format"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found"
// @Router /api/media/lyrics [get]
func lyricsHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	path := r.URL.Query().Get("path")
	source := r.URL.Query().Get("source")
	fileUser := d.User
	if d.Share.Hash != "" {
		source = d.Share.GetSourceName()
		if source == "" {
			return http.StatusNotFound, fmt.Errorf("source not found")
		}
		path = d.IndexPath
		fileUser = d.ShareUser
	} else if path == "" || source == "" {
		return http.StatusBadRequest, fmt.Errorf("path and source are required")
	}
	filePerms, err := effectiveFilePerms(d, source)
	if err != nil {
		return http.StatusForbidden, err
	}
	if !filePerms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view files in this source")
	}

	showHidden := d.User.ShowHidden
	hideFileExt := d.User.HideFileExt
	if d.Share.Hash != "" {
		showHidden = d.Share.ShowHidden
	}
	fileInfo, err := files.FileInfoFaster(utils.FileOptions{
		FollowSymlinks:    d.Share.Hash == "",
		Path:              path,
		Source:            source,
		Expand:            true,
		Content:           false,
		Metadata:          false,
		ShowHidden:        showHidden,
		HideFileExt:       hideFileExt,
		SkipExtendedAttrs: false,
		SharePath:         d.Share.Path,
	}, fileUser)
	if err != nil {
		return ErrToStatus(err), err
	}
	if !strings.HasPrefix(fileInfo.Type, "audio") {
		return http.StatusNotFound, fmt.Errorf("file is not an audio file")
	}
	idx := indexing.GetIndex(source)
	if idx == nil {
		return http.StatusInternalServerError, fmt.Errorf("source %s is not available", source)
	}
	lyrics, format, err := files.ExtractLyrics(fileInfo.RealPath, idx, utils.FileOptions{
		Username:   fileUser.Username,
		SidecarDir: filepath.Dir(fileInfo.RequestedPath),
		SharePath:  d.Share.Path,
	})
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("failed to extract lyrics: %v", err)
	}
	return RenderJSON(w, r, map[string]any{"lyrics": lyrics, "format": format})
}

// publicLyricsHandler is the share-link variant of lyricsHandler.
// @Summary Get lyrics for an audio file (public share)
// @Tags Media
// @Produce json
// @Param hash query string true "Share hash"
// @Param path query string false "Path within the share"
// @Success 200 {object} map[string]interface{} "Raw lyrics text and format"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Not found, or share is an upload share"
// @Router /public/api/media/lyrics [get]
func publicLyricsHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if d.Share.ShareType == "upload" {
		return uploadShareReadNotFound()
	}
	if status, err := publicShareMediaContentPolicy(d); err != nil {
		return status, err
	}
	return lyricsHandler(w, r, d)
}

// publicSubtitlesHandler is the share-link variant of subtitlesHandler.
// @Summary Get subtitle content (public share)
// @Tags Media
// @Produce text/plain
// @Param hash query string true "Share hash"
// @Param path query string false "Path within the share"
// @Param name query string true "Subtitle track name"
// @Param embedded query bool false "Whether this is an embedded stream"
// @Success 200 {string} string "Raw subtitle content"
// @Router /public/api/media/subtitles [get]
func publicSubtitlesHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if status, err := publicShareMediaContentPolicy(d); err != nil {
		return status, err
	}
	return subtitlesHandler(w, r, d)
}
