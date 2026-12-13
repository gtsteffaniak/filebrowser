//go:build linux

package web

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/net/webdav"
)

func deviceOf(t *testing.T, path string) uint64 {
	t.Helper()
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return uint64(st.Dev)
}

// A WebDAV MOVE between two mounts inside one source must not fail with EXDEV.
// /dev/shm is a tmpfs, so it is on a different device than the test's temp dir.
func TestRenameInDir_MovesAcrossMounts(t *testing.T) {
	otherMount, err := os.MkdirTemp("/dev/shm", "filebrowser-webdav-")
	if err != nil {
		t.Skipf("/dev/shm is not available: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(otherMount) })
	srcDir := t.TempDir()
	if deviceOf(t, srcDir) == deviceOf(t, otherMount) {
		t.Skip("the temp dir and /dev/shm are on the same device")
	}

	src := filepath.Join(srcDir, "src.txt")
	dst := filepath.Join(otherMount, "dst.txt")
	if err = os.WriteFile(src, []byte("moved"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err = renameInDir(webdav.Dir("/"), src, dst); err != nil {
		t.Fatalf("renameInDir across mounts: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("destination missing after move: %v", err)
	}
	if string(got) != "moved" {
		t.Fatalf("destination content = %q, want %q", got, "moved")
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source still exists after move: %v", err)
	}
}

// Moving a directory into itself must fail, also when the destination is on
// another mount, where the copy fallback would otherwise copy it into itself.
func TestRenameInDir_RefusesDescendantAcrossMounts(t *testing.T) {
	otherMount, err := os.MkdirTemp("/dev/shm", "filebrowser-webdav-")
	if err != nil {
		t.Skipf("/dev/shm is not available: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(otherMount) })
	srcDir := t.TempDir()
	if deviceOf(t, srcDir) == deviceOf(t, otherMount) {
		t.Skip("the temp dir and /dev/shm are on the same device")
	}

	// src/mnt is a symlink to the other mount, so src/mnt/new is inside src
	// but on another device.
	src := filepath.Join(srcDir, "src")
	if err = os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(src, "file.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(otherMount, filepath.Join(src, "mnt")); err != nil {
		t.Fatal(err)
	}

	err = renameInDir(webdav.Dir("/"), src, filepath.Join(src, "mnt", "new"))
	if !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving a directory into itself: err = %v, want os.ErrInvalid", err)
	}
	if _, err = os.Stat(filepath.Join(otherMount, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination was created: %v", err)
	}
	if _, err = os.Stat(filepath.Join(src, "file.txt")); err != nil {
		t.Fatalf("source changed: %v", err)
	}

	// A destination on the other mount whose parent is a symlink back into src.
	if err = os.Symlink(src, filepath.Join(otherMount, "back")); err != nil {
		t.Fatal(err)
	}
	err = renameInDir(webdav.Dir("/"), src, filepath.Join(otherMount, "back", "new"))
	if !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving a directory into itself through a symlink: err = %v, want os.ErrInvalid", err)
	}
	if _, err = os.Stat(filepath.Join(src, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination was created: %v", err)
	}
}

// A symlink is moved as an entry, so moving it into the directory it points to
// is allowed.
func TestRenameInDir_MovesSymlinkIntoItsTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	if err := renameInDir(webdav.Dir(root), "/link", "/target/moved-link"); err != nil {
		t.Fatalf("moving a symlink into its target: %v", err)
	}
	moved := filepath.Join(target, "moved-link")
	info, err := os.Lstat(moved)
	if err != nil {
		t.Fatalf("moved symlink missing: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is not a symlink", moved)
	}
	if _, err = os.Lstat(filepath.Join(root, "link")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source symlink still exists: %v", err)
	}
}

func TestRenameInDir_RefusesRoot(t *testing.T) {
	dir := webdav.Dir(t.TempDir())
	if err := renameInDir(dir, "/", "/moved"); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving the root: err = %v, want os.ErrInvalid", err)
	}
	if err := renameInDir(dir, "/file", "/"); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving onto the root: err = %v, want os.ErrInvalid", err)
	}
}
