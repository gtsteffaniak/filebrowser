//go:build !windows

package web

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Opening a FIFO for writing blocks until something reads it, so it must be refused first.
func TestOverwriteInPlace_RefusesFIFO(t *testing.T) {
	dir := t.TempDir()
	dest, staged := filepath.Join(dir, "pipe"), filepath.Join(dir, "staged")
	if err := syscall.Mkfifo(dest, 0600); err != nil {
		t.Skip("cannot create a FIFO:", err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = overwriteInPlace(staged, dest, info, nil); err == nil {
		t.Fatal("want an error for a FIFO destination")
	}
}
