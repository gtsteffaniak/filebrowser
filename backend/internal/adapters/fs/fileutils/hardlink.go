package fileutils

import (
	"errors"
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
func HardlinkFile(source, dest string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return copySymlink(source, dest)
	}
	if info.IsDir() {
		return hardlinkDirectory(source, dest)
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
	if err = os.MkdirAll(dest, EffectiveDirPerm()); err != nil {
		return err
	}
	if err = preserveFileMode(dest, srcInfo.Mode()); err != nil {
		logger.Debugf("Could not set directory permissions for %s: %v", dest, err)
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
	return os.Chtimes(dest, srcInfo.ModTime(), srcInfo.ModTime())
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
