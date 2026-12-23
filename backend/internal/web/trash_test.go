package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/trash"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type trashFixture struct {
	t     *testing.T
	root  string // real path of the user's scope
	scope string
	user  users.User
}

func setTrashConfig(config settings.TrashConfig) {
	settings.Config.Server.NameToSource["Downloads"].Config.Trash = config
	indexing.GetIndex("Downloads").Config.Trash = config
}

func setupTrashTest(t *testing.T, scope string, files map[string]string) *trashFixture {
	t.Helper()
	sourcePath := setupDeleteQuotaTest(t)
	if preview.GetService() == nil {
		if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	setTrashConfig(settings.TrashConfig{Enabled: true})
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	user.BackendScopes[0].Scope = scope
	f := &trashFixture{t: t, root: filepath.Join(sourcePath, scope), scope: scope, user: user}
	for path, content := range files {
		f.write(path, content)
	}
	if err := indexing.GetIndex("Downloads").RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *trashFixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *trashFixture) wantContent(path, want string) {
	f.t.Helper()
	got, err := os.ReadFile(filepath.Join(f.root, path))
	if err != nil || string(got) != want {
		f.t.Fatalf("%s = %q, %v, want %q", path, got, err, want)
	}
}

func (f *trashFixture) wantGone(path string) {
	f.t.Helper()
	if _, err := os.Lstat(filepath.Join(f.root, path)); !os.IsNotExist(err) {
		f.t.Fatalf("%s still exists (err=%v)", path, err)
	}
}

// otherUser returns a second user on the same scope, and so on the same trash.
func (f *trashFixture) otherUser(name string) *users.User {
	other := f.user
	other.ID = 99
	other.Username = name
	other.Permissions = users.Permissions{}
	return &other
}

func (f *trashFixture) deleteAs(user *users.User, query string, paths ...string) BulkDeleteResponse {
	f.t.Helper()
	items := make([]BulkDeleteItem, 0, len(paths))
	for _, p := range paths {
		items = append(items, BulkDeleteItem{Source: "Downloads", Path: p})
	}
	body, err := json.Marshal(items)
	if err != nil {
		f.t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/resources/bulk"+query, bytes.NewReader(body))
	if _, err := ResourceBulkDeleteHandler(rec, req, &requestContext{User: user}); err != nil {
		f.t.Fatal(err)
	}
	var response BulkDeleteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		f.t.Fatal(err)
	}
	return response
}

func (f *trashFixture) trash(paths ...string) {
	f.t.Helper()
	if response := f.deleteAs(&f.user, "", paths...); len(response.Failed) > 0 {
		f.t.Fatalf("delete failed: %+v", response.Failed)
	}
}

func (f *trashFixture) list(user *users.User) []trash.Entry {
	f.t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/trash?source=Downloads", nil)
	if status, err := trashListHandler(rec, req, &requestContext{User: user}); err != nil {
		f.t.Fatalf("list: status=%d err=%v", status, err)
	}
	var response TrashListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		f.t.Fatal(err)
	}
	return response.Items
}

func (f *trashFixture) single(user *users.User) trash.Entry {
	f.t.Helper()
	items := f.list(user)
	if len(items) != 1 {
		f.t.Fatalf("got %d trashed items, want 1: %+v", len(items), items)
	}
	return items[0]
}

