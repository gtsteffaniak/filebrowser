package web

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"golang.org/x/net/webdav"
)

type countingDAVFS struct {
	webdav.FileSystem
	childOpens int
}

func (fs *countingDAVFS) OpenFile(ctx context.Context, name string, flag int, mode os.FileMode) (webdav.File, error) {
	if name == "/public" {
		fs.childOpens++
	}
	return fs.FileSystem.OpenFile(ctx, name, flag, mode)
}

func TestWebDAVDepthOneDirectoryProperties(t *testing.T) {
	root, _ := setupWebDAVTestEnv(t)
	initTestIndex(t, "source1", root)
	user := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/"}}}
	applyBackendSourcePerms(user, webDAVPermsForPaths(true, false, false, false, root))
	if err := state.DenyUser(root, utils.IndexPathFromNormalized("/private", true), user.Username); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("PROPFIND", "/dav/source1/", nil)
	req.Header.Set("Depth", "1")
	disk := &countingDAVFS{FileSystem: webdav.Dir(root)}
	fs := &filteredFileSystem{fs: disk, source: "source1", user: user, httpReq: req}
	h := webdav.Handler{Prefix: "/dav/source1", FileSystem: fs, LockSystem: webdav.NewMemLS()}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 207 || !strings.Contains(body, "/dav/source1/public/") || strings.Contains(body, "_docker") || strings.Contains(body, "/private/") {
		t.Fatalf("unexpected listing: %d %s", rec.Code, body)
	}
	if disk.childOpens != 0 {
		t.Fatalf("opened public %d times for properties", disk.childOpens)
	}
}

func TestWebDAVDepthOneExcludesUnreadableDirectories(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a user that directory modes apply to")
	}
	root, _ := setupWebDAVTestEnv(t)
	initTestIndex(t, "source1", root)
	user := &users.User{ID: 1, FrontendUser: users.FrontendUser{Username: "reader"}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/"}}}
	applyBackendSourcePerms(user, webDAVPermsForPaths(true, false, false, false, root))
	unreadable := filepath.Join(root, "private")
	if err := os.Chmod(unreadable, 0111); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0755) })
	req := httptest.NewRequest("PROPFIND", "/dav/source1/", nil)
	req.Header.Set("Depth", "1")
	fs := &filteredFileSystem{fs: webdav.Dir(root), source: "source1", user: user, httpReq: req}
	h := webdav.Handler{Prefix: "/dav/source1", FileSystem: fs, LockSystem: webdav.NewMemLS()}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 207 || !strings.Contains(body, "/dav/source1/public/") || strings.Contains(body, "/private/") {
		t.Fatalf("unexpected listing: %d %s", rec.Code, body)
	}
}
