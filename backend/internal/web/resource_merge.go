package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

var errMergeDestinationDenied = errors.New("access denied to destination path")

// inspectDirectoryMerge checks the paths that the merge will touch before any
// writes, including descendants when a missing subtree is moved in one step.
// Only existing regular files that will be replaced can earn quota credit.
func inspectDirectoryMerge(ctx context.Context, src, dst, dstIndex string, canWrite func(string, string, bool) bool, indexedBytes func(string) int64) (int64, error) {
	var credit int64
	err := filepath.WalkDir(src, func(srcPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, srcPath)
		if err != nil {
			return err
		}
		// The handler already checks the destination root.
		destPath := filepath.Join(dst, rel)
		indexPath := path.Join(dstIndex, filepath.ToSlash(rel))
		if rel != "." && !canWrite(indexPath, destPath, entry.IsDir()) {
			return errMergeDestinationDenied
		}

		// Match MoveFileMerge's Lstat behavior: never traverse a destination
		// symlink as a directory. Parents are checked before their children.
		dest, err := os.Lstat(destPath)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() != dest.IsDir() {
			return fmt.Errorf("cannot merge %q into %q: source and destination have different types", srcPath, destPath)
		}
		if dest.Mode().IsRegular() {
			// Don't credit more than either the existing indexed usage or
			// the live file size. Symlinks and unindexed files earn no credit.
			indexed := indexedBytes(indexPath)
			if indexed > 0 {
				if size := dest.Size(); size < indexed {
					indexed = size
				}
				credit += indexed
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return credit, nil
}