func (f *trashFixture) call(handler handleFunc, user *users.User, request TrashRequest) (TrashResponse, int, error) {
	f.t.Helper()
	request.Source = "Downloads"
	body, err := json.Marshal(request)
	if err != nil {
		f.t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	status, err := handler(rec, httptest.NewRequest(http.MethodPost, "/api/trash", bytes.NewReader(body)), &requestContext{User: user})
	var response TrashResponse
	if err == nil {
		if jsonErr := json.Unmarshal(rec.Body.Bytes(), &response); jsonErr != nil {
			f.t.Fatal(jsonErr)
		}
	}
	return response, status, err
}

func (f *trashFixture) mustCall(handler handleFunc, request TrashRequest) {
	f.t.Helper()
	response, status, err := f.call(handler, &f.user, request)
	if err != nil || len(response.Failed) > 0 {
		f.t.Fatalf("status=%d err=%v failed=%+v", status, err, response.Failed)
	}
}

func (f *trashFixture) wantFailure(handler handleFunc, user *users.User, request TrashRequest, code, message string) {
	f.t.Helper()
	response, _, err := f.call(handler, user, request)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(response.Failed) != 1 || response.Failed[0].Code != code || !strings.Contains(response.Failed[0].Message, message) {
		f.t.Fatalf("got %+v, want one failure with code %q and message %q", response, code, message)
	}
}

func TestTrashDeleteAndRestore(t *testing.T) {
	for _, scope := range []string{"/", "/scoped"} {
		t.Run(scope, func(t *testing.T) {
			f := setupTrashTest(t, scope, map[string]string{"docs/a.txt": "aaa", "docs/deep/b.txt": "bb", "keep.txt": "k"})

			f.trash("/docs/a.txt")
			f.wantGone("docs/a.txt")
			if scopes, err := state.TrashScopes(indexing.GetIndex("Downloads").Path); err != nil || !slices.Contains(scopes, scope) {
				t.Fatalf("scope %s not recorded: %v, %v", scope, scopes, err)
			}
			entry := f.single(&f.user)
			if entry.Path != "/docs/a.txt" || entry.Name != "a.txt" || entry.IsDir || entry.Size != 3 || entry.DeletedBy != "admin" {
				t.Fatalf("unexpected entry %+v", entry)
			}
			f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{entry.ID}})
			f.wantContent("docs/a.txt", "aaa")

			f.trash("/docs")
			f.wantGone("docs")
			entry = f.single(&f.user)
			if entry.Path != "/docs" || !entry.IsDir || entry.Size != 5 {
				t.Fatalf("unexpected entry %+v", entry)
			}
			f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{entry.ID}})
			f.wantContent("docs/a.txt", "aaa")
			f.wantContent("docs/deep/b.txt", "bb")
			if items := f.list(&f.user); len(items) != 0 {
				t.Fatalf("trash not empty after restore: %+v", items)
			}
		})
	}
}

func TestTrashLeavesItemWhenScopeCannotBeRecorded(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a", "dir/b.txt": "b"})
	t.Cleanup(trash.SetScopeRecorderForTesting(func(string, string) error { return errors.New("database is locked") }))

	if response := f.deleteAs(&f.user, "", "/a.txt", "/dir"); len(response.Failed) != 2 {
		t.Fatalf("want both deletes to fail, got %+v", response)
	}
	f.wantContent("a.txt", "a")
	f.wantContent("dir/b.txt", "b")
	f.wantGone(utils.TrashDirName)
}

func TestTrashSingleDeleteHandler(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a", "b.txt": "b"})
	for _, query := range []string{"path=/a.txt", "path=/b.txt&permanent=true"} {
		req := httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&"+query, nil)
		if status, err := resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &f.user}); err != nil {
			t.Fatalf("%s: status=%d err=%v", query, status, err)
		}
	}
	f.wantGone("a.txt")
	f.wantGone("b.txt")
	if entry := f.single(&f.user); entry.Name != "a.txt" {
		t.Fatalf("unexpected entry %+v", entry)
	}
}

func TestTrashPermanentAndDisabled(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a", "b.txt": "b"})
	if response := f.deleteAs(&f.user, "?permanent=true", "/a.txt"); len(response.Succeeded) != 1 {
		t.Fatalf("permanent delete failed: %+v", response)
	}
	f.wantGone("a.txt")
	f.wantGone(utils.TrashDirName)

	setTrashConfig(settings.TrashConfig{})
	f.trash("/b.txt")
	f.wantGone("b.txt")
	f.wantGone(utils.TrashDirName)
	req := httptest.NewRequest(http.MethodGet, "/api/trash?source=Downloads", nil)
	if status, err := trashListHandler(httptest.NewRecorder(), req, &requestContext{User: &f.user}); err == nil || status != http.StatusBadRequest {
		t.Fatalf("list on disabled trash: status=%d err=%v", status, err)
	}
}

func TestTrashSameNameAndOrder(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "first"})
	f.trash("/a.txt")
	f.write("a.txt", "second")
	f.trash("/a.txt")
	items := f.list(&f.user)
	if len(items) != 2 || items[0].DeletedAt.Before(items[1].DeletedAt) {
		t.Fatalf("want 2 items, most recent first: %+v", items)
	}
	f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{items[1].ID}})
	f.wantContent("a.txt", "first")
	f.wantFailure(trashRestoreHandler, &f.user, TrashRequest{IDs: []string{items[0].ID}}, trashFailureExists, "already exists")
	f.wantContent("a.txt", "first")
}

