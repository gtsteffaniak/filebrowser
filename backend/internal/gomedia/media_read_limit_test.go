//go:build !windows

package gomedia

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A FIFO named like a video must not take a shared read slot. Opening it blocks
// until a writer appears, so the regular-file check has to reject it first.
func TestNonRegularEntryDoesNotHoldReadSlot(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "stalled.mp4")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = Probe(fifo, nil)
		_, _ = Duration(fifo, nil)
		_, _ = videoThumbnailFast(fifo, 0, 0, 72, 10, true)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO blocked; the regular-file check did not run before the open")
	}
	require.Empty(t, mediaReadSem, "no read slot may remain held after a non-regular entry")
}
