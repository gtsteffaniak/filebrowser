//go:build windows

package fileutils

import (
	"errors"
	"os"
	"syscall"
)

// IsCrossDeviceRenameError reports whether err is a cross-device rename error (ERROR_NOT_SAME_DEVICE).
func IsCrossDeviceRenameError(err error) bool {
	const errNotSameDevice = syscall.Errno(17)
	if errors.Is(err, errNotSameDevice) {
		return true
	}
	var linkErr *os.LinkError
	return errors.As(err, &linkErr) && errors.Is(linkErr.Err, errNotSameDevice)
}