func TestTrashRestoreMissingParent(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"x/y/a.txt": "a"})
	f.trash("/x/y/a.txt")
	id := f.single(&f.user).ID
	f.deleteAs(&f.user, "?permanent=true", "/x")

	f.wantFailure(trashRestoreHandler, &f.user, TrashRequest{IDs: []string{id}}, trashFailureParentMissing, "no longer exists")
	f.wantGone("x")
	f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{id}, CreateParents: true})
	f.wantContent("x/y/a.txt", "a")
}

func TestTrashDeletePermanently(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a": "a", "b": "b", "c": "c", ".trash/notes.md": "not ours"})
	f.trash("/a", "/b", "/c")
	id := f.list(&f.user)[0].ID
	f.mustCall(trashDeleteHandler, TrashRequest{IDs: []string{id}})
	f.wantGone(filepath.Join(utils.TrashDirName, id))
	if items := f.list(&f.user); len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	f.mustCall(trashDeleteHandler, TrashRequest{All: true})
	if items := f.list(&f.user); len(items) != 0 {
		t.Fatalf("trash not empty: %+v", items)
	}
	// Files that were in .trash before the feature was enabled are not ours to delete.
	f.wantContent(".trash/notes.md", "not ours")

	for _, id := range []string{"..", "", "../keep", "notes.md"} {
		f.wantFailure(trashDeleteHandler, &f.user, TrashRequest{IDs: []string{id}}, "", "not found")
	}
	if _, status, err := f.call(trashDeleteHandler, &f.user, TrashRequest{}); err == nil || status != http.StatusBadRequest {
		t.Fatalf("empty request: status=%d err=%v", status, err)
	}
}

// Trashing must not turn a denied file into a readable one: the trash is shared by every
// user of the scope, while access rules are stored for the original path.
func TestTrashKeepsAccessRules(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"private/secret.txt": "s", "mixed/hidden/x": "x", "public.txt": "p"})
	bob := f.otherUser("bob")
	for _, path := range []string{"/private/", "/mixed/hidden/"} {
		if err := state.DenyUser(f.root, utils.IndexPathFromNormalized(path, true), "bob"); err != nil {
			t.Fatal(err)
		}
	}
	f.trash("/private/secret.txt", "/mixed", "/public.txt")
	if items := f.list(&f.user); len(items) != 3 {
		t.Fatalf("admin sees %d items, want 3", len(items))
	}
	if entry := f.single(bob); entry.Name != "public.txt" {
		t.Fatalf("bob sees %+v", entry)
	}
	for _, entry := range f.list(&f.user) {
		if entry.Name == "public.txt" {
			continue
		}
		f.wantFailure(trashRestoreHandler, bob, TrashRequest{IDs: []string{entry.ID}}, "", "not found")
		f.wantFailure(trashDeleteHandler, bob, TrashRequest{IDs: []string{entry.ID}}, "", "not found")
	}
	if response, _, err := f.call(trashDeleteHandler, bob, TrashRequest{All: true}); err != nil || len(response.Succeeded) != 1 {
		t.Fatalf("bob emptied %+v, %v", response, err)
	}
	if items := f.list(&f.user); len(items) != 2 {
		t.Fatalf("admin sees %d items after bob emptied the trash, want 2", len(items))
	}
}

