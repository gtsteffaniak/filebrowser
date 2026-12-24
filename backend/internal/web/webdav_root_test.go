package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

func TestWebDAVVirtualRoot(t *testing.T) {
	a, b := setupWebDAVTestEnv(t)
	u := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: a, Scope: "/"}, {Path: b, Scope: "/"}}, Version: users.SourcePermissionsMigrationVersion}
	perms := webDAVPermsForPaths(true, false, false, false, a)
	perms[b] = users.DenyAllSourceFilePermissions()
	applyBackendSourcePerms(u, perms)
	d := &Context{User: u}
	initTestIndex(t, "source1", a)
	for _, suffix := range []string{"", "/"} {
		req := httptest.NewRequest("PROPFIND", "/dav/source1"+suffix, nil)
		req.SetPathValue("source", "source1")
		req.Header.Set("Depth", "1")
		rec := httptest.NewRecorder()
		if _, err := webDAVHandler(rec, req, d); err != nil || rec.Code != 207 || !strings.Contains(rec.Body.String(), "/dav/source1/public/") {
			t.Errorf("source %q: %v %d %s", suffix, err, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct {
		method, depth string
		status        int
		show          bool
	}{
		{"PROPFIND", "1", 207, true}, {"PROPFIND", "0", 207, false}, {"PROPFIND", "infinity", 403, false}, {"OPTIONS", "", 200, false}, {"DELETE", "", 405, false},
	} {
		r := httptest.NewRequest(tc.method, "/dav/", nil)
		r.Header.Set("Depth", tc.depth)
		w := httptest.NewRecorder()
		wrapHandler(func(w http.ResponseWriter, r *http.Request, _ *Context) (int, error) { return webDAVRoot(w, r, d) })(w, r)
		body := w.Body.String()
		if w.Code != tc.status || strings.Contains(body, "source2") || strings.Contains(body, "/dav/source1/") != tc.show {
			t.Errorf("%+v: %d %s", tc, w.Code, body)
		}
	}
	w := httptest.NewRecorder()
	_, err := sourceFoldersHandler(w, httptest.NewRequest("GET", "/api/source-folders", nil), d)
	if err != nil || strings.TrimSpace(w.Body.String()) != `["source1"]` {
		t.Fatalf("folders: %v %s", err, w.Body.String())
	}
}

func TestWebDAVSourceFoldersAreReadOnly(t *testing.T) {
	root, _ := setupWebDAVTestEnv(t)
	initTestIndex(t, "source1", root)
	u := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "writer"}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/"}}, Version: users.SourcePermissionsMigrationVersion}
	applyBackendSourcePerms(u, webDAVPermsForPaths(true, true, true, true, root))
	d := &Context{User: u}
	serve := func(method, path string) (int, *httptest.ResponseRecorder) {
		req := httptest.NewRequest(method, "/dav/source1"+path, nil)
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", strings.TrimPrefix(path, "/"))
		rec := httptest.NewRecorder()
		status, _ := webDAVHandler(rec, req, d)
		return status, rec
	}
	for _, method := range []string{"PUT", "MKCOL", "DELETE", "MOVE", "COPY"} {
		for _, path := range []string{"", "/"} {
			if status, _ := serve(method, path); status != http.StatusForbidden {
				t.Errorf("%s %q: got %d", method, path, status)
			}
		}
	}
	if _, rec := serve("OPTIONS", "/"); rec.Header().Get("Allow") != "OPTIONS, PROPFIND" {
		t.Errorf("root Allow: %q", rec.Header().Get("Allow"))
	}
	if _, rec := serve("OPTIONS", "/public"); !strings.Contains(rec.Header().Get("Allow"), "DELETE") {
		t.Errorf("child Allow: %q", rec.Header().Get("Allow"))
	}
}

func TestSourceFoldersWithDeniedRoot(t *testing.T) {
	root, _ := setupWebDAVTestEnv(t)
	initTestIndex(t, "source1", root)
	u := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/"}}, Version: users.SourcePermissionsMigrationVersion}
	applyBackendSourcePerms(u, webDAVPermsForPaths(true, false, false, false, root))
	d := &Context{User: u}
	check := func(step string, web, dav bool) {
		t.Helper()
		if got := len(sourceFolders(d, true)) == 1; got != web {
			t.Errorf("%s: web lists source: %v", step, got)
		}
		if got := len(sourceFolders(d, false)) == 1; got != dav {
			t.Errorf("%s: WebDAV lists source: %v", step, got)
		}
	}
	check("no rules", true, true)
	if err := state.DenyUser(root, utils.IndexPathFromNormalized("/", true), u.Username); err != nil {
		t.Fatal(err)
	}
	check("root denied", false, false)
	if err := state.AllowUser(root, utils.IndexPathFromNormalized("/public", true), u.Username); err != nil {
		t.Fatal(err)
	}
	check("one folder allowed", true, false)
}
