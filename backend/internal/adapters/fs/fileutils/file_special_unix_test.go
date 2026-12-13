//go:build unix

package fileutils

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// copyWithTimeout fails the test instead of hanging when the copy blocks.
func copyWithTimeout(t *testing.T, copyFn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- copyFn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("copy blocked")
		return nil
	}
}

func TestCopyFile_RejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(src, 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	dst := filepath.Join(dir, "copy")

	err := copyWithTimeout(t, func() error { return CopyFile(src, dst) })
	if !errors.Is(err, errNotRegularFile) {
		t.Fatalf("CopyFile(fifo) error = %v, want %v", err, errNotRegularFile)
	}
	if _, statErr := os.Lstat(dst); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destination should not exist: %v", statErr)
	}
}

// A cross-mount move of a directory that holds a FIFO must fail without
// blocking, and must leave the source in place.
func TestMoveFileCrossDevice_DirectoryWithFIFOKeepsSource(t *testing.T) {
	otherMount, err := os.MkdirTemp("/dev/shm", "filebrowser-fifo-")
	if err != nil {
		t.Skipf("/dev/shm is not available: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(otherMount) })
	srcRoot := t.TempDir()
	var srcSt, dstSt syscall.Stat_t
	if err = syscall.Stat(srcRoot, &srcSt); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Stat(otherMount, &dstSt); err != nil {
		t.Fatal(err)
	}
	if srcSt.Dev == dstSt.Dev {
		t.Skip("the temp dir and /dev/shm are on the same device")
	}

	src := filepath.Join(srcRoot, "dir")
	if err = os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(src, "a.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	dst := filepath.Join(otherMount, "dir")

	err = copyWithTimeout(t, func() error { return MoveFile(src, dst) })
	if !errors.Is(err, errNotRegularFile) {
		t.Fatalf("MoveFile error = %v, want %v", err, errNotRegularFile)
	}
	for _, name := range []string{"a.txt", "pipe"} {
		if _, statErr := os.Lstat(filepath.Join(src, name)); statErr != nil {
			t.Fatalf("source entry %s should remain after a failed move: %v", name, statErr)
		}
	}
}