func TestTrashFolderIsReserved(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a", "b.txt": "b", "sub/.trash/c": "c"})
	f.user.ShowHidden = true
	f.trash("/a.txt")
	entry := f.single(&f.user)

	get := func(path string) (string, int, error) {
		rec := httptest.NewRecorder()
		status, err := resourceGetHandler(rec, httptest.NewRequest(http.MethodGet, "/api/resources?source=Downloads&path="+path, nil), &requestContext{User: &f.user})
		return rec.Body.String(), status, err
	}
	for _, path := range []string{"/.trash", "/.trash/" + entry.ID + "/data/a.txt", "/.trash/" + entry.ID + "/info.json", "/sub/.trash/c", "/.TRASH"} {
		if body, status, err := get(path); err == nil || status == http.StatusOK {
			t.Errorf("%s is readable: status=%d body=%s", path, status, body)
		}
	}
	body, status, err := get("/")
	if err != nil || strings.Contains(body, utils.TrashDirName) || !strings.Contains(body, "b.txt") {
		t.Fatalf("listing: status=%d err=%v body=%s", status, err, body)
	}
	if response := f.deleteAs(&f.user, "?permanent=true", "/.trash"); len(response.Failed) != 1 {
		t.Fatalf("the trash folder could be deleted: %+v", response)
	}

	for _, item := range []MoveCopyItem{
		{FromPath: "/.trash", ToPath: "/exposed"},
		{FromPath: "/b.txt", ToPath: "/.trash/b.txt"},
	} {
		item.FromSource, item.ToSource = "Downloads", "Downloads"
		payload, err := json.Marshal(MoveCopyRequest{Action: "move", Items: []MoveCopyItem{item}})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		_, _ = ResourcePatchHandler(rec, httptest.NewRequest(http.MethodPatch, "/api/resources", bytes.NewReader(payload)), &requestContext{User: &f.user})
		f.wantGone(item.ToPath)
	}

	// With only the trash left the folder lists as empty instead of as access denied.
	f.trash("/b.txt", "/sub")
	if body, status, err := get("/"); err != nil {
		t.Fatalf("listing with only trash left: status=%d err=%v body=%s", status, err, body)
	}
}

func TestTrashStaysReservedWhenDisabled(t *testing.T) {
	f := setupTrashTest(t, "/Team", map[string]string{"a.txt": "a", "vault/.trash/note.md": "n"})
	f.trash("/a.txt")
	id := f.single(&f.user).ID
	setTrashConfig(settings.TrashConfig{})
	permitted := func(path string) bool {
		return state.AccessPermitted(f.sourcePath(), utils.IndexPathFromNormalized("/Team"+path, true), "admin")
	}
	for _, path := range []string{"/.trash", "/.trash/" + id, "/.trash/" + id + "/data/a.txt", "/.trash/" + strings.ToLower(id)} {
		if permitted(path) {
			t.Errorf("%s is exposed by disabling the trash", path)
		}
	}
	// Folders of other apps are handed back.
	for _, path := range []string{"/vault/.trash", "/vault/.trash/note.md"} {
		if !permitted(path) {
			t.Errorf("%s is still reserved with the trash disabled", path)
		}
	}
	idx := indexing.GetIndex("Downloads")
	if err := idx.RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.GetReducedMetadata("/Team/.trash/"+id, true); ok {
		t.Error("the trashed item was indexed")
	}
	if err := os.RemoveAll(filepath.Join(f.root, utils.TrashDirName, id)); err != nil {
		t.Fatal(err)
	}
	if !permitted("/.trash") {
		t.Error("the empty trash is still reserved with the trash disabled")
	}
}

// A regular file named like the trash must not make its folder fail to list.
func TestTrashNamedFileListsAsEmpty(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"sub/.trash": "x"})
	f.user.ShowHidden = true
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/resources?source=Downloads&path=/sub", nil)
	if status, err := resourceGetHandler(rec, req, &requestContext{User: &f.user}); err != nil || strings.Contains(rec.Body.String(), utils.TrashDirName) {
		t.Fatalf("status=%d err=%v body=%s", status, err, rec.Body)
	}
}

