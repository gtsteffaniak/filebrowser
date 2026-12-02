//go:build !windows

package fileutils

import (
	"os"
	"path/filepath"
	"testing"
)

func assertSameFile(t *testing.T, a, b string) {
	t.Helper()
	ai, err := os.Stat(a)
	if err != nil {
		t.Fatalf("stat %s: %v", a, err)
	}
	bi, err := os.Stat(b)
	if err != nil {
		t.Fatalf("stat %s: %v", b, err)
	}
	if !os.SameFile(ai, bi) {
		t.Fatalf("%s and %s are not the same file (expected a hard link)", a, b)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHardlinkFileSingleFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "sub", "dst.txt")
	writeTestFile(t, src, "hello")

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}
	assertSameFile(t, src, dst)
}

func TestHardlinkFileReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "dst.txt")
	writeTestFile(t, src, "new")
	writeTestFile(t, dst, "old")

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}
	assertSameFile(t, src, dst)

	leftovers, _ := filepath.Glob(filepath.Join(dir, ".fb-hardlink-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary link directories left behind: %v", leftovers)
	}
}

func TestHardlinkFileReplacesSymlinkWithoutFollowing(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	target := filepath.Join(dir, "target.txt")
	dst := filepath.Join(dir, "dst.txt")
	writeTestFile(t, src, "src")
	writeTestFile(t, target, "target")
	if err := os.Symlink(target, dst); err != nil {
		t.Fatal(err)
	}

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}
	assertSameFile(t, src, dst)
	if got, _ := os.ReadFile(target); string(got) != "target" {
		t.Fatalf("symlink target was modified: %q", got)
	}
}

func TestHardlinkFileDirectory(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	writeTestFile(t, filepath.Join(src, "a.txt"), "a")
	writeTestFile(t, filepath.Join(src, "nested", "b.txt"), "b")
	if err := os.MkdirAll(filepath.Join(src, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}

	assertSameFile(t, filepath.Join(src, "a.txt"), filepath.Join(dst, "a.txt"))
	assertSameFile(t, filepath.Join(src, "nested", "b.txt"), filepath.Join(dst, "nested", "b.txt"))

	if info, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory not recreated: %v", err)
	}
	srcDirInfo, _ := os.Stat(src)
	dstDirInfo, _ := os.Stat(dst)
	if os.SameFile(srcDirInfo, dstDirInfo) {
		t.Fatal("directory itself must be recreated, not linked")
	}

	linkTarget, err := os.Readlink(filepath.Join(dst, "link"))
	if err != nil {
		t.Fatalf("symlink not recreated: %v", err)
	}
	if linkTarget != "a.txt" {
		t.Fatalf("symlink target = %q, want %q", linkTarget, "a.txt")
	}
}

func TestHardlinkFileMissingSource(t *testing.T) {
	dir := t.TempDir()
	if err := HardlinkFile(filepath.Join(dir, "missing"), filepath.Join(dir, "dst")); err == nil {
		t.Fatal("expected error for missing source")
	}
}

func TestHardlinkFileDirectoryDoesNotFollowDestinationSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	outside := filepath.Join(dir, "outside")
	writeTestFile(t, filepath.Join(src, "nested", "b.txt"), "b")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	// An existing destination subdirectory is a symlink to somewhere else.
	if err := os.Symlink(outside, filepath.Join(dst, "nested")); err != nil {
		t.Fatal(err)
	}

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(outside, "b.txt")); err == nil {
		t.Fatal("hard link was written through the destination symlink")
	}
	info, err := os.Lstat(filepath.Join(dst, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("destination subdirectory should be a real directory, mode=%v", info.Mode())
	}
	assertSameFile(t, filepath.Join(src, "nested", "b.txt"), filepath.Join(dst, "nested", "b.txt"))
}

func TestHardlinkFileReadOnlySourceDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory write permissions")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	writeTestFile(t, filepath.Join(src, "a.txt"), "a")
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(src, 0o755)
		_ = os.Chmod(dst, 0o755)
	})

	if err := HardlinkFile(src, dst); err != nil {
		t.Fatalf("HardlinkFile: %v", err)
	}
	assertSameFile(t, filepath.Join(src, "a.txt"), filepath.Join(dst, "a.txt"))
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o555 {
		t.Fatalf("destination mode = %v, want 0555", info.Mode().Perm())
	}
}

func TestHardlinkFileDirectoryRemovesPartialTreeOnFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read an unreadable directory")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	writeTestFile(t, filepath.Join(src, "a.txt"), "a")
	locked := filepath.Join(src, "z-locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	dst := filepath.Join(dir, "dst")
	if err := HardlinkFile(src, dst); err == nil {
		t.Fatal("expected an error for an unreadable subdirectory")
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("partial destination tree left behind: %v", err)
	}
}

func TestHardlinkFileDirectoryRemovesPartialTreeWithReadOnlySubdir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	readOnly := filepath.Join(src, "a-readonly")
	writeTestFile(t, filepath.Join(readOnly, "inner.txt"), "inner")
	if err := os.Chmod(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(src, "z-locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst")
	t.Cleanup(func() {
		_ = os.Chmod(readOnly, 0o755)
		_ = os.Chmod(locked, 0o755)
		_ = os.Chmod(filepath.Join(dst, "a-readonly"), 0o755)
	})

	if err := HardlinkFile(src, dst); err == nil {
		t.Fatal("expected an error for an unreadable subdirectory")
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("partial destination tree left behind: %v", err)
	}
}
