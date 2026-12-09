package web

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMeasureMoveItem_LogicalAndIndexedSizesDiffer(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d", i)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	logical, indexed, err := measureMoveItem(dir, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if logical != 100 {
		t.Fatalf("logical=%d want 100", logical)
	}
	// Disk-size indexing rounds each one-byte file up to a 4 KiB block.
	if indexed != 100*4096 {
		t.Fatalf("indexed=%d want %d", indexed, 100*4096)
	}
	logical, indexed, err = measureMoveItem(dir, true, true)
	if err != nil || logical != 100 || indexed != 100 {
		t.Fatalf("logical-size index: logical=%d indexed=%d err=%v", logical, indexed, err)
	}
}

func TestMeasureMoveItem_EmptyDirectoryIsZero(t *testing.T) {
	logical, indexed, err := measureMoveItem(t.TempDir(), true, false)
	if err != nil || logical != 0 || indexed != 0 {
		t.Fatalf("empty dir: logical=%d indexed=%d err=%v", logical, indexed, err)
	}
}

// Unix charges allocated blocks, not logical length, so a sparse file costs less than its length.
func TestMeasureMoveItem_SparseFileChargedByAllocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("allocation-based sizing is Unix-specific")
	}
	file := filepath.Join(t.TempDir(), "sparse.bin")
	const length = 1 << 20
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if truncErr := f.Truncate(length); truncErr != nil {
		t.Fatal(truncErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	logical, indexed, err := measureMoveItem(file, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if logical != length {
		t.Fatalf("logical=%d want %d", logical, length)
	}
	if indexed >= logical {
		t.Skipf("filesystem allocates sparse files fully (indexed=%d); nothing to distinguish", indexed)
	}
}
