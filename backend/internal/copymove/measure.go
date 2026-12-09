package copymove

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// maxMeasureEntries bounds filesystem walks used to size an item. It is a
// variable so tests can lower it instead of creating more than 100000 files.
var maxMeasureEntries = 100000

// measureItem returns the logical and indexed size of a file or directory
// tree. Logical is the byte sum. Indexed is what the index charges per file
// (indexing.FileDiskUsage: allocated blocks on Unix, or 4 KiB rounding on
// Windows, or logical length when the index uses logical size). Empty
// directories measure as zero. It fails closed when the walk errors or
// exceeds maxMeasureEntries. Filesystem failures are normalized to quota
// errors so absolute paths never leak into handler messages (public shares
// surface admission errors verbatim — fix 9).
//
// useLogicalSize is the DESTINATION index's policy at admission: the
// reserved indexed bytes must be sized the way the destination index will
// account them, not by the source index's policy (fix 2).
func measureItem(realPath string, isDir, useLogicalSize bool) (logical int64, indexed int64, err error) {
	if !isDir {
		st, statErr := os.Stat(realPath)
		if statErr != nil {
			return 0, 0, quota.UsageUnknownError("file size unavailable for quota check")
		}
		return st.Size(), indexing.FileDiskUsage(st, realPath, useLogicalSize), nil
	}
	entries := 0
	err = filepath.WalkDir(realPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		entries++
		if entries > maxMeasureEntries {
			return quota.UsageUnknownError("directory too large to measure for quota check")
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		logical += info.Size()
		indexed += indexing.FileDiskUsage(info, p, useLogicalSize)
		return nil
	})
	if err != nil {
		if _, ok := quota.AsError(err); ok {
			return 0, 0, err
		}
		return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
	}
	return logical, indexed, nil
}

// measureDestinationCredit returns the per-meter replacement credit for the
// destination an overwrite will replace: logical bytes for accounted meters,
// indexed bytes for index meters. An absent destination credits zero. A
// symlink leaf credits the index rollup value for both classes — removal
// frees the link entry, not the target's bytes, and the index is what
// accounted the entry.
//
// Measurement failure returns ZERO logical credit (fix 6): the index
// rollup is block-rounded allocated bytes and must never stand in for
// logical bytes on an accounted meter — that granted unearned credit when
// the destination tree exceeded the measure bound. The rollup still
// credits the INDEXED class, whose units it shares.
func measureDestinationCredit(req *Request) (logical int64, indexed int64) {
	st, err := os.Lstat(req.ToRealPath)
	if err != nil {
		return 0, 0
	}
	rollup := quota.OverwriteBytesAtPath(req.ToSourceName, req.ToIndexPath, req.IsSrcDir)
	if st.Mode()&os.ModeSymlink != 0 {
		return rollup, rollup
	}
	l, i, mErr := measureItem(req.ToRealPath, st.IsDir(), useLogicalSizeFor(req.ToSourceName))
	if mErr != nil {
		return 0, rollup
	}
	return l, i
}
