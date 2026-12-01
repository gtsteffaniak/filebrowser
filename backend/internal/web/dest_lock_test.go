package web

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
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

func TestOverwriteInPlaceWithRollbackKeepsInodeAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	dst, tmp := filepath.Join(dir, "f.txt"), filepath.Join(dir, "f.txt.tmp")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(dst)
	if err := overwriteInPlaceWithRollback(tmp, dst); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(dst)
	if !os.SameFile(before, after) {
		t.Fatal("file was replaced instead of overwritten in place")
	}
	if got, _ := os.ReadFile(dst); string(got) != "new" {
		t.Fatalf("content=%q", got)
	}
	for _, p := range []string{tmp, tmp + ".bak"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed after success", p)
		}
	}
}
