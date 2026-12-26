//go:build !windows

package iteminfo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Opening a named pipe that has no writer blocks forever, so neither check may
// open one, directly or through a symlink.
func TestNamedPipeIsNotOpened(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "initctl")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("cannot create a named pipe: %v", err)
	}
	link := filepath.Join(dir, "link")
	audioLink := filepath.Join(dir, "song.mp3")
	for _, l := range []string{link, audioLink} {
		if err := os.Symlink(pipe, l); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name  string
		check func() bool
	}{
		{"header of a pipe", func() bool { return DetectTypeByHeader(pipe) == "blob" }},
		{"header of a symlink to a pipe", func() bool { return DetectTypeByHeader(link) == "blob" }},
		{"album art of a symlink to a pipe", func() bool { return !HasAlbumArt(audioLink, ".mp3") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			done := make(chan bool, 1)
			go func() { done <- tt.check() }()
			select {
			case ok := <-done:
				if !ok {
					t.Error("a named pipe was not reported as a plain blob without art")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("blocked opening a named pipe")
			}
		})
	}
}

func TestDetectTypeByHeaderFollowsSymlinkToFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "page")
	if err := os.WriteFile(file, []byte("<!DOCTYPE html><html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	const want = "text/html; charset=utf-8"
	for _, path := range []string{file, link} {
		if got := DetectTypeByHeader(path); got != want {
			t.Errorf("DetectTypeByHeader(%s) = %q, want %q", filepath.Base(path), got, want)
		}
	}
}
