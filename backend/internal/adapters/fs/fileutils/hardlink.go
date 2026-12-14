package fileutils

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gtsteffaniak/go-logger/logger"
)

// ErrHardlinkCrossDevice is returned when the source and destination are on
// different filesystems, where hard links cannot exist.
var ErrHardlinkCrossDevice = errors.New("hard links require the source and destination to be on the same filesystem")

// HardlinkFile creates a hard link at dest pointing at source's data.
//
// Directories cannot be hard linked, so a directory is recreated at dest and
// every file inside it is hard linked (like `cp -al`). Symlinks are recreated
// as symlinks with the same target. An existing file at dest is replaced.
//
// If linking a directory fails part way and dest did not exist beforehand, the
// partial tree is removed. When merging into an existing directory the entries
// already linked are kept, since they cannot be told apart from what was there.
func HardlinkFile(source, dest string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return copySymlink(source, dest)
	}
	if info.IsDir() {
		_, statErr := os.Lstat(dest)
		created := os.IsNotExist(statErr)
		if err = hardlinkDirectory(source, dest); err != nil && created {
			// Remove the partial tree so a failed request leaves nothing behind.
			// RemoveAll does not follow symlinks, and everything under dest was
			// created by this call.
			if rmErr := removePartialTree(dest); rmErr != nil {
				logger.Warningf("Could not remove partial hardlink tree %s: %v", dest, rmErr)
			}
		}
		return err
	}
	if err = os.MkdirAll(filepath.Dir(dest), EffectiveDirPerm()); err != nil {
		return err
	}
	return linkReplacing(source, dest)
}

func hardlinkDirectory(source, dest string) error {
	srcInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if err = ensureRealDirectory(dest); err != nil {
		return err
	}

	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(source, entry.Name())
		destPath := filepath.Join(dest, entry.Name())
		switch {
		case entry.Type()&os.ModeSymlink != 0:
			err = copySymlink(srcPath, destPath)
		case entry.IsDir():
			err = hardlinkDirectory(srcPath, destPath)
		default:
			err = linkReplacing(srcPath, destPath)
		}
		if err != nil {
			return err
		}
	}
	// Apply the source's mode only once the directory is populated, so a
	// read-only source directory does not block creating its own children.
	if err = preserveFileMode(dest, srcInfo.Mode()); err != nil {
		logger.Debugf("Could not set directory permissions for %s: %v", dest, err)
	}
	return os.Chtimes(dest, srcInfo.ModTime(), srcInfo.ModTime())
}

// removePartialTree deletes a tree created by a failed hardlinkDirectory call.
// Subdirectories that finished linking carry their source's mode, which may be
// read-only, so owner access is restored on every directory first. WalkDir
// reports entries by Lstat, so symlinks are never followed or chmodded.
func removePartialTree(root string) error {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if info, infoErr := d.Info(); infoErr == nil {
				_ = os.Chmod(path, info.Mode().Perm()|0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(root)
}

// ensureRealDirectory makes dest an ordinary directory. An existing symlink at
// dest is removed (its target is left untouched) instead of being followed, so
// recursion cannot write outside the destination tree through a link.
func ensureRealDirectory(dest string) error {
	info, err := os.Lstat(dest)
	switch {
	case err == nil && info.Mode()&os.ModeSymlink != 0:
		if err = os.Remove(dest); err != nil {
			return err
		}
	case err == nil && info.IsDir():
		return nil
	case err == nil:
		return fmt.Errorf("cannot create directory %s: a file is in the way", dest)
	case !os.IsNotExist(err):
		return err
	}
	if err = os.MkdirAll(filepath.Dir(dest), EffectiveDirPerm()); err != nil {
		return err
	}
	return os.Mkdir(dest, EffectiveDirPerm())
}

// linkReplacing hard links source at dest. When dest already exists, the link is
// made under a temporary name beside it and renamed over dest, so dest is never
// missing and a symlink at dest is replaced rather than followed.
func linkReplacing(source, dest string) error {
	err := os.Link(source, dest)
	if err == nil {
		return nil
	}
	if isCrossDeviceRenameError(err) {
		return ErrHardlinkCrossDevice
	}
	if !errors.Is(err, os.ErrExist) {
		return err
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(dest), ".fb-hardlink-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpPath := filepath.Join(tmpDir, "link")
	if err = os.Link(source, tmpPath); err != nil {
		if isCrossDeviceRenameError(err) {
			return ErrHardlinkCrossDevice
		}
		return err
	}
	return os.Rename(tmpPath, dest)
}
