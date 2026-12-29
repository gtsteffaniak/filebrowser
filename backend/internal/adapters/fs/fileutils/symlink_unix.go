//go:build !windows

package fileutils

import "os"

func createSymlinkInRoot(destRoot *os.Root, name, linkTarget, _ string) error {
	return destRoot.Symlink(linkTarget, name)
}
