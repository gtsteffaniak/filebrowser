package state

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestCopyMovePathSizes_WalkWhenNoRollup(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "folder")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	CopyMoveDirectoryWalksForTest.Store(0)
	logical, indexed, ok := CopyMovePathSizes("no-such-source", "/folder", root, true)
	if !ok || logical != 5 || indexed != 5 {
		t.Fatalf("sizes ok=%v logical=%d indexed=%d", ok, logical, indexed)
	}
	if CopyMoveDirectoryWalksForTest.Load() != 1 {
		t.Fatalf("directory walk count=%d want 1", CopyMoveDirectoryWalksForTest.Load())
	}
}

func BenchmarkCopyMovePathSizes_LargeTree(b *testing.B) {
	dir := b.TempDir()
	root := filepath.Join(dir, "big")
	if err := os.MkdirAll(root, 0755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 2000; i++ {
		name := filepath.Join(root, "f"+strconv.Itoa(i)+".bin")
		if err := os.WriteFile(name, []byte("x"), 0644); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = CopyMovePathSizes("noidx", "/big", root, true)
	}
}