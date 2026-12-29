//go:build windows

package fileutils

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createSymlinkInRoot creates a symlink entry named name directly relative to
// destRoot's open directory handle using NT native handle-relative APIs
// (NtCreateFile + FSCTL_SET_REPARSE_POINT). This avoids path re-resolution
// through potentially replaceable parent directories and preserves Windows
// directory vs. file symlink type even when linkTarget points outside destRoot
// or to a directory that does not exist yet.
func createSymlinkInRoot(destRoot *os.Root, name, linkTarget, srcEntryPath string) error {
	if linkTarget == "" {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: syscall.EINVAL}
	}
	if err := validateWindowsSymlinkName(name); err != nil || !filepath.IsLocal(name) {
		return &os.PathError{Op: "symlink", Path: name, Err: os.ErrInvalid}
	}

	target := filepath.FromSlash(linkTarget)
	// Match CreateSymbolicLinkW and (*os.Root).Symlink: convert volume-relative
	// targets (such as C:foo) into absolute paths.
	if filepath.VolumeName(target) != "" && !filepath.IsAbs(target) {
		if full, err := syscall.FullPath(target); err == nil {
			target = full
		}
	}

	reparseBuf, err := buildWindowsSymlinkReparseBuffer(target)
	if err != nil {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: err}
	}

	dirFile, err := destRoot.Open(".")
	if err != nil {
		return err
	}
	defer dirFile.Close()

	isDir := isWindowsDirSymlink(srcEntryPath)
	err = withWindowsPrivilege("SeCreateSymbolicLinkPrivilege", func() error {
		return createSymlinkAtHandle(windows.Handle(dirFile.Fd()), name, reparseBuf, isDir)
	})
	runtime.KeepAlive(dirFile)
	if err != nil {
		return &os.LinkError{Op: "symlink", Old: linkTarget, New: name, Err: err}
	}
	return nil
}

func createSymlinkAtHandle(dirHandle windows.Handle, name string, reparseBuf []byte, isDir bool) error {
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return err
	}

	objAttrs := &windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: dirHandle,
		ObjectName:    objectName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}

	options := uint32(
		windows.FILE_OPEN_REPARSE_POINT |
			windows.FILE_OPEN_FOR_BACKUP_INTENT |
			windows.FILE_SYNCHRONOUS_IO_NONALERT,
	)
	if isDir {
		options |= windows.FILE_DIRECTORY_FILE
	} else {
		options |= windows.FILE_NON_DIRECTORY_FILE
	}

	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(
		&h,
		windows.SYNCHRONIZE|windows.FILE_WRITE_ATTRIBUTES|windows.DELETE,
		objAttrs,
		&iosb,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
		windows.FILE_CREATE,
		options,
		0,
		0,
	)
	runtime.KeepAlive(objectName)
	if err != nil {
		return ntStatusToErrno(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var bytesReturned uint32
	err = windows.DeviceIoControl(
		h,
		windows.FSCTL_SET_REPARSE_POINT,
		&reparseBuf[0],
		uint32(len(reparseBuf)),
		nil,
		0,
		&bytesReturned,
		nil,
	)
	if err != nil {
		// Remove the newly created placeholder file/directory on failure.
		deleteFile := byte(1)
		_ = windows.SetFileInformationByHandle(
			h,
			windows.FileDispositionInfo,
			&deleteFile,
			1,
		)
		return err
	}
	return nil
}

func ntStatusToErrno(err error) error {
	var st windows.NTStatus
	if !errors.As(err, &st) {
		return err
	}
	switch st {
	case windows.STATUS_OBJECT_NAME_COLLISION:
		return syscall.EEXIST
	case windows.STATUS_FILE_IS_A_DIRECTORY:
		return syscall.EISDIR
	case windows.STATUS_NOT_A_DIRECTORY:
		return syscall.ENOTDIR
	case windows.STATUS_REPARSE_POINT_ENCOUNTERED:
		return syscall.ELOOP
	default:
		return st.Errno()
	}
}

// withWindowsPrivilege temporarily enables privilege on the current OS thread
// (matching CreateSymbolicLinkW / Go's internal/syscall/windows.Symlinkat).
// If acquiring or enabling the privilege fails (for example under unprivileged
// Developer Mode), fn is still invoked so the OS enforces policy directly.
func withWindowsPrivilege(privilege string, fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := windows.ImpersonateSelf(windows.SecurityImpersonation); err != nil {
		return fn()
	}
	defer func() { _ = windows.RevertToSelf() }()

	var token windows.Token
	if err := windows.OpenThreadToken(
		windows.CurrentThread(),
		windows.TOKEN_QUERY|windows.TOKEN_ADJUST_PRIVILEGES,
		false,
		&token,
	); err != nil {
		return fn()
	}
	defer func() { _ = windows.CloseHandle(windows.Handle(token)) }()

	privStr, err := windows.UTF16PtrFromString(privilege)
	if err != nil {
		return fn()
	}
	var tokenPriv windows.Tokenprivileges
	if err := windows.LookupPrivilegeValue(nil, privStr, &tokenPriv.Privileges[0].Luid); err != nil {
		return fn()
	}

	tokenPriv.PrivilegeCount = 1
	tokenPriv.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	_ = windows.AdjustTokenPrivileges(token, false, &tokenPriv, 0, nil, nil)

	return fn()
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
