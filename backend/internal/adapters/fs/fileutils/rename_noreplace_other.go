//go:build !linux && !windows

package fileutils

// renameNoReplace renames src to dst, failing with os.ErrExist if dst exists.
func renameNoReplace(src, dst string) error {
	return reserveAndRename(src, dst)
}
