package fileutils

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

type copyFileRangeRejectingWriter struct {
	bytes.Buffer
	readFromCalls int
}

func (w *copyFileRangeRejectingWriter) ReadFrom(r io.Reader) (int64, error) {
	w.readFromCalls++
	buf := make([]byte, 4)
	n, err := r.Read(buf)
	if n > 0 {
		_, _ = w.Write(buf[:n])
	}
	if err != nil {
		return int64(n), err
	}
	return int64(n), syscall.EBADF
}

func TestUnixModeToFileMode_setgid(t *testing.T) {
	m := unixModeToFileMode(0o2770)
	if got := m.Perm(); got != 0o770 {
		t.Fatalf("Perm() = %#o, want 0770", got)
	}
	if m&os.ModeSetgid == 0 {
		t.Fatal("expected ModeSetgid")
	}
	if m&os.ModeSetuid != 0 || m&os.ModeSticky != 0 {
		t.Fatalf("unexpected special bits: %#o", m)
	}
}

func TestCommonPrefix(t *testing.T) {
	testCases := map[string]struct {
		paths []string
		want  string
	}{
		"same lvl": {
			paths: []string{
				"/home/user/file1",
				"/home/user/file2",
			},
			want: "/home/user",
		},
		"sub folder": {
			paths: []string{
				"/home/user/folder",
				"/home/user/folder/file",
			},
			want: "/home/user/folder",
		},
		"relative path": {
			paths: []string{
				"/home/user/folder",
				"/home/user/folder/../folder2",
			},
			want: "/home/user",
		},
		"no common path": {
			paths: []string{
				"/home/user/folder",
				"/etc/file",
			},
			want: "",
		},
	}
	for name, tt := range testCases {
		t.Run(name, func(t *testing.T) {
			if got := CommonPrefix('/', tt.paths...); got != tt.want {
				t.Errorf("CommonPrefix() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCopyFilePreservesModTime(t *testing.T) {
	fileTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	dirTime := time.Date(2026, 6, 7, 8, 9, 0, 0, time.UTC)
	testCases := map[string]struct {
		isDir     bool
		checkPath map[string]time.Time
	}{
		"file":      {checkPath: map[string]time.Time{"": fileTime}},
		"directory": {isDir: true, checkPath: map[string]time.Time{"": dirTime, "nested.txt": fileTime}},
	}
	for name, tt := range testCases {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			dst := filepath.Join(t.TempDir(), "dst")
			srcPath := src
			if tt.isDir {
				nested := filepath.Join(src, "nested.txt")
				if err := os.WriteFile(nested, []byte("hi"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(nested, fileTime, fileTime); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(src, dirTime, dirTime); err != nil {
					t.Fatal(err)
				}
			} else {
				srcPath = filepath.Join(src, "file.txt")
				if err := os.WriteFile(srcPath, []byte("hi"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(srcPath, fileTime, fileTime); err != nil {
					t.Fatal(err)
				}
			}
			if err := CopyFile(srcPath, dst); err != nil {
				t.Fatal(err)
			}
			for rel, want := range tt.checkPath {
				p := dst
				if rel != "" {
					p = filepath.Join(dst, rel)
				}
				got, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if !got.ModTime().Equal(want) {
					t.Errorf("%s: got mtime = %v, want %v", p, got.ModTime(), want)
				}
			}
		})
	}
}

// moveViaCrossDeviceFallback mirrors MoveFile's EXDEV fallback (CopyFile + RemoveAll).
func moveViaCrossDeviceFallback(t *testing.T, src, dst string) {
	t.Helper()
	if err := CopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
}

func TestMoveFileDoesNotFallbackOnNonCrossDeviceError(t *testing.T) {
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "file.txt")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(srcDir, "existing-dir")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}

	err := MoveFile(src, dst)
	if err == nil {
		t.Fatal("expected rename error")
	}
	if _, statErr := os.Stat(src); statErr != nil {
		t.Fatalf("source file should remain after rename failure: %v", statErr)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("destination directory should be unchanged, got %d entries", len(entries))
	}
}

func TestMoveFileCrossDevicePreservesFilePermissions(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	src := filepath.Join(srcDir, "secret.txt")
	if err := os.WriteFile(src, []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dstDir, "secret.txt")

	moveViaCrossDeviceFallback(t, src, dst)
	got, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != 0o640 {
		t.Fatalf("dst perm = %#o, want 0640", got.Mode().Perm())
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("src should be removed, stat err = %v", err)
	}
}

func TestMoveFileCrossDeviceMovesDirectory(t *testing.T) {
	srcDir := t.TempDir()
	dstParent := t.TempDir()
	nested := filepath.Join(srcDir, "nested.txt")
	if err := os.WriteFile(nested, []byte("nested"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dstParent, "moved-dir")

	moveViaCrossDeviceFallback(t, srcDir, dst)
	movedNested := filepath.Join(dst, "nested.txt")
	if _, err := os.Stat(movedNested); err != nil {
		t.Fatalf("expected nested file at destination: %v", err)
	}
	got, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != 0o755 {
		t.Fatalf("dst dir perm = %#o, want 0755", got.Mode().Perm())
	}
	if _, err := os.Stat(srcDir); !os.IsNotExist(err) {
		t.Fatalf("source directory should be removed, stat err = %v", err)
	}
}

func TestMoveFileCrossDevicePreservesSymlinkToFile(t *testing.T) {
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "target.txt")
	if err := os.WriteFile(target, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	link := filepath.Join(srcDir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dstDir, "link")

	moveViaCrossDeviceFallback(t, link, dst)
	gotTarget, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != target {
		t.Fatalf("link target = %q, want %q", gotTarget, target)
	}
	info, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected destination to remain a symlink")
	}
	if _, err := os.Stat(link); !os.IsNotExist(err) {
		t.Fatalf("source symlink should be removed, stat err = %v", err)
	}
}

func TestMoveFileCrossDevicePreservesSymlinkToDirectory(t *testing.T) {
	targetDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(targetDir, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	link := filepath.Join(srcDir, "dirlink")
	if err := os.Symlink(targetDir, link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dstDir, "dirlink")

	moveViaCrossDeviceFallback(t, link, dst)
	gotTarget, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != targetDir {
		t.Fatalf("link target = %q, want %q", gotTarget, targetDir)
	}
	info, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected destination to remain a symlink")
	}
}

func TestMoveFileCrossDeviceMovesDirectoryWithNestedSymlink(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target.txt")
	if err := os.WriteFile(target, []byte("linked"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcDir := t.TempDir()
	if err := os.Symlink(target, filepath.Join(srcDir, "nested-link")); err != nil {
		t.Fatal(err)
	}
	dstParent := t.TempDir()
	dst := filepath.Join(dstParent, "moved-dir")

	moveViaCrossDeviceFallback(t, srcDir, dst)
	movedLink := filepath.Join(dst, "nested-link")
	gotTarget, err := os.Readlink(movedLink)
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != target {
		t.Fatalf("nested link target = %q, want %q", gotTarget, target)
	}
	info, err := os.Lstat(movedLink)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected nested entry to remain a symlink")
	}
}

func TestCopySymlinkReplacesExistingDestination(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target.txt")
	if err := os.WriteFile(target, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	src := filepath.Join(workDir, "link")
	if err := os.Symlink(target, src); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(workDir, "existing")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copySymlink(src, dst); err != nil {
		t.Fatal(err)
	}
	gotTarget, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if gotTarget != target {
		t.Fatalf("link target = %q, want %q", gotTarget, target)
	}
	info, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected destination to be a symlink")
	}
}

func TestCopyFile_ReplacesDestinationSymlinkWithoutFollowingTarget(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(filepath.Dir(dir), "outside-victim.txt")
	if err := os.WriteFile(outside, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("copied"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, link); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("destination should be a regular file replacing the symlink entry")
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "keep me" {
		t.Fatalf("copy followed the symlink target: %v %q", err, got)
	}
	if body, err := os.ReadFile(link); err != nil || string(body) != "copied" {
		t.Fatalf("link path content = %q, err=%v", body, err)
	}
}

func TestMoveFile_ReplacesDestinationSymlinkWithoutFollowingTarget(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(filepath.Dir(dir), "outside-victim.txt")
	if err := os.WriteFile(outside, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("moved"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := MoveFile(src, link); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatal("source should be gone after move")
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("destination should be a regular file replacing the symlink entry")
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "keep me" {
		t.Fatalf("move followed the symlink target: %v %q", err, got)
	}
}

func TestCopyFileContentsFallsBackAfterCopyFileRangeBadFileDescriptor(t *testing.T) {
	const content = "complete file contents"
	src := struct{ io.Reader }{bytes.NewBufferString(content)}
	dst := &copyFileRangeRejectingWriter{}

	if err := copyFileContents(dst, src); err != nil {
		t.Fatal(err)
	}
	if got := dst.String(); got != content {
		t.Fatalf("copied contents = %q, want %q", got, content)
	}
	if dst.readFromCalls != 1 {
		t.Fatalf("ReadFrom calls = %d, want 1", dst.readFromCalls)
	}
}

func assertRealDir(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("Lstat(%q): %v", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("%q should be a real directory, not a symlink", path)
	}
	if !info.IsDir() {
		t.Fatalf("%q should be a directory, mode=%v", path, info.Mode())
	}
}

func TestCopyFile_DirectoryReplacesSymlinkSubdirWithoutFollowingTarget(t *testing.T) {
	outside := t.TempDir()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest", "src")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dest, "nested")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("copy followed destination subdir symlink into outside directory: err=%v", err)
	}
	assertRealDir(t, filepath.Join(dest, "nested"))
	got, err := os.ReadFile(filepath.Join(dest, "nested", "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest nested file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryReplacesSymlinkRootWithoutFollowingTarget(t *testing.T) {
	outside := t.TempDir()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest-link")
	if err := os.Symlink(outside, dest); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("copy followed destination root symlink into outside directory: err=%v", err)
	}
	assertRealDir(t, dest)
	got, err := os.ReadFile(filepath.Join(dest, "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryReplacesDeeplyNestedSymlinkSubdir(t *testing.T) {
	outside := t.TempDir()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a", "b", "c", "deep.txt"), []byte("deep"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(filepath.Join(dest, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dest, "a", "b")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(outside, "c")); !os.IsNotExist(err) {
		t.Fatalf("copy followed deeply nested destination symlink into outside directory: err=%v", err)
	}
	assertRealDir(t, filepath.Join(dest, "a", "b"))
	assertRealDir(t, filepath.Join(dest, "a", "b", "c"))
	got, err := os.ReadFile(filepath.Join(dest, "a", "b", "c", "deep.txt"))
	if err != nil || string(got) != "deep" {
		t.Fatalf("dest deep file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryReplacesDanglingSymlinkSubdir(t *testing.T) {
	outsideMissing := filepath.Join(t.TempDir(), "does-not-exist")
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideMissing, filepath.Join(dest, "nested")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if _, err := os.Lstat(outsideMissing); !os.IsNotExist(err) {
		t.Fatalf("dangling symlink target should remain absent: err=%v", err)
	}
	assertRealDir(t, filepath.Join(dest, "nested"))
	got, err := os.ReadFile(filepath.Join(dest, "nested", "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest nested file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryReplacesSymlinkToRegularFileAtSubdir(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	work := t.TempDir()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dest, "nested")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	victimBody, err := os.ReadFile(victim)
	if err != nil || string(victimBody) != "keep me" {
		t.Fatalf("victim file was modified: %q err=%v", victimBody, err)
	}
	assertRealDir(t, filepath.Join(dest, "nested"))
	got, err := os.ReadFile(filepath.Join(dest, "nested", "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest nested file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryReplacesInScopeSymlinkSubdir(t *testing.T) {
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	sibling := filepath.Join(dest, "sibling")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sibling, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sibling", filepath.Join(dest, "nested")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(sibling, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("copy followed in-scope relative symlink into sibling: err=%v", err)
	}
	assertRealDir(t, filepath.Join(dest, "nested"))
	got, err := os.ReadFile(filepath.Join(dest, "nested", "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest nested file = %q, err=%v", got, err)
	}
}

func TestCopyFile_DirectoryRejectsExistingRegularFileAtSubdir(t *testing.T) {
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	existingFile := filepath.Join(dest, "nested")
	if err := os.WriteFile(existingFile, []byte("keep file"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err == nil {
		t.Fatal("expected error when regular file collides with destination subdirectory")
	}
	got, err := os.ReadFile(existingFile)
	if err != nil || string(got) != "keep file" {
		t.Fatalf("existing regular file was modified: %q err=%v", got, err)
	}
}

func TestCopyFile_ReadOnly0555SourceDirectoryAndNested(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 0555 directory permissions are not enforced on Windows")
	}

	work := t.TempDir()
	src := filepath.Join(work, "ro-src")
	srcSub := filepath.Join(src, "sub")
	dst := filepath.Join(work, "ro-dst")
	dstSub := filepath.Join(dst, "sub")

	t.Cleanup(func() {
		for _, p := range []string{src, srcSub, dst, dstSub} {
			_ = os.Chmod(p, 0o755)
		}
		for _, p := range []string{
			filepath.Join(srcSub, "file.txt"),
			filepath.Join(dstSub, "file.txt"),
		} {
			_ = os.Chmod(p, 0o644)
		}
	})

	if err := os.MkdirAll(srcSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "top.txt"), []byte("top"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcSub, "file.txt"), []byte("readonly"), 0o444); err != nil {
		t.Fatal(err)
	}

	dirTime := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	subTime := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(srcSub, subTime, subTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, dirTime, dirTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcSub, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile(0555 dir): %v", err)
	}

	if got, err := os.ReadFile(filepath.Join(dst, "top.txt")); err != nil || string(got) != "top" {
		t.Fatalf("top.txt = %q, err=%v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(dstSub, "file.txt")); err != nil || string(got) != "readonly" {
		t.Fatalf("sub/file.txt = %q, err=%v", got, err)
	}

	dstInfo, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if dstInfo.Mode().Perm() != 0o555 {
		t.Fatalf("dst perm = %#o, want 0555", dstInfo.Mode().Perm())
	}
	if !dstInfo.ModTime().Equal(dirTime) {
		t.Fatalf("dst mtime = %v, want %v", dstInfo.ModTime(), dirTime)
	}

	dstSubInfo, err := os.Lstat(dstSub)
	if err != nil {
		t.Fatal(err)
	}
	if dstSubInfo.Mode().Perm() != 0o555 {
		t.Fatalf("dst/sub perm = %#o, want 0555", dstSubInfo.Mode().Perm())
	}
	if !dstSubInfo.ModTime().Equal(subTime) {
		t.Fatalf("dst/sub mtime = %v, want %v", dstSubInfo.ModTime(), subTime)
	}

	fileInfo, err := os.Lstat(filepath.Join(dstSub, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0o444 {
		t.Fatalf("dst/sub/file.txt perm = %#o, want 0444", fileInfo.Mode().Perm())
	}
}

func TestCopyDir_ReplacesSymlinkSubdirAndHandles0555(t *testing.T) {
	outside := t.TempDir()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	srcNested := filepath.Join(src, "nested")
	dest := filepath.Join(work, "dest")
	destNested := filepath.Join(dest, "nested")

	t.Cleanup(func() {
		for _, p := range []string{src, srcNested, dest, destNested} {
			_ = os.Chmod(p, 0o755)
		}
	})

	if err := os.MkdirAll(srcNested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcNested, "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(srcNested, 0o555); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(src, 0o555); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, destNested); err != nil {
		t.Fatal(err)
	}

	if err := CopyDir(src, dest); err != nil {
		t.Fatalf("CopyDir: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("CopyDir followed destination subdir symlink: err=%v", err)
	}
	assertRealDir(t, destNested)
	got, err := os.ReadFile(filepath.Join(destNested, "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest/nested/a.txt = %q, err=%v", got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Lstat(destNested)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o555 {
			t.Fatalf("dest/nested perm = %#o, want 0555", info.Mode().Perm())
		}
	}
}

func TestCopyFile_MergeIntoExistingReadOnly0555Directory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 0555 directory permissions are not enforced on Windows")
	}

	work := t.TempDir()
	src := filepath.Join(work, "src")
	dst := filepath.Join(work, "dst")
	t.Cleanup(func() {
		_ = os.Chmod(src, 0o755)
		_ = os.Chmod(dst, 0o755)
	})

	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("fresh"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "existing.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dst, 0o555); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile into existing 0555 dir: %v", err)
	}

	if got, err := os.ReadFile(filepath.Join(dst, "new.txt")); err != nil || string(got) != "fresh" {
		t.Fatalf("new.txt = %q, err=%v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "existing.txt")); err != nil || string(got) != "old" {
		t.Fatalf("existing.txt = %q, err=%v", got, err)
	}
	info, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o555 {
		t.Fatalf("dst perm = %#o, want 0555", info.Mode().Perm())
	}
}

func TestMoveFileCrossDevice_ReplacesSymlinkSubdirWithoutFollowingTarget(t *testing.T) {
	outside := t.TempDir()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "a.txt"), []byte("moved"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dest, "nested")); err != nil {
		t.Fatal(err)
	}

	moveViaCrossDeviceFallback(t, src, dest)

	if _, err := os.Lstat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("cross-device move followed destination subdir symlink: err=%v", err)
	}
	assertRealDir(t, filepath.Join(dest, "nested"))
	got, err := os.ReadFile(filepath.Join(dest, "nested", "a.txt"))
	if err != nil || string(got) != "moved" {
		t.Fatalf("dest/nested/a.txt = %q, err=%v", got, err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("source should be removed after move: err=%v", err)
	}
}

func TestCopyFile_DirectoryWithSetgidPermDir(t *testing.T) {
	origFile, origDir := PermFile, PermDir
	SetFsPermissions(0o644, 0o2770)
	t.Cleanup(func() {
		PermFile, PermDir = origFile, origDir
	})

	work := t.TempDir()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(work, "dst")
	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile with setgid PermDir: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "sub", "a.txt"))
	if err != nil || string(got) != "ok" {
		t.Fatalf("dst/sub/a.txt = %q, err=%v", got, err)
	}
}

func TestTempDirMode(t *testing.T) {
	cases := []struct {
		src  os.FileMode
		want os.FileMode
	}{
		{0o700, 0o700},
		{0o500, 0o700},
		{0o555, 0o755},
		{0o750, 0o750},
		{0o755, 0o755},
		{os.ModeSetgid | 0o770, 0o770},
	}
	for _, tc := range cases {
		if got := tempDirMode(tc.src); got != tc.want {
			t.Errorf("tempDirMode(%#o) = %#o, want %#o", tc.src, got, tc.want)
		}
	}
}

func TestCopyFile_Private0700DirRestrictedBeforeCopyingChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix directory permission bits are not enforced on Windows")
	}

	t.Run("ensureRealDir creates new 0700 dir without widening", func(t *testing.T) {
		work := t.TempDir()
		newDst := filepath.Join(work, "private-new")
		existed, origPerm, err := ensureRealDir(newDst, tempDirMode(0o700))
		if err != nil {
			t.Fatalf("ensureRealDir: %v", err)
		}
		if existed || origPerm != 0 {
			t.Fatalf("existed=%v origPerm=%#o, want false, 0", existed, origPerm)
		}
		info, err := os.Lstat(newDst)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("new private dir perm = %#o, want 0700", info.Mode().Perm())
		}
	})

	t.Run("ensureRealDir tightens existing 0755 dir before copying children", func(t *testing.T) {
		work := t.TempDir()
		dst := filepath.Join(work, "existing")
		if err := os.Mkdir(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			t.Fatal(err)
		}

		existed, origPerm, err := ensureRealDir(dst, tempDirMode(0o700))
		if err != nil {
			t.Fatalf("ensureRealDir: %v", err)
		}
		if !existed || origPerm != 0o755 {
			t.Fatalf("existed=%v origPerm=%#o, want true, 0755", existed, origPerm)
		}
		info, err := os.Lstat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("tightened dir perm = %#o, want 0700", info.Mode().Perm())
		}
	})

	t.Run("CopyFile 0700 source into existing 0755 dest stays 0700 on mid-copy failure", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		dst := filepath.Join(work, "dst")
		t.Cleanup(func() {
			_ = os.Chmod(src, 0o755)
			_ = os.Chmod(dst, 0o755)
		})

		if err := os.MkdirAll(filepath.Join(src, "zz-sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "00-secret.txt"), []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "zz-sub", "nested.txt"), []byte("nested"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(src, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		// Blocking regular file triggers ENOTDIR mid-copy after 00-secret.txt is copied.
		if err := os.WriteFile(filepath.Join(dst, "zz-sub"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := CopyFile(src, dst)
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("CopyFile error = %v, want ENOTDIR", err)
		}
		info, statErr := os.Lstat(dst)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("dst perm after mid-copy failure = %#o, want 0700", info.Mode().Perm())
		}
	})

	t.Run("CopyFile nested 0700 subdir into existing 0755 subdir stays 0700 on mid-copy failure", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		srcPriv := filepath.Join(src, "private")
		dst := filepath.Join(work, "dst")
		dstPriv := filepath.Join(dst, "private")
		t.Cleanup(func() {
			for _, p := range []string{src, srcPriv, dst, dstPriv} {
				_ = os.Chmod(p, 0o755)
			}
		})

		if err := os.MkdirAll(filepath.Join(srcPriv, "zz-leaf"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcPriv, "00-secret.txt"), []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcPriv, "zz-leaf", "a.txt"), []byte("a"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(srcPriv, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dstPriv, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dstPriv, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dstPriv, "zz-leaf"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := CopyFile(src, dst)
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("CopyFile error = %v, want ENOTDIR", err)
		}
		info, statErr := os.Lstat(dstPriv)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("dst/private perm after mid-copy failure = %#o, want 0700", info.Mode().Perm())
		}
	})

	t.Run("CopyDir 0700 source into existing 0755 dest stays 0700 on mid-copy failure", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		dst := filepath.Join(work, "dst")
		t.Cleanup(func() {
			_ = os.Chmod(src, 0o755)
			_ = os.Chmod(dst, 0o755)
		})

		if err := os.MkdirAll(filepath.Join(src, "zz-sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "00-secret.txt"), []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(src, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "zz-sub"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := CopyDir(src, dst); err == nil {
			t.Fatal("expected CopyDir error on blocking regular file")
		}
		info, statErr := os.Lstat(dst)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("CopyDir dst perm after failure = %#o, want 0700", info.Mode().Perm())
		}
	})
}

func TestCopyFile_RestoresReadOnly0555PermissionsOnMidCopyFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 0555 directory permissions are not enforced on Windows")
	}

	t.Run("root copyDirectory restores 0555 on ENOTDIR", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		dst := filepath.Join(work, "dst")
		t.Cleanup(func() {
			_ = os.Chmod(src, 0o755)
			_ = os.Chmod(dst, 0o755)
		})

		if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(src, 0o555); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "sub"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o555); err != nil {
			t.Fatal(err)
		}

		err := CopyFile(src, dst)
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("CopyFile error = %v, want ENOTDIR", err)
		}
		info, statErr := os.Lstat(dst)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o555 {
			t.Fatalf("dst perm after mid-copy failure = %#o, want 0555", info.Mode().Perm())
		}
	})

	t.Run("nested copySubdirectoryInRoot restores 0555 on ENOTDIR", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		srcSub := filepath.Join(src, "ro-sub")
		dst := filepath.Join(work, "dst")
		dstSub := filepath.Join(dst, "ro-sub")
		t.Cleanup(func() {
			for _, p := range []string{src, srcSub, dst, dstSub} {
				_ = os.Chmod(p, 0o755)
			}
		})

		if err := os.MkdirAll(filepath.Join(srcSub, "leaf"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcSub, "leaf", "a.txt"), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(srcSub, 0o555); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dstSub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dstSub, "leaf"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dstSub, 0o555); err != nil {
			t.Fatal(err)
		}

		err := CopyFile(src, dst)
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("CopyFile error = %v, want ENOTDIR", err)
		}
		info, statErr := os.Lstat(dstSub)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o555 {
			t.Fatalf("dst/ro-sub perm after mid-copy failure = %#o, want 0555", info.Mode().Perm())
		}
	})

	t.Run("CopyDir restores 0555 on mid-copy failure", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		dst := filepath.Join(work, "dst")
		t.Cleanup(func() {
			_ = os.Chmod(src, 0o755)
			_ = os.Chmod(dst, 0o755)
		})

		if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(src, 0o555); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "sub"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o555); err != nil {
			t.Fatal(err)
		}

		if err := CopyDir(src, dst); err == nil {
			t.Fatal("expected CopyDir error on blocking regular file")
		}
		info, statErr := os.Lstat(dst)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o555 {
			t.Fatalf("CopyDir dst perm after failure = %#o, want 0555", info.Mode().Perm())
		}
	})

	t.Run("existing 0555 dest with 0755 source restores 0555 on failure", func(t *testing.T) {
		work := t.TempDir()
		src := filepath.Join(work, "src")
		dst := filepath.Join(work, "dst")
		t.Cleanup(func() {
			_ = os.Chmod(dst, 0o755)
		})

		if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "sub"), []byte("blocker"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dst, 0o555); err != nil {
			t.Fatal(err)
		}

		err := CopyFile(src, dst)
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("CopyFile error = %v, want ENOTDIR", err)
		}
		info, statErr := os.Lstat(dst)
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o555 {
			t.Fatalf("dst perm after failure = %#o, want 0555", info.Mode().Perm())
		}
	})
}

