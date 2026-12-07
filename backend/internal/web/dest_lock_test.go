package web

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestLockDestSerializesSamePathOnly(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")

	var wg sync.WaitGroup
	var mu sync.Mutex
	active, maxActive := 0, 0
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := lockDest(a)
			defer unlock()
			mu.Lock()
			active++
			maxActive = max(maxActive, active)
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if maxActive != 1 {
		t.Fatalf("same path: expected 1 concurrent holder, got %d", maxActive)
	}

	unlockA := lockDest(a)
	defer unlockA()
	done := make(chan struct{})
	go func() { lockDest(b)(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("different path blocked behind unrelated lock")
	}
}

func TestOverwriteFileInPlaceKeepsInodeAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	dst, tmp := filepath.Join(dir, "f.txt"), filepath.Join(dir, "f.txt.tmp")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(dst)
	if err := overwriteFileInPlace(tmp, dst); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(dst)
	if !os.SameFile(before, after) {
		t.Fatal("file was replaced instead of overwritten in place")
	}
	if got, _ := os.ReadFile(dst); string(got) != "new" {
		t.Fatalf("content=%q", got)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("staged file should be removed")
	}
}

func TestOverwriteWithRollbackRestoresOriginalOnFailure(t *testing.T) {
	lockWebGlobals(t)
	oldCache := settings.Config.Server.CacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = oldCache })
	settings.Config.Server.CacheDir = t.TempDir()
	dst := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(dst, []byte("original content"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(dst)
	failing := io.MultiReader(strings.NewReader("part"), iotest.ErrReader(errors.New("disk full")))
	if err := overwriteWithRollback(dst, failing); err == nil {
		t.Fatal("expected the write error")
	}
	if got, _ := os.ReadFile(dst); string(got) != "original content" {
		t.Fatalf("content=%q, original was not restored", got)
	}
	after, _ := os.Stat(dst)
	if !os.SameFile(before, after) {
		t.Fatal("restore replaced the file")
	}
	if left, _ := os.ReadDir(settings.Config.Server.CacheDir); len(left) != 0 {
		t.Fatalf("backup left behind: %v", left)
	}
}
