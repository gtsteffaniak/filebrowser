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

func TestRenameInDir_RefusesRoot(t *testing.T) {
	dir := webdav.Dir(t.TempDir())
	if err := renameInDir(dir, "/", "/moved"); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving the root: err = %v, want os.ErrInvalid", err)
	}
	if err := renameInDir(dir, "/file", "/"); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("moving onto the root: err = %v, want os.ErrInvalid", err)
	}
}
