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
func CopyDir(source, dest string) error {
	// Get properties of source.
	srcinfo, err := os.Stat(source)
	if err != nil {
		return err
	}

	// Create the destination directory without following symlinks and keep it
	// owner-writable while copying children.
	if err = ensureRealDir(dest); err != nil {
		return err
	}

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
			err = CopyDir(fsource, fdest)
			if err != nil {
				errs = append(errs, err)
			}
		} else {
			// Perform the file copy.
			err = CopyFile(fsource, fdest)
			if err != nil {
				errs = append(errs, err)
			}
		}
	}
	// Preserve directory mod times before applying final (possibly read-only) permissions.
	if chtimesErr := os.Chtimes(dest, srcinfo.ModTime(), srcinfo.ModTime()); chtimesErr != nil {
		errs = append(errs, chtimesErr)
	}
	if chmodErr := preserveFileMode(dest, srcinfo.Mode()); chmodErr != nil {
		logger.Debugf("Could not set directory permissions for %s: %v", dest, chmodErr)
	}

	var errString string
	for _, err := range errs {
		errString += err.Error() + "\n"
	}

	if errString != "" {
		return errors.New(errString)
	}

	return nil
}
