package copymove

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// maxMeasureEntries bounds filesystem walks used to size an item at
// admission. It is a variable so tests can lower it instead of creating
// more than 100000 files.
var maxMeasureEntries = 100000

// maxFinalizeMeasureEntries bounds the post-execution destination
// re-measure in Finalize. It is deliberately higher than the admission
// bound: a copy can merge two individually admissible trees into a
// destination larger than either leg, and Finalize must still be able to
// settle it rather than retaining the reservation forever. Trees above
// even this bound retain the reservation until restart/prune — accepted
// residual, documented at the Finalize commit site; there is no
// background reconciler and no re-walk loop.
var maxFinalizeMeasureEntries = 10 * maxMeasureEntries

// indexDirMinBytes mirrors the indexer's per-directory minimum indexed
// size in disk-usage mode (processDirectoryItem applies a 4096-byte floor
// to every directory's recursive indexed size in pkg/indexing).
const indexDirMinBytes = 4096

// measureItem returns the logical and indexed size of a file or directory
// tree, failing closed when the walk errors or exceeds limit entries
// (files and directories both count). Logical is the byte sum of files.
// Indexed mirrors what the index will charge: files via
// indexing.FileDiskUsage, and each directory contributes the sum of its
// children's indexed sizes with a 4096-byte minimum when the destination
// index uses allocated (non-logical) sizing — an empty directory tree
// therefore measures non-zero in disk mode, matching the rollup quota
// reads. Filesystem failures are normalized to quota errors so absolute
// paths never leak into handler messages (public shares surface admission
// errors verbatim — fix 9).
//
// useLogicalSize is the DESTINATION index's policy at admission: the
// reserved indexed bytes must be sized the way the destination index will
// account them, not by the source index's policy (fix 2).
func measureItem(realPath string, isDir, useLogicalSize bool, limit int) (logical int64, indexed int64, err error) {
	if !isDir {
		st, statErr := os.Stat(realPath)
		if statErr != nil {
			return 0, 0, quota.UsageUnknownError("file size unavailable for quota check")
		}
		return st.Size(), indexing.FileDiskUsage(st, realPath, useLogicalSize), nil
	}

	entries := 0
	type dirFrame struct {
		path    string
		entries []os.DirEntry
		child   int // next entry to process
		indexed int64
	}
	stack := []*dirFrame{{path: realPath}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		if top.entries == nil {
			ents, readErr := os.ReadDir(top.path)
			if readErr != nil {
				return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
			}
			top.entries = ents
		}
		if top.child >= len(top.entries) {
			// Directory complete: apply the index's minimum, fold into parent.
			size := top.indexed
			if !useLogicalSize && size < indexDirMinBytes {
				size = indexDirMinBytes
			}
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				stack[len(stack)-1].indexed += size
			} else {
				indexed = size
			}
			continue
		}
		entry := top.entries[top.child]
		top.child++
		entries++
		if entries > limit {
			return 0, 0, quota.UsageUnknownError("directory too large to measure for quota check")
		}
		entryPath := top.path + string(os.PathSeparator) + entry.Name()
		if entry.IsDir() {
			stack = append(stack, &dirFrame{path: entryPath})
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
		}
		logical += info.Size()
		top.indexed += indexing.FileDiskUsage(info, entryPath, useLogicalSize)
	}
	return logical, indexed, nil
}

