package web

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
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
	// The index charges each file by its own rule (allocated blocks on Unix, 4 KiB rounding on
	// Windows), so the expectation is the per-file sum rather than a fixed block size.
	var wantIndexed int64
	for i := 0; i < 100; i++ {
		fi, statErr := os.Stat(filepath.Join(dir, fmt.Sprintf("f%03d", i)))
		if statErr != nil {
			t.Fatal(statErr)
		}
		wantIndexed += indexing.FileDiskUsage(fi, filepath.Join(dir, fmt.Sprintf("f%03d", i)), false)
	}
	if indexed != wantIndexed {
		t.Fatalf("indexed=%d want %d", indexed, wantIndexed)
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

// lowerMoveMeasureBound shrinks maxMoveMeasureEntries for one test so the bound can be crossed
// without creating over 100000 files (which exceeds the 45s package timeout under -race).
func lowerMoveMeasureBound(t *testing.T, bound int) {
	t.Helper()
	old := maxMoveMeasureEntries
	maxMoveMeasureEntries = bound
	t.Cleanup(func() { maxMoveMeasureEntries = old })
}

func TestMeasureMoveItem_ExceedsEntryBoundFails(t *testing.T) {
	lowerMoveMeasureBound(t, 50)
	dir := t.TempDir()
	for i := 0; i < maxMoveMeasureEntries+1; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%06d", i)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := measureMoveItem(dir, true, false); err == nil {
		t.Fatal("expected error when directory exceeds maxMoveMeasureEntries")
	}
}
