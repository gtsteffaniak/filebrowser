//go:build !windows

package fileutils

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func init() { renameFallback = reserveAndRename }

// Reading a named pipe without a writer would block forever.
func TestRelocateFileRefusesNamedPipeAcrossDevices(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "src"), filepath.Join(otherDevice(t), "dst")
	writeTree(t, src)
	pipe := filepath.Join(src, "sub", "pipe")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Skipf("named pipes unavailable: %v", err)
	}
	for _, path := range []string{pipe, src} {
		done := make(chan error, 1)
		go func() {
			_, err := RelocateFile(path, dst)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%s was moved", path)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("moving %s blocks", path)
		}
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			t.Fatalf("partial copy left behind: %v", err)
		}
	}
	wantTree(t, src)
}