// measureItemFollow is measureItem for executors that copy THROUGH symlinks
// (Request.FollowSourceSymlinks): nested symlink entries contribute their
// referent's bytes, matching what the executor will write and what
// Finalize's re-measure of the destination will find. Mirrors the
// engine's symlink policy on the read side: a symlink is followed only when
// its referent (fully resolved) stays inside scopeRoot; broken or escaping
// links fail admission closed (quota.UsageUnknownError), matching top-level
// COPY source resolution. Cycles (a symlink pointing to an active ancestor
// directory) stop descent and contribute zero; sibling diamond symlinks to
// the same legitimate in-scope directory are both counted because COPY
// materializes each branch. The root itself is not followed here — callers
// resolve it for mutation — and the destination credit measure never
// follows: the destination tree is removed as entries, so following there
// would over-credit referent bytes.
//
// Cycle detection tracks canonical resolved directory paths on the active
// ancestor stack (portable across Linux, macOS, and Windows — no
// syscall.Stat_t).
func measureItemFollow(realPath string, useLogicalSize bool, limit int, scopeRoot string) (logical int64, indexed int64, err error) {
	boundRoot := filepath.Clean(scopeRoot)
	if evalBound, evalErr := filepath.EvalSymlinks(boundRoot); evalErr == nil {
		boundRoot = filepath.Clean(evalBound)
	}
	rootCanon := filepath.Clean(realPath)
	if evalRoot, evalErr := filepath.EvalSymlinks(rootCanon); evalErr == nil {
		rootCanon = filepath.Clean(evalRoot)
	}

	entries := 0
	type dirFrame struct {
		path     string
		canonKey string
		entries  []os.DirEntry
		child    int
		indexed  int64
	}
	active := map[string]bool{rootCanon: true}
	stack := []*dirFrame{{path: realPath, canonKey: rootCanon}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		if top.entries == nil {
			ents, readErr := os.ReadDir(top.path)
			if readErr != nil {
				return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
			}
			top.entries = ents
		}
		if top.child >= len(top.entries) {
			size := top.indexed
			if !useLogicalSize && size < indexDirMinBytes {
				size = indexDirMinBytes
			}
			delete(active, top.canonKey)
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				stack[len(stack)-1].indexed += size
			} else {
				indexed = size
			}
			continue
		}
		entry := top.entries[top.child]
		top.child++
		entries++
		if entries > limit {
			return 0, 0, quota.UsageUnknownError("directory too large to measure for quota check")
		}
		entryPath := top.path + string(os.PathSeparator) + entry.Name()
		if entry.Type()&os.ModeSymlink != 0 {
			resolved, resolveErr := filepath.EvalSymlinks(entryPath)
			if resolveErr != nil {
				return 0, 0, quota.UsageUnknownError("symlink target unavailable for quota check")
			}
			resolved = filepath.Clean(resolved)
			if !withinRoot(resolved, boundRoot) {
				return 0, 0, quota.UsageUnknownError("symlink target outside allowed scope for quota check")
			}
			st, statErr := os.Stat(resolved)
			if statErr != nil {
				return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
			}
			if !st.IsDir() {
				logical += st.Size()
				top.indexed += indexing.FileDiskUsage(st, resolved, useLogicalSize)
				continue
			}
			if active[resolved] {
				// Cycle back to an active ancestor: stop descent, contribute 0.
				continue
			}
			active[resolved] = true
			stack = append(stack, &dirFrame{path: resolved, canonKey: resolved})
			continue
		}
		if entry.IsDir() {
			canon := filepath.Clean(entryPath)
			if evalDir, evalErr := filepath.EvalSymlinks(entryPath); evalErr == nil {
				canon = filepath.Clean(evalDir)
			}
			active[canon] = true
			stack = append(stack, &dirFrame{path: entryPath, canonKey: canon})
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return 0, 0, quota.UsageUnknownError("directory size unavailable for quota check")
		}
		logical += info.Size()
		top.indexed += indexing.FileDiskUsage(info, entryPath, useLogicalSize)
	}
	return logical, indexed, nil
}

// withinRoot reports whether resolved (already symlink-evaluated and cleaned)
// sits at or under root. Both are absolute real paths, so a separator-bounded
// prefix check suffices; root itself is inside.
func withinRoot(resolved, root string) bool {
	resolved = filepath.Clean(resolved)
	root = filepath.Clean(root)
	if resolved == root {
		return true
	}
	if root == string(os.PathSeparator) {
		return strings.HasPrefix(resolved, root)
	}
	return strings.HasPrefix(resolved, root+string(os.PathSeparator))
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
// credits the INDEXED class, whose units it shares. exact reports whether
// the returned pair is a true measure of the destination tree: false for
// the bound-exceeded fallback and for a symlink leaf (the rollup stands in
// for logical bytes there). ReconcileFailed relies on it (C2).
func measureDestinationCredit(req *Request) (logical int64, indexed int64, exact bool) {
	st, err := os.Lstat(req.ToRealPath)
	if err != nil {
		return 0, 0, true
	}
	rollup := quota.OverwriteBytesAtPath(req.ToSourceName, req.ToIndexPath, req.IsSrcDir)
	if st.Mode()&os.ModeSymlink != 0 {
		return rollup, rollup, false
	}
	l, i, mErr := measureItem(req.ToRealPath, st.IsDir(), useLogicalSizeFor(req.ToSourceName), maxMeasureEntries)
	if mErr != nil {
		return 0, rollup, false
	}
	return l, i, true
}
