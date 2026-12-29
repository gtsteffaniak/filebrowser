package fileutils

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/gtsteffaniak/go-logger/logger"
)

// CopyDir copies a directory from source to dest and all
// of its sub-directories. It doesn't stop if it finds an error
// during the copy. Returns an error if any.
func CopyDir(source, dest string) (err error) {
	// Get properties of source.
	srcinfo, err := os.Stat(source)
	if err != nil {
		return err
	}
	srcPerm := srcinfo.Mode().Perm()

	// Create the destination directory without following symlinks and keep it
	// owner-writable while copying children, without exceeding the source mode.
	existed, origPerm, err := ensureRealDir(dest, tempDirMode(srcinfo.Mode()))
	if err != nil {
		return err
	}
	defer func() {
		targetPerm := finalDirPerm(srcPerm, existed, origPerm, err)
		if info, lstatErr := os.Lstat(dest); lstatErr == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir() {
			if chmodErr := preserveFileMode(dest, targetPerm); chmodErr != nil {
				logger.Debugf("Could not set directory permissions for %s: %v", dest, chmodErr)
			}
		}
	}()

	dir, err := os.Open(source)
	if err != nil {
		return err
	}
	defer dir.Close()

	obs, err := dir.Readdir(-1)
	if err != nil {
		return err
	}

	var errs []error

	for _, obj := range obs {
		fsource := filepath.Join(source, obj.Name())
		fdest := filepath.Join(dest, obj.Name())

		if obj.IsDir() {
			// Create sub-directories, recursively.
			if subErr := CopyDir(fsource, fdest); subErr != nil {
				errs = append(errs, subErr)
			}
		} else {
			// Perform the file copy.
			if fileErr := CopyFile(fsource, fdest); fileErr != nil {
				errs = append(errs, fileErr)
			}
		}
	}
	// Preserve directory mod times before the deferred chmod applies final permissions.
	if chtimesErr := os.Chtimes(dest, srcinfo.ModTime(), srcinfo.ModTime()); chtimesErr != nil {
		errs = append(errs, chtimesErr)
	}

	var errString string
	for _, e := range errs {
		errString += e.Error() + "\n"
	}

	if errString != "" {
		return errors.New(errString)
	}

	return nil
}