// Rules on the target of a symlinked folder apply to items deleted through the symlink,
// also once the symlink is gone.
func TestTrashKeepsAccessRulesThroughSymlink(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"private/secret.txt": "s", "private/dir/hidden/x": "x"})
	if err := os.Symlink("private", filepath.Join(f.root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	bob := f.otherUser("bob")
	if err := state.DenyUser(f.root, utils.IndexPathFromNormalized("/private/secret.txt", false), "bob"); err != nil {
		t.Fatal(err)
	}
	if err := state.DenyUser(f.root, utils.IndexPathFromNormalized("/private/dir/hidden", true), "bob"); err != nil {
		t.Fatal(err)
	}
	f.trash("/alias/secret.txt", "/alias/dir")
	check := func() {
		t.Helper()
		if items := f.list(bob); len(items) != 0 {
			t.Fatalf("bob sees %+v", items)
		}
		for _, entry := range f.list(&f.user) {
			f.wantFailure(trashDeleteHandler, bob, TrashRequest{IDs: []string{entry.ID}}, "", "not found")
		}
	}
	check()
	if err := os.Remove(filepath.Join(f.root, "alias")); err != nil {
		t.Fatal(err)
	}
	check()
	if items := f.list(&f.user); len(items) != 2 {
		t.Fatalf("admin sees %d items, want 2", len(items))
	}
}

func TestTrashConcurrentRestoreKeepsBothVersions(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "1"})
	f.trash("/a.txt")
	f.write("a.txt", "2")
	f.trash("/a.txt")
	tr, err := trash.Open("Downloads", "/")
	if err != nil {
		t.Fatal(err)
	}
	entries := f.list(&f.user)
	// Both pass the check before either has moved its file.
	targets := make([]string, len(entries))
	for i, entry := range entries {
		if targets[i], err = tr.RestoreTarget(entry, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Restore(entries[0], targets[0]); err != nil {
		t.Fatal(err)
	}
	if err := tr.Restore(entries[1], targets[1]); !errors.Is(err, trash.ErrExists) {
		t.Fatalf("second restore returned %v, want ErrExists", err)
	}
	f.wantContent("a.txt", "2")
	if left := f.single(&f.user); left.ID != entries[1].ID {
		t.Fatalf("left in trash: %+v", left)
	}
}

func TestTrashHidesRealPathsInErrors(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a"})
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	f.trash("/a.txt")
	dir := filepath.Join(f.root, utils.TrashDirName)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0755) })
	_, listErr := trashListHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/trash?source=Downloads", nil), &requestContext{User: &f.user})
	_, _, emptyErr := f.call(trashDeleteHandler, &f.user, TrashRequest{All: true})
	for _, err := range []error{listErr, emptyErr} {
		if err == nil || strings.Contains(err.Error(), f.root) {
			t.Errorf("err = %v, want one without the real path", err)
		}
	}
}

func TestTrashIgnoresForgedInfo(t *testing.T) {
	f := setupTrashTest(t, "/scoped", map[string]string{"a.txt": "a"})
	valid := trash.Entry{Name: "x", Path: "/x", DeletedAt: time.Now()}
	for i, change := range []func(*trash.Entry){
		func(e *trash.Entry) { e.Path, e.Name = "/../../x", "x" },
		func(e *trash.Entry) { e.Path, e.Name = "/", "." },
		func(e *trash.Entry) { e.Name = "../../../a.txt" },
		func(e *trash.Entry) { e.Path = "/.trash/x" },
		func(e *trash.Entry) { e.Path = "x" },
		func(e *trash.Entry) { e.Size = -1 },
	} {
		entry := valid
		change(&entry)
		info, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(utils.TrashDirName, "20260101T00000"+string(rune('0'+i))+"-0123abcd")
		f.write(filepath.Join(dir, "info.json"), string(info))
		f.write(filepath.Join(dir, "data", "x"), "x")
	}
	if items := f.list(&f.user); len(items) != 0 {
		t.Fatalf("forged entries listed: %+v", items)
	}
}

func TestTrashRefusesSymlinkedFolder(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a"})
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.root, utils.TrashDirName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if response := f.deleteAs(&f.user, "", "/a.txt"); len(response.Failed) != 1 {
		t.Fatalf("delete through a symlinked trash succeeded: %+v", response)
	}
	f.wantContent("a.txt", "a")
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("symlink target was written to: %v, %v", entries, err)
	}
}

func TestTrashSymlinkItem(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"target.txt": "t"})
	if err := os.Symlink("target.txt", filepath.Join(f.root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	f.trash("/link")
	f.wantGone("link")
	f.wantContent("target.txt", "t")
	f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{f.single(&f.user).ID}})
	if target, err := os.Readlink(filepath.Join(f.root, "link")); err != nil || target != "target.txt" {
		t.Fatalf("restored link = %q, %v", target, err)
	}
}

func TestTrashPermissions(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"a.txt": "a"})
	f.trash("/a.txt")
	id := f.single(&f.user).ID
	limited := func(perms users.SourceFilePermissions) *users.User {
		user := f.otherUser("limited")
		user.BackendScopes = []users.BackendScope{{Path: f.root, Scope: "/", Permissions: perms}}
		return user
	}
	list := func(_ http.ResponseWriter, _ *http.Request, d *requestContext) (int, error) {
		return trashListHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/trash?source=Downloads", nil), d)
	}
	for name, tc := range map[string]struct {
		handler handleFunc
		perms   users.SourceFilePermissions
	}{
		"list":    {list, users.SourceFilePermissions{Create: true, Delete: true}},
		"restore": {trashRestoreHandler, users.SourceFilePermissions{View: true, Delete: true}},
		"delete":  {trashDeleteHandler, users.SourceFilePermissions{View: true, Create: true}},
	} {
		if _, status, err := f.call(tc.handler, limited(tc.perms), TrashRequest{IDs: []string{id}}); err == nil || status != http.StatusForbidden {
			t.Errorf("%s: status=%d err=%v, want forbidden", name, status, err)
		}
	}
	indexing.GetIndex("Downloads").Config.ReadOnly = true
	for name, handler := range map[string]handleFunc{"restore": trashRestoreHandler, "delete": trashDeleteHandler} {
		if _, status, err := f.call(handler, &f.user, TrashRequest{IDs: []string{id}}); err == nil || status != http.StatusForbidden {
			t.Errorf("%s on read-only source: status=%d err=%v", name, status, err)
		}
	}
}

