//go:build !windows

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/net/webdav"

	databasequota "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// exdevRenameFS wraps a webdav.FileSystem and simulates cross-device (EXDEV)
// failures from Rename while delegating all other operations to the real Dir.
type exdevRenameFS struct {
	webdav.FileSystem
}

func (e *exdevRenameFS) Rename(_ context.Context, oldName, newName string) error {
	return &os.LinkError{Op: "rename", Old: oldName, New: newName, Err: syscall.EXDEV}
}

func doCrossDeviceWebDAVMove(t *testing.T, sourcePath string, user *users.User, srcPath, dstPath, overwrite string) int {
	t.Helper()
	settings.Config.Http.BaseURL = "/"
	prefix := "/dav/Downloads"
	req := httptest.NewRequest("MOVE", prefix+srcPath, nil)
	req.Header.Set("Destination", "http://example.com"+prefix+dstPath)
	if overwrite != "" {
		req.Header.Set("Overwrite", overwrite)
	}

	idx := indexing.GetIndex("Downloads")
	if idx == nil {
		t.Fatal("Downloads index not found")
	}
	perms, err := effectiveFilePerms(&requestContext{User: user}, "Downloads")
	if err != nil {
		t.Fatalf("effectiveFilePerms: %v", err)
	}
	ffs := &filteredFileSystem{
		fs:        &exdevRenameFS{FileSystem: webdav.Dir(sourcePath)},
		source:    "Downloads",
		user:      user,
		filePerms: perms,
		httpReq:   req,
	}

	w := httptest.NewRecorder()
	if status, err := preflightWebDAVMove(w, req, ffs, srcPath, prefix); status != 0 {
		if w.Code == 0 || w.Code == http.StatusOK {
			w.Code = status
		}
		if err != nil {
			t.Logf("preflight error: %v", err)
		}
		return w.Code
	}
	defer releaseWebDAVMoveAdmission(ffs)

	wd := &webdav.Handler{
		Prefix:     prefix,
		FileSystem: ffs,
		LockSystem: idx.WebdavLock,
	}
	wd.ServeHTTP(w, req)
	return w.Code
}

func TestWebDAV_MoveCrossDeviceOverwriteFile(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"a", "b"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "a", "src.txt"), []byte("src\n"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "b", "target.txt"), []byte("target\n"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}

	code := doCrossDeviceWebDAVMove(t, sourcePath, &user, "/a/src.txt", "/b/target.txt", "T")
	if code != http.StatusNoContent && code != http.StatusCreated {
		t.Fatalf("cross-device overwrite MOVE: code=%d want 204/201", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "b", "target.txt"))
	if err != nil {
		t.Fatalf("destination missing after cross-device overwrite MOVE: %v", err)
	}
	if string(got) != "src\n" {
		t.Fatalf("destination content=%q want %q", string(got), "src\n")
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "a", "src.txt")); !os.IsNotExist(err) {
		t.Fatalf("source still exists after cross-device MOVE: %v", err)
	}
}

func TestWebDAV_MoveCrossDeviceDirectory(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"a/folder/sub", "b"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "a", "folder", "sub", "nested.txt"), []byte("hello"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}

	code := doCrossDeviceWebDAVMove(t, sourcePath, &user, "/a/folder", "/b/folder", "T")
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("cross-device directory MOVE: code=%d want 201/204", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "b", "folder", "sub", "nested.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("moved nested file: err=%v content=%q", err, string(got))
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "a", "folder")); !os.IsNotExist(err) {
		t.Fatalf("source directory still exists after cross-device MOVE: %v", err)
	}
}

func TestWebDAV_MoveCrossDeviceOverwriteTightQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"dest", "src"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const size = 4 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "dest", "file.bin"), []byte(strings.Repeat("d", size)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "file.bin"), []byte(strings.Repeat("s", size)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	q, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, size, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/dest/file.bin", "", size); applyErr != nil {
		t.Fatal(applyErr)
	}

	code := doCrossDeviceWebDAVMove(t, sourcePath, &user, "/src/file.bin", "/dest/file.bin", "T")
	if code != http.StatusNoContent && code != http.StatusCreated {
		t.Fatalf("cross-device tight overwrite MOVE: code=%d want 204/201", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "dest", "file.bin"))
	if err != nil || len(got) != size || got[0] != 's' {
		t.Fatalf("destination not replaced: err=%v len=%d", err, len(got))
	}
	if used, reserved := state.GetQuotaCounterSnapshot(q.ID); used != size || reserved != 0 {
		t.Fatalf("quota after cross-device overwrite: used=%d reserved=%d want %d/0", used, reserved, size)
	}
}

func TestWebDAV_CrossDeviceMoveRejectsDescendantDestination(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "dir", "sub"), 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "dir", "a.txt"), []byte("a"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	perms, err := effectiveFilePerms(&requestContext{User: &user}, "Downloads")
	if err != nil {
		t.Fatalf("effectiveFilePerms: %v", err)
	}
	ffs := &filteredFileSystem{
		fs:        &exdevRenameFS{FileSystem: webdav.Dir(sourcePath)},
		source:    "Downloads",
		user:      &user,
		filePerms: perms,
	}
	err = ffs.crossDeviceMove("/dir", "/dir/sub/copy")
	if err == nil {
		t.Fatal("expected error when moving directory into its own descendant, got nil")
	}
	if !strings.Contains(err.Error(), "cannot move directory into itself") {
		t.Fatalf("expected descendant validation error before copying, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(sourcePath, "dir", "sub", "copy")); !os.IsNotExist(statErr) {
		t.Fatalf("descendant destination should not have been created: %v", statErr)
	}
}

func TestWebDAV_CrossDeviceMoveDoesNotDeletePreexistingDestinationOnError(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	dstFile := filepath.Join(sourcePath, "existing.txt")
	if writeErr := os.WriteFile(dstFile, []byte("keep-me"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	perms, err := effectiveFilePerms(&requestContext{User: &user}, "Downloads")
	if err != nil {
		t.Fatalf("effectiveFilePerms: %v", err)
	}
	ffs := &filteredFileSystem{
		fs:        &exdevRenameFS{FileSystem: webdav.Dir(sourcePath)},
		source:    "Downloads",
		user:      &user,
		filePerms: perms,
	}
	if err := ffs.crossDeviceMove("/missing.txt", "/existing.txt"); err == nil {
		t.Fatal("expected error when moving missing source, got nil")
	}
	got, readErr := os.ReadFile(dstFile)
	if readErr != nil || string(got) != "keep-me" {
		t.Fatalf("preexisting destination was altered: content=%q err=%v", string(got), readErr)
	}
}