func TestCopyFile_PreservesDirectorySymlinkChildAccess(t *testing.T) {
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "hello.txt"), []byte("from-outside-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	work := t.TempDir()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(filepath.Join(src, "z-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "z-subdir", "inside.txt"), []byte("from-inroot-dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(src, "ext-dir-link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires privileges on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink("z-subdir", filepath.Join(src, "a-inroot-dir-link")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(work, "dst")
	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	for _, tc := range []struct {
		linkName    string
		wantTarget  string
		childFile   string
		wantContent string
	}{
		{
			linkName:    "ext-dir-link",
			wantTarget:  outsideDir,
			childFile:   "hello.txt",
			wantContent: "from-outside-dir",
		},
		{
			linkName:    "a-inroot-dir-link",
			wantTarget:  "z-subdir",
			childFile:   "inside.txt",
			wantContent: "from-inroot-dir",
		},
	} {
		linkPath := filepath.Join(dst, tc.linkName)
		info, err := os.Lstat(linkPath)
		if err != nil {
			t.Fatalf("Lstat(%s): %v", tc.linkName, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s should remain a symlink", tc.linkName)
		}
		gotTarget, err := os.Readlink(linkPath)
		if err != nil {
			t.Fatalf("Readlink(%s): %v", tc.linkName, err)
		}
		if gotTarget != tc.wantTarget {
			t.Fatalf("Readlink(%s) = %q, want %q", tc.linkName, gotTarget, tc.wantTarget)
		}
		// Open a child file through the copied directory symlink (fails on Windows
		// if the symlink was mistakenly created as a file symlink).
		gotBody, err := os.ReadFile(filepath.Join(linkPath, tc.childFile))
		if err != nil {
			t.Fatalf("ReadFile(%s/%s): %v", tc.linkName, tc.childFile, err)
		}
		if string(gotBody) != tc.wantContent {
			t.Fatalf("ReadFile(%s/%s) = %q, want %q", tc.linkName, tc.childFile, gotBody, tc.wantContent)
		}
	}
}

func TestCopyFile_DirectoryReplacesChildFileSymlinksWithoutFollowingTarget(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep-victim"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(outside, "missing.txt")

	work := t.TempDir()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "existing.txt"), []byte("fresh-existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "dangling.txt"), []byte("fresh-dangling"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(work, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dest, "existing.txt")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires privileges on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink(missing, filepath.Join(dest, "dangling.txt")); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dest); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}

	if got, err := os.ReadFile(victim); err != nil || string(got) != "keep-victim" {
		t.Fatalf("victim file was modified: %q, err=%v", got, err)
	}
	if _, err := os.Lstat(missing); !os.IsNotExist(err) {
		t.Fatalf("dangling target should remain absent: err=%v", err)
	}

	for name, want := range map[string]string{
		"existing.txt": "fresh-existing",
		"dangling.txt": "fresh-dangling",
	} {
		p := filepath.Join(dest, name)
		info, err := os.Lstat(p)
		if err != nil {
			t.Fatalf("Lstat(%s): %v", name, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			t.Fatalf("%s should be a regular file replacing symlink, mode=%v", name, info.Mode())
		}
		got, err := os.ReadFile(p)
		if err != nil || string(got) != want {
			t.Fatalf("ReadFile(%s) = %q, want %q, err=%v", name, got, want, err)
		}
	}
}

func TestOpenRealDirRoot_Validation(t *testing.T) {
	t.Run("accepts real directory and trailing separator", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "real-dir")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		for _, candidate := range []string{dir, dir + string(os.PathSeparator)} {
			root, err := openRealDirRoot(candidate)
			if err != nil {
				t.Fatalf("openRealDirRoot(%q): %v", candidate, err)
			}
			if _, err := root.Stat("."); err != nil {
				_ = root.Close()
				t.Fatalf("root.Stat(.): %v", err)
			}
			if err := root.Close(); err != nil {
				t.Fatalf("root.Close(): %v", err)
			}
		}
	})

	t.Run("rejects symlink to directory", func(t *testing.T) {
		work := t.TempDir()
		target := filepath.Join(work, "target")
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(work, "link")
		if err := os.Symlink(target, link); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation requires privileges on Windows: %v", err)
			}
			t.Fatal(err)
		}

		for _, candidate := range []string{link, link + string(os.PathSeparator)} {
			root, err := openRealDirRoot(candidate)
			if err == nil {
				_ = root.Close()
				t.Fatalf("openRealDirRoot(%q) succeeded, want error", candidate)
			}
			if !errors.Is(err, syscall.ELOOP) {
				t.Fatalf("openRealDirRoot(%q) error = %v, want ELOOP", candidate, err)
			}
		}
	})

	t.Run("rejects regular file", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "regular.txt")
		if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}

		root, err := openRealDirRoot(filePath)
		if err == nil {
			_ = root.Close()
			t.Fatalf("openRealDirRoot(%q) succeeded for regular file", filePath)
		}
	})

	t.Run("rejects SameFile mismatch simulating concurrent swap", func(t *testing.T) {
		work := t.TempDir()
		dirA := filepath.Join(work, "dirA")
		dirB := filepath.Join(work, "dirB")
		if err := os.Mkdir(dirA, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dirB, 0o755); err != nil {
			t.Fatal(err)
		}

		// Simulate: OpenRoot followed a symlink to dirB, then dest was swapped back to dirA.
		rootB, err := os.OpenRoot(dirB)
		if err != nil {
			t.Fatal(err)
		}
		defer rootB.Close()

		err = verifyOpenedDirRoot(dirA, rootB)
		if !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("verifyOpenedDirRoot(dirA, rootB) = %v, want ELOOP", err)
		}

		// Also verify symlink at dest is rejected even when openedRoot points to its target.
		link := filepath.Join(work, "swap-link")
		if err := os.Symlink(dirB, link); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation requires privileges on Windows: %v", err)
			}
			t.Fatal(err)
		}
		err = verifyOpenedDirRoot(link, rootB)
		if !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("verifyOpenedDirRoot(link, rootB) = %v, want ELOOP", err)
		}
	})
}

