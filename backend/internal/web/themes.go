package web

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
	"github.com/gtsteffaniak/filebrowser/backend/internal/toolaccess"
)

const maxThemeBodyBytes = 160 * 1024

type themeWriteBody struct {
	Name             string `json:"name"`
	Source           string `json:"source"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

type copyToSystemBody struct {
	Name                   string `json:"name"`
	ExpectedSourceRevision int64  `json:"expectedSourceRevision"`
}

func themeErrStatus(err error) int {
	switch {
	case errors.Is(err, themes.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, themes.ErrNameConflict), errors.Is(err, themes.ErrStaleRevision):
		return http.StatusConflict
	case errors.Is(err, themes.ErrQuota), errors.Is(err, themes.ErrBudget):
		return http.StatusInsufficientStorage
	case errors.Is(err, themes.ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, themes.ErrInvalidCSS), errors.Is(err, themes.ErrInvalidName):
		return http.StatusBadRequest
	case errors.Is(err, themes.ErrDisabled), errors.Is(err, themes.ErrForbidden), errors.Is(err, themes.ErrSystemInUse):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Pragma", "no-cache")
}

func themesListHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	out, err := state.ListSelectableThemes(d.User)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, out)
}

func adminThemesListHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	q := r.URL.Query().Get("q")
	scope := r.URL.Query().Get("scope")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, err := state.AdminListThemes(q, scope, limit, offset)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	used, budget := state.ThemeBudgetUsage()
	return RenderJSON(w, r, map[string]interface{}{
		"items":  items,
		"used":   used,
		"budget": budget,
	})
}

func themeGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	id := r.PathValue("id")
	if !hasThemeStudioAccess(d.User) && !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	detail, err := state.GetThemeDetail(d.User, id)
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail)
}

func themeCreateHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if !hasThemeStudioAccess(d.User) {
		return http.StatusForbidden, nil
	}
	body, status, err := readThemeBody(w, r)
	if err != nil {
		return status, err
	}
	detail, err := state.CreatePrivateTheme(d.User, state.ThemeWriteInput{Name: body.Name, Source: body.Source})
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail, http.StatusCreated)
}

func themePatchHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if !hasThemeStudioAccess(d.User) && !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	body, status, err := readThemeBody(w, r)
	if err != nil {
		return status, err
	}
	detail, err := state.UpdateTheme(d.User, r.PathValue("id"), state.ThemeWriteInput{
		Name: body.Name, Source: body.Source, ExpectedRevision: body.ExpectedRevision,
	})
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail)
}

func themeDeleteHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	rev, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	err := state.DeleteTheme(d.User, r.PathValue("id"), rev)
	if err != nil {
		return themeErrStatus(err), err
	}
	return http.StatusNoContent, nil
}

func themeCopyToSystemHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return http.StatusBadRequest, err
	}
	var body copyToSystemBody
	if err = json.Unmarshal(raw, &body); err != nil {
		return http.StatusBadRequest, err
	}
	detail, err := state.CopyThemeToSystem(d.User, r.PathValue("id"), body.Name, body.ExpectedSourceRevision)
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail, http.StatusCreated)
}

func themeCopyPrivateHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if !hasThemeStudioAccess(d.User) {
		return http.StatusForbidden, nil
	}
	body, status, err := readThemeBody(w, r)
	if err != nil {
		return status, err
	}
	detail, err := state.CopyThemeToPrivate(d.User, r.PathValue("id"), body.Name)
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail, http.StatusCreated)
}

func themeCurrentHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	shareTheme := ""
	forShare := d.ShareValid && d.Share.Hash != ""
	if forShare {
		shareTheme = d.Share.ShareTheme
	}
	payload := state.CurrentThemePayload(d.User, shareTheme, forShare)
	return RenderJSON(w, r, payload)
}

func themeValidateHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if !hasThemeStudioAccess(d.User) && !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	body, status, err := readThemeBody(w, r)
	if err != nil {
		return status, err
	}
	res, cerr := themecss.Compile(body.Source)
	if cerr != nil {
		msg := cerr.Error()
		return RenderJSON(w, r, map[string]interface{}{"ok": false, "error": msg}, http.StatusBadRequest)
	}
	return RenderJSON(w, r, map[string]interface{}{"ok": true, "css": res.CSS, "bytes": res.OutputBytes})
}

func themeResetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if d.User == nil || d.User.ID == 0 || d.User.Username == "anonymous" {
		return http.StatusUnauthorized, nil
	}
	u := *d.User
	u.CustomTheme = ""
	if err := state.UpdateUser(&u, "", "customTheme"); err != nil {
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, map[string]string{"id": themes.BundledDefaultID, "css": ""})
}

func readThemeBody(w http.ResponseWriter, r *http.Request) (themeWriteBody, int, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxThemeBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return themeWriteBody{}, http.StatusRequestEntityTooLarge, themes.ErrTooLarge
		}
		return themeWriteBody{}, http.StatusBadRequest, err
	}
	var body themeWriteBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return themeWriteBody{}, http.StatusBadRequest, err
	}
	if len(body.Source) > themecss.MaxSourceBytes {
		return themeWriteBody{}, http.StatusRequestEntityTooLarge, themes.ErrTooLarge
	}
	return body, 0, nil
}

func hasThemeStudioAccess(u *users.User) bool {
	if u == nil {
		return false
	}
	return toolaccess.HasToolAccess(u, users.ToolThemeStudio, state.EffectiveToolAccessDefaults())
}

func themePreviewDocumentHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !hasThemeStudioAccess(d.User) && !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, err := io.WriteString(w, themePreviewHTML)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	return http.StatusOK, nil
}

//go:embed theme_preview.html
var themePreviewHTML string
