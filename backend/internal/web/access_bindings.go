package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

type accessSourcesResponse struct {
	Sources            []state.AccessSourceCatalogEntry `json:"sources"`
	UnboundSourceCount int                              `json:"unboundSourceCount"`
}

type accessBindingsResponse struct {
	Source   string                    `json:"source"`
	Bindings []state.AccessBindingView `json:"bindings"`
}

type accessBindingPutBody struct {
	Group   string             `json:"group"`
	Root    string             `json:"root"`
	Actions access.FileActions `json:"actions"`
	Members *[]string          `json:"members"`
}

func accessSourceName(r *http.Request) string {
	name := r.PathValue("name")
	if name == "" {
		name = r.URL.Query().Get("source")
	}
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return strings.TrimSpace(name)
}

// accessSourcesGetHandler lists all configured sources for admins, including
// sources the admin cannot browse.
func accessSourcesGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	sources := state.AccessSourceCatalog(d.User.ID)
	unbound := 0
	for _, s := range sources {
		if s.BindingCount == 0 {
			unbound++
		}
	}
	return RenderJSON(w, r, accessSourcesResponse{
		Sources:            sources,
		UnboundSourceCount: unbound,
	})
}

func accessBindingsGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	name := accessSourceName(r)
	bindings, err := state.ListSourceBindings(name)
	if err != nil {
		return http.StatusBadRequest, err
	}
	return RenderJSON(w, r, accessBindingsResponse{Source: name, Bindings: bindings})
}

func accessBindingsPutHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	name := accessSourceName(r)
	var body accessBindingPutBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid request body")
	}
	members := []string{}
	membersSet := body.Members != nil
	if membersSet {
		members = *body.Members
	}
	if err := state.UpsertSourceBinding(name, body.Group, body.Actions, members, membersSet); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") || strings.Contains(msg, "required") || strings.Contains(msg, "invalid") || strings.Contains(msg, "must") {
			return http.StatusBadRequest, err
		}
		return http.StatusInternalServerError, err
	}
	bindings, err := state.ListSourceBindings(name)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, accessBindingsResponse{Source: name, Bindings: bindings})
}

func accessBindingsDeleteHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	name := accessSourceName(r)
	group := strings.TrimSpace(r.URL.Query().Get("group"))
	if err := state.DeleteSourceBinding(name, group); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") || strings.Contains(msg, "required") || strings.Contains(msg, "invalid") {
			return http.StatusBadRequest, err
		}
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, map[string]string{"message": "binding deleted"})
}

func accessSourceHomeGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	out, err := state.GetSourceHomeSettings(accessSourceName(r))
	if err != nil {
		return http.StatusBadRequest, err
	}
	return RenderJSON(w, r, out)
}

type accessSourceHomePatchBody struct {
	DefaultUserScope *string `json:"defaultUserScope"`
	CreateUserDir    *bool   `json:"createUserDir"`
}

func accessSourceHomePatchHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !d.User.Permissions.Admin {
		return http.StatusForbidden, nil
	}
	var body accessSourceHomePatchBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid request body")
	}
	if body.DefaultUserScope == nil && body.CreateUserDir == nil {
		return http.StatusBadRequest, fmt.Errorf("empty home settings patch")
	}
	out, err := state.PatchSourceHomeSettings(accessSourceName(r), body.DefaultUserScope, body.CreateUserDir)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "not found") || strings.Contains(msg, "required") {
			return http.StatusBadRequest, err
		}
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, out)
}