func TestCopyFile_NestedReadOnly0555SubdirectoriesPreserveMetadata(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 0555 directory permissions are not enforced on Windows")
	}

	work := t.TempDir()
	src := filepath.Join(work, "src")
	srcL1 := filepath.Join(src, "level1")
	srcL2 := filepath.Join(srcL1, "level2")
	dst := filepath.Join(work, "dst")
	dstL1 := filepath.Join(dst, "level1")
	dstL2 := filepath.Join(dstL1, "level2")

	t.Cleanup(func() {
		for _, p := range []string{src, srcL1, srcL2, dst, dstL1, dstL2} {
			_ = os.Chmod(p, 0o755)
		}
	})

	if err := os.MkdirAll(srcL2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcL2, "leaf.txt"), []byte("deep-ro"), 0o644); err != nil {
		t.Fatal(err)
	}

	tRoot := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	tL1 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	tL2 := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)

	if err := os.Chtimes(srcL2, tL2, tL2); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(srcL1, tL1, tL1); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, tRoot, tRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcL2, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcL1, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}

	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile(nested 0555 dirs): %v", err)
	}

	if got, err := os.ReadFile(filepath.Join(dstL2, "leaf.txt")); err != nil || string(got) != "deep-ro" {
		t.Fatalf("leaf.txt = %q, err=%v", got, err)
	}

	for _, tc := range []struct {
		path      string
		wantPerm  os.FileMode
		wantMtime time.Time
	}{
		{dst, 0o555, tRoot},
		{dstL1, 0o555, tL1},
		{dstL2, 0o555, tL2},
	} {
		info, err := os.Lstat(tc.path)
		if err != nil {
			t.Fatalf("Lstat(%q): %v", tc.path, err)
		}
		if info.Mode().Perm() != tc.wantPerm {
			t.Fatalf("%q perm = %#o, want %#o", tc.path, info.Mode().Perm(), tc.wantPerm)
		}
		if !info.ModTime().Equal(tc.wantMtime) {
			t.Fatalf("%q mtime = %v, want %v", tc.path, info.ModTime(), tc.wantMtime)
		}
	}
}
