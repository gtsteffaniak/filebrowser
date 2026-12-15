package copymove

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// These sizing tests migrated from package web's measureMoveItem when the
// engine subsumed the WebDAV preflight measurement (PR-3b). The sizer's
// contract — exact logical bytes, per-file indexed bytes, bounded walk — is
// unchanged.

func TestMeasureItem_LogicalAndIndexedSizesDiffer(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d", i)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	logical, indexed, err := measureItem(dir, true, false, maxMeasureEntries)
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
	logical, indexed, err = measureItem(dir, true, true, maxMeasureEntries)
	if err != nil || logical != 100 || indexed != 100 {
		t.Fatalf("logical-size index: logical=%d indexed=%d err=%v", logical, indexed, err)
	}
}

// Round 2 (#7): in disk-usage mode an empty directory charges the index's
// 4096-byte minimum (mirrors the rollup); in logical mode it is zero.
func TestMeasureItem_EmptyDirectoryIsZero(t *testing.T) {
	logical, indexed, err := measureItem(t.TempDir(), true, true, maxMeasureEntries)
	if err != nil || logical != 0 || indexed != 0 {
		t.Fatalf("empty dir (logical mode): logical=%d indexed=%d err=%v", logical, indexed, err)
	}
	logical, indexed, err = measureItem(t.TempDir(), true, false, maxMeasureEntries)
	if err != nil || logical != 0 || indexed != indexDirMinBytes {
		t.Fatalf("empty dir (disk mode): logical=%d indexed=%d err=%v want indexed=%d (index directory minimum)", logical, indexed, err, indexDirMinBytes)
	}
}

// Unix charges allocated blocks, not logical length, so a sparse file costs less than its length.
func TestMeasureItem_SparseFileChargedByAllocation(t *testing.T) {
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
	logical, indexed, err := measureItem(file, false, false, maxMeasureEntries)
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

// lowerMeasureBound shrinks maxMeasureEntries for one test so the bound can be crossed
// without creating over 100000 files (which exceeds the 45s package timeout under -race).
func lowerMeasureBound(t *testing.T, bound int) {
	t.Helper()
	old := maxMeasureEntries
	maxMeasureEntries = bound
	t.Cleanup(func() { maxMeasureEntries = old })
}

func TestMeasureItem_ExceedsEntryBoundFails(t *testing.T) {
	lowerMeasureBound(t, 50)
	dir := t.TempDir()
	for i := 0; i < maxMeasureEntries+1; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%06d", i)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := measureItem(dir, true, false, maxMeasureEntries); err == nil {
		t.Fatal("expected error when directory exceeds maxMeasureEntries")
	}
}
