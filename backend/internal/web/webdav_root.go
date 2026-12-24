package web

import (
	"net/http"
	"strings"

	"golang.org/x/net/webdav"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// sourceFolders returns the names of indexed sources whose root the user can view.
func sourceFolders(d *Context) []string {
	names := []string{}
	for _, scope := range d.User.GetFrontendScopes() {
		name := scope.Name
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
			continue
		}
		perms, err := effectiveFilePerms(d, name)
		if err != nil || !perms.View || indexing.GetIndex(name) == nil {
			continue
		}
		if _, _, err := files.CheckPermissions(utils.FileOptions{Source: name, Path: "/", ShowHidden: true}, d.User); err == nil {
			names = append(names, name)
		}
	}
	return names
}

// sourceFoldersHandler lists the sources that the user can browse.
// @Summary List source folders
// @Description Returns the names of the sources that the current user can view, as shown at the shared source root
// @Tags Resources
// @Produce json
// @Success 200 {array} string "Source names"
// @Failure 401 {object} map[string]string "Unauthorized"
// @Router /api/source-folders [get]
func sourceFoldersHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	return RenderJSON(w, r, sourceFolders(d))
}

func webDAVRoot(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Allow", "OPTIONS, PROPFIND")
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("DAV", "1")
		w.Header().Set("MS-Author-Via", "DAV")
		w.WriteHeader(http.StatusOK)
		return 0, nil
	case "PROPFIND":
		fs := webdav.NewMemFS()
		// Only the immediate children are virtual. Deeper requests use the source handler.
		switch r.Header.Get("Depth") {
		case "0":
		case "1":
			for _, name := range sourceFolders(d) {
				if err := fs.Mkdir(r.Context(), "/"+name, 0755); err != nil {
					return http.StatusInternalServerError, err
				}
			}
		case "", "infinity":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:propfind-finite-depth/></D:error>`))
			return 0, nil
		default:
			return http.StatusBadRequest, nil
		}
		handler := webdav.Handler{Prefix: settings.Config.Http.BaseURL + "dav", FileSystem: fs, LockSystem: webdav.NewMemLS()}
		handler.ServeHTTP(w, r)
		return 0, nil
	default:
		return http.StatusMethodNotAllowed, nil
	}
}
