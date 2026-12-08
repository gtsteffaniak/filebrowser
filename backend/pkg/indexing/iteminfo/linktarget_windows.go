//go:build windows

package iteminfo

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// volumeNameDOS is Win32's VOLUME_NAME_DOS flag (0x0), which is not exported
// by golang.org/x/sys/windows.
const volumeNameDOS = 0x0

// resolveLinkTarget resolves symlinks and NTFS junctions (both final and
// intermediate) by opening path without FILE_FLAG_OPEN_REPARSE_POINT and
// querying the final DOS path via GetFinalPathNameByHandle.
func resolveLinkTarget(path string) (string, error) {
	ptr, err := windows.UTF16PtrFromString(toExtendedLengthPath(path))
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(
		ptr,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), volumeNameDOS)
		if err != nil {
			return "", err
		}
		if n < uint32(len(buf)) {
			return stripFinalPathPrefix(windows.UTF16ToString(buf[:n])), nil
		}
		buf = make([]uint16, n+1)
	}
}

// stripFinalPathPrefix turns a Windows GetFinalPathNameByHandle
// VOLUME_NAME_DOS result into a normal path.
func stripFinalPathPrefix(p string) string {
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(p, `\\?\UNC\`)
	}
	if strings.HasPrefix(p, `\\?\`) {
		return strings.TrimPrefix(p, `\\?\`)
	}
	return p
}

// toExtendedLengthPath prefixes Windows paths at or above MAX_PATH with the
// extended-length prefix so Win32 APIs such as FindFirstFile can open them.
func toExtendedLengthPath(p string) string {
	const maxPath = 260
	if len(p) < maxPath || strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(p, `\\`)
	}
	if ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return `\\?\` + strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

// canonicalContainmentPath normalizes a resolved path to a single canonical
// form for containment comparisons: strips Windows extended-length prefixes
// (\\?\ and \\?\UNC\), cleans the path, and uppercases only an ASCII Windows
// drive letter so case-distinct path components are preserved.
func canonicalContainmentPath(p string) string {
	p = filepath.Clean(stripFinalPathPrefix(p))
	if len(p) >= 2 && p[1] == ':' && p[0] >= 'a' && p[0] <= 'z' {
		return string(p[0]-'a'+'A') + p[1:]
	}
	return p
}

// isLinkReparsePoint reports whether path is a symlink or directory junction reparse point.
func isLinkReparsePoint(path string) bool {
	p, err := windows.UTF16PtrFromString(toExtendedLengthPath(path))
	if err != nil {
		return false
	}
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(p, &data)
	if err != nil {
		return false
	}
	windows.FindClose(h)
	if data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	return data.Reserved0 == windows.IO_REPARSE_TAG_SYMLINK || data.Reserved0 == windows.IO_REPARSE_TAG_MOUNT_POINT
}
