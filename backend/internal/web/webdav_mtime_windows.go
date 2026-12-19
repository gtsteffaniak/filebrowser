//go:build windows

package web

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func webDAVProppatchOpenFlags(flag int) int {
	return flag
}

func webDAVFileMtimeRepresentable(value time.Time) bool {
	nanoseconds, ok := webDAVUnixNano(value)
	if !ok {
		return false
	}
	filetime := windows.NsecToFiletime(nanoseconds)
	return filetime.Nanoseconds() == nanoseconds
}

func setWebDAVFileMtime(file *os.File, value time.Time) error {
	if !webDAVFileMtimeRepresentable(value) {
		return windows.ERROR_INVALID_PARAMETER
	}
	nanoseconds, _ := webDAVUnixNano(value)
	modified := windows.NsecToFiletime(nanoseconds)
	return windows.SetFileTime(windows.Handle(file.Fd()), nil, nil, &modified)
}

func webDAVFileAccessTime(os.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}
