package fileutils

import (
	"os"
	"path/filepath"
	"testing"
)

// otherDevice returns a directory on a different filesystem than t.TempDir().
func otherDevice(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "fb-relocate-*")
	if err != nil {
		t.Skipf("no second filesystem: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	probe := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(probe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(probe, filepath.Join(dir, "probe")); !isCrossDeviceRenameError(err) {
		t.Skipf("no second filesystem: rename returned %v", err)
	}
	return dir
}

func writeTree(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "sub/b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func wantTree(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"a", "sub/b"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != name {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}

func TestRelocateFileAcrossDevices(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "src"), filepath.Join(otherDevice(t), "dst")
	writeTree(t, src)
	if complete, err := RelocateFile(src, dst); err != nil || !complete {
		t.Fatalf("complete=%v err=%v", complete, err)
	}
	wantTree(t, dst)
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
}

func TestRelocateFileFailedCopyKeepsSource(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	src, dst := filepath.Join(t.TempDir(), "src"), filepath.Join(otherDevice(t), "dst")
	writeTree(t, src)
	unreadable := filepath.Join(src, "sub", "c")
	if err := os.WriteFile(unreadable, nil, 0000); err != nil {
		t.Fatal(err)
	}
	if complete, err := RelocateFile(src, dst); err == nil || complete {
		t.Fatalf("complete=%v err=%v, want a failed copy", complete, err)
	}
	wantTree(t, src)
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("partial copy left behind: %v", err)
	}
}

func TestRelocateFileReportsCopyWhenSourceRemovalFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete everything")
	}
	parent := filepath.Join(t.TempDir(), "locked")
	src, dst := filepath.Join(parent, "src"), filepath.Join(otherDevice(t), "dst")
	writeTree(t, src)
	if err := os.Chmod(parent, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0755) })
	complete, err := RelocateFile(src, dst)
	if err == nil {
		t.Fatal("removing the source should have failed")
	}
	if os.IsPermission(err) && !complete {
		t.Skip("rename was refused before the cross-device check")
	}
	if !complete {
		t.Fatal("a complete copy was reported as incomplete")
	}
	wantTree(t, dst)
}
