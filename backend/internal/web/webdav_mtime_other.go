//go:build !linux && !windows

package web

import (
	"errors"
	"os"
	"time"
)

func webDAVProppatchOpenFlags(flag int) int {
	return flag&^os.O_RDWR | os.O_RDONLY
}

func webDAVFileMtimeRepresentable(value time.Time) bool {
	_, ok := webDAVUnixNano(value)
	return ok
}

func setWebDAVFileMtime(*os.File, time.Time) error {
	return errors.New("file-descriptor WebDAV timestamps are unsupported on this platform")
}

func webDAVFileAccessTime(os.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}
