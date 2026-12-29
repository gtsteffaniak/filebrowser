//go:build !windows

package fileutils

import (
	"errors"
	"os"
	"syscall"
)

// IsCrossDeviceRenameError reports whether err is a cross-device rename error (EXDEV).
func IsCrossDeviceRenameError(err error) bool {
	if errors.Is(err, syscall.EXDEV) {
		return true
	}
	var linkErr *os.LinkError
	return errors.As(err, &linkErr) && errors.Is(linkErr.Err, syscall.EXDEV)
}
