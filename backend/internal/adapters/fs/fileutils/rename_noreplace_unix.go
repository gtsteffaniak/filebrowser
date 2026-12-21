//go:build !windows

package fileutils

import "os"

// reserveAndRename is renameNoReplace for systems without a native way to do it. It claims
// dst with an empty file first, so of several callers only one can succeed.
func reserveAndRename(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	// os.Rename already refuses to replace a directory, and a directory cannot replace a file.
	if info.IsDir() {
		return os.Rename(src, dst)
	}
	claim, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_ = claim.Close()
	if err := os.Rename(src, dst); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}