func TestTrashQuota(t *testing.T) {
	f := setupTrashTest(t, "/", nil)
	nested, _ := seedNestedQuotaFixture(t, f.root, "/", &f.user) // public/nested/file uses 5 of 100 bytes
	// Covers the trash as well as the original path.
	whole, err := state.CreateFolderQuota(f.root, "/", f.user.ID, 20, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ApplyAccountedUsageDelta(&f.user, "Downloads", f.root, "/direct", "", 15); err != nil {
		t.Fatal(err)
	}
	usage := func(id string) int64 {
		used, _ := state.GetQuotaCounterSnapshot(id)
		return used
	}
	before := usage(whole.ID)

	f.trash("/public/nested/file")
	if got := usage(nested.ID); got != 0 {
		t.Fatalf("nested usage after trashing=%d, want 0", got)
	}
	if got := usage(whole.ID); got != before-5 {
		t.Fatalf("usage after trashing=%d, want %d", got, before-5)
	}
	id := f.single(&f.user).ID

	fill := 20 - usage(whole.ID)
	if err := state.ApplyAccountedUsageDelta(&f.user, "Downloads", f.root, "/direct", "", fill); err != nil {
		t.Fatal(err)
	}
	f.wantFailure(trashRestoreHandler, &f.user, TrashRequest{IDs: []string{id}}, "", "uota")
	f.wantGone("public/nested/file")
	if err := state.ApplyAccountedUsageDelta(&f.user, "Downloads", f.root, "/direct", "", -fill); err != nil {
		t.Fatal(err)
	}

	f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{id}})
	if got := usage(nested.ID); got != 5 {
		t.Fatalf("nested usage after restore=%d, want 5", got)
	}
	if got := usage(whole.ID); got != before {
		t.Fatalf("usage after restore=%d, want %d", got, before)
	}
}

