package web

import (
	"fmt"
	"net/http"
	"os"
	"syscall"
	"testing"
)

func TestErrToStatusPermission(t *testing.T) {
	err := error(&os.PathError{Op: "unlinkat", Path: "a.txt", Err: syscall.EACCES})
	for _, err := range []error{err, fmt.Errorf("could not fully remove it: %w", err)} {
		if got := ErrToStatus(err); got != http.StatusForbidden {
			t.Errorf("ErrToStatus(%v) = %d, want %d", err, got, http.StatusForbidden)
		}
	}
}
