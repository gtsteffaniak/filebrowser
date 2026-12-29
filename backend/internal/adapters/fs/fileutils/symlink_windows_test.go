//go:build windows

package fileutils

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCopyFile_PreservesDirectorySymlinkTargetOnWindows(t *testing.T) {
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "child.txt"), []byte("outside-child"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(outsideFile, []byte("outside-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	danglingTarget := filepath.Join(t.TempDir(), "removed-dir")
	if err := os.Mkdir(danglingTarget, 0o755); err != nil {
		t.Fatal(err)
	}

	work := t.TempDir()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(src, "ext-dir-link")); err != nil {
		t.Skipf("symlink creation requires privileges on Windows: %v", err)
	}
	if err := os.Symlink(danglingTarget, filepath.Join(src, "dangling-dir-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(danglingTarget); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(src, "ext-file-link")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(work, "dst")
	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	assertDirLinkAttr := func(path string, wantDir bool) {
		t.Helper()
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatalf("Lstat(%q): %v", path, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%q should be a symlink", path)
		}
		attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
		if !ok {
			t.Fatalf("unexpected Sys() type %T for %q", info.Sys(), path)
		}
		gotDir := attr.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
		if gotDir != wantDir {
			t.Fatalf("%q FILE_ATTRIBUTE_DIRECTORY = %v, want %v", path, gotDir, wantDir)
		}
	}

	extDirLink := filepath.Join(dst, "ext-dir-link")
	assertDirLinkAttr(extDirLink, true)
	got, err := os.ReadFile(filepath.Join(extDirLink, "child.txt"))
	if err != nil || string(got) != "outside-child" {
		t.Fatalf("ReadFile through copied directory symlink = %q, err=%v", got, err)
	}

	assertDirLinkAttr(filepath.Join(dst, "dangling-dir-link"), true)

	extFileLink := filepath.Join(dst, "ext-file-link")
	assertDirLinkAttr(extFileLink, false)
	gotFile, err := os.ReadFile(extFileLink)
	if err != nil || string(gotFile) != "outside-file" {
		t.Fatalf("ReadFile through copied file symlink = %q, err=%v", gotFile, err)
	}
}