func TestTrashQuotaSymlink(t *testing.T) {
	f := setupTrashTest(t, "/", map[string]string{"docs/target.txt": "12345"})
	if err := os.Symlink("target.txt", filepath.Join(f.root, "docs", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	f.write("docs/dir/x", "123")
	if err := os.Symlink("dir", filepath.Join(f.root, "docs", "dirlink")); err != nil {
		t.Fatal(err)
	}
	folder, err := state.CreateFolderQuota(f.root, "/docs", f.user.ID, 100, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ApplyAccountedUsageDelta(&f.user, "Downloads", f.root, "/docs/x", "", 50); err != nil {
		t.Fatal(err)
	}
	before, _ := state.GetQuotaCounterSnapshot(folder.ID)
	for path, content := range map[string]string{"docs/link": "12345", "docs/dirlink": "123"} {
		f.trash("/" + path)
		f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{f.single(&f.user).ID}})
		if strings.HasSuffix(path, "dirlink") {
			f.wantContent(path+"/x", content)
		} else {
			f.wantContent(path, content)
		}
		if after, _ := state.GetQuotaCounterSnapshot(folder.ID); after != before {
			t.Fatalf("usage after restoring %s=%d, want %d", path, after, before)
		}
	}
}

func TestTrashRetention(t *testing.T) {
	f := setupTrashTest(t, "/scoped", map[string]string{"a.txt": "a"})
	if err := state.UpdateUser(&f.user, "", "backendScopes"); err != nil {
		t.Fatal(err)
	}
	f.trash("/a.txt")
	purge := func(days int, after time.Duration) int {
		setTrashConfig(settings.TrashConfig{Enabled: true, RetentionDays: days})
		trash.PurgeExpired(time.Now().Add(after))
		return len(f.list(&f.user))
	}
	const day = 24 * time.Hour
	if purge(0, 1000*day) != 1 {
		t.Fatal("item expired although retention is disabled")
	}
	if purge(7, 6*day) != 1 {
		t.Fatal("item expired early")
	}
	if purge(7, 8*day) != 0 {
		t.Fatal("item did not expire")
	}

	// The trash of a scope that no user has any more still expires.
	f.write("b.txt", "b")
	f.trash("/b.txt")
	id := f.single(&f.user).ID
	moved := f.user
	moved.BackendScopes = slices.Clone(f.user.BackendScopes)
	moved.BackendScopes[0].Scope = "/elsewhere"
	if err := state.UpdateUser(&moved, "", "backendScopes"); err != nil {
		t.Fatal(err)
	}
	trash.PurgeExpired(time.Now().Add(6 * day))
	f.wantContent(filepath.Join(utils.TrashDirName, id, "data", "b.txt"), "b")
	trash.PurgeExpired(time.Now().Add(8 * day))
	f.wantGone(filepath.Join(utils.TrashDirName, id))
}

func (f *trashFixture) sourcePath() string {
	return strings.TrimSuffix(f.root, f.scope)
}

func TestTrashShareDelete(t *testing.T) {
	f := setupTrashTest(t, "/scoped", map[string]string{"shared/a.txt": "a"})
	d := &requestContext{
		User:      &users.User{FrontendUser: users.FrontendUser{Username: "anonymous"}},
		ShareUser: &f.user,
		Share: share.Share{
			SourcePath: settings.Config.Server.NameToSource["Downloads"].Path,
			UserID:     f.user.ID,
		},
	}
	d.Share.Hash = "h"
	d.Share.Path = "/scoped/shared"
	d.Share.AllowDelete = true
	// Visitors cannot bypass the owner's trash.
	req := httptest.NewRequest(http.MethodDelete, "/public/api/resources/bulk?permanent=true", strings.NewReader(`[{"path":"/a.txt"}]`))
	if status, err := ResourceBulkDeleteHandler(httptest.NewRecorder(), req, d); err != nil {
		t.Fatalf("bulk: status=%d err=%v", status, err)
	}
	if entry := f.single(&f.user); entry.Path != "/shared/a.txt" {
		t.Fatalf("unexpected entry %+v", entry)
	}
}

func TestTrashWebDAV(t *testing.T) {
	for _, scope := range []string{"/", "/scoped"} {
		t.Run(scope, func(t *testing.T) {
			f := setupTrashTest(t, scope, map[string]string{"dir/a.txt": "a", "from.txt": "new", "to.txt": "old"})
			dav := func(method, path, destination string) int {
				req := httptest.NewRequest(method, "/dav/Downloads"+path, nil)
				req.SetPathValue("source", "Downloads")
				req.SetPathValue("path", path)
				if destination != "" {
					req.Header.Set("Destination", "/dav/Downloads"+destination)
					req.Header.Set("Overwrite", "T")
				}
				rec := httptest.NewRecorder()
				if _, err := webDAVHandler(rec, req, &requestContext{User: &f.user}); err != nil {
					t.Logf("%s %s: %v", method, path, err)
				}
				return rec.Code
			}
			// Overwriting is not deleting: the replaced file does not go to the trash.
			if code := dav("MOVE", "/from.txt", "/to.txt"); code != http.StatusNoContent {
				t.Fatalf("MOVE: code=%d", code)
			}
			f.wantContent("to.txt", "new")
			if items := f.list(&f.user); len(items) != 0 {
				t.Fatalf("overwrite went to the trash: %+v", items)
			}
			if code := dav(http.MethodDelete, "/dir", ""); code != http.StatusNoContent {
				t.Fatalf("DELETE: code=%d", code)
			}
			f.wantGone("dir")
			entry := f.single(&f.user)
			if entry.Path != "/dir" || !entry.IsDir {
				t.Fatalf("unexpected entry %+v", entry)
			}
			stored := filepath.Join(f.root, utils.TrashDirName, entry.ID, "data", "dir", "a.txt")
			dav(http.MethodDelete, "/.trash/"+entry.ID, "")
			if _, err := os.Stat(stored); err != nil {
				t.Fatalf("trash was reachable over WebDAV: %v", err)
			}
			f.mustCall(trashRestoreHandler, TrashRequest{IDs: []string{entry.ID}})
			f.wantContent("dir/a.txt", "a")
		})
	}
}
