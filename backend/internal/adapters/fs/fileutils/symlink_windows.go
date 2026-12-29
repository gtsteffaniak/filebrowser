//go:build windows

package fileutils

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	symbolicLinkFlagAllowUnprivilegedCreate uint32 = 0x2
	volumeNameDOS                           uint32 = 0x0
)

// createSymlinkInRoot creates a symlink entry named name inside destRoot.
// On Windows, (*os.Root).Symlink creates a file symlink whenever linkTarget cannot
// be resolved to an existing directory inside destRoot (such as absolute targets,
// relative targets outside destRoot, or in-root directories not yet copied).
// When the source entry is a directory symlink (or resolves to a directory),
// resolve destRoot's open handle to its canonical final path and invoke
// CreateSymbolicLinkW with SYMBOLIC_LINK_FLAG_DIRECTORY so directory-link type
// is preserved without following destination path symlinks.
func createSymlinkInRoot(destRoot *os.Root, name, linkTarget, srcEntryPath string) error {
	if !isWindowsDirSymlink(srcEntryPath) {
		return destRoot.Symlink(linkTarget, name)
	}
	if linkTarget == "" {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: syscall.EINVAL}
	}
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, `/\:`) {
		return &os.PathError{Op: "symlink", Path: name, Err: os.ErrInvalid}
	}

	dirFile, err := destRoot.Open(".")
	if err != nil {
		return err
	}
	defer dirFile.Close()

	finalDir, err := finalPathByHandle(windows.Handle(dirFile.Fd()))
	if err != nil {
		return err
	}

	linkPath := strings.TrimSuffix(finalDir, `\`) + `\` + name
	linkPtr, err := syscall.UTF16PtrFromString(linkPath)
	if err != nil {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: err}
	}

	target := filepath.FromSlash(linkTarget)
	targetPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: err}
	}

	flags := uint32(windows.SYMBOLIC_LINK_FLAG_DIRECTORY | symbolicLinkFlagAllowUnprivilegedCreate)
	if err = windows.CreateSymbolicLink(linkPtr, targetPtr, flags); err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			// Retry without the unprivileged create flag on Windows versions prior to 10 (1703).
			flags &^= symbolicLinkFlagAllowUnprivilegedCreate
			err = windows.CreateSymbolicLink(linkPtr, targetPtr, flags)
		}
		if err != nil {
			return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: err}
		}
	}
	return nil
}

func isWindowsDirSymlink(srcEntryPath string) bool {
	if info, err := os.Lstat(srcEntryPath); err == nil {
		if attr, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
			if attr.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
				return true
			}
		}
	}
	if st, err := os.Stat(srcEntryPath); err == nil && st.IsDir() {
		return true
	}
	return false
}

func finalPathByHandle(h windows.Handle) (string, error) {
	buf := make([]uint16, 128)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), volumeNameDOS)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", os.ErrInvalid
		}
		if n < uint32(len(buf)) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n)
	}
}
