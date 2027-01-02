package web

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
	"github.com/gtsteffaniak/filebrowser/backend/internal/toolaccess"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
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

func themeQueryID(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("id"))
}

func themesGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	id := themeQueryID(r)
	if id == "" {
		out, err := state.ListSelectableThemes(d.User)
		if err != nil {
			return http.StatusInternalServerError, err
		}
		return RenderJSON(w, r, out)
	}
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
	id := themeQueryID(r)
	if id == "" {
		return http.StatusBadRequest, nil
	}
	detail, err := state.UpdateTheme(d.User, id, state.ThemeWriteInput{
		Name: body.Name, Source: body.Source, ExpectedRevision: body.ExpectedRevision,
	})
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail)
}

func themeDeleteHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	id := themeQueryID(r)
	if id == "" {
		return http.StatusBadRequest, nil
	}
	rev, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	err := state.DeleteTheme(d.User, id, rev)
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
	id := themeQueryID(r)
	if id == "" {
		return http.StatusBadRequest, nil
	}
	detail, err := state.CopyThemeToSystem(d.User, id, body.Name, body.ExpectedSourceRevision)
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
	id := themeQueryID(r)
	if id == "" {
		return http.StatusBadRequest, nil
	}
	detail, err := state.CopyThemeToPrivate(d.User, id, body.Name)
	if err != nil {
		return themeErrStatus(err), err
	}
	return RenderJSON(w, r, detail, http.StatusCreated)
}

func themeCurrentHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	shareTheme := ""
	forShare := false
	if theme, ok := explicitShareTheme(d); ok {
		shareTheme = theme
		forShare = true
	}
	payload := state.CurrentThemePayload(d.User, shareTheme, forShare)
	return RenderJSON(w, r, payload)
}

func themeResetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	noStore(w)
	if d.User == nil || d.User.ID == 0 || d.User.Username == "anonymous" {
		return http.StatusUnauthorized, nil
	}
	u := *d.User
	u.CustomThemeID = themes.BundledDefaultID
	settings.ApplyEnforcedDefaultsFrom(&u, state.EffectiveUserDefaults(), state.EffectiveEnforced())
	if err := state.UpdateUser(&u, "", "customThemeId"); err != nil {
		return http.StatusInternalServerError, err
	}
	payload := state.CurrentThemePayload(&u, "", false)
	payload["selection"] = u.CustomThemeID
	return RenderJSON(w, r, payload)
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
	systemTheme := false
	if id := themeQueryID(r); id != "" {
		detail, err := state.GetThemeDetail(d.User, id)
		systemTheme = err == nil && detail.Scope == themes.ScopeSystem
	}
	images := ""
	if d.User.Permissions.Admin || systemTheme {
		images = "; img-src https:"
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"+images)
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
