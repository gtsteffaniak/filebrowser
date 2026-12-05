package web

import (
	"path/filepath"
	"sync"
)

// destLocks serializes finalization per destination path, so writers to one file never overlap
// while unrelated files finalize concurrently. Entries exist only while held or awaited.
var destLocks = struct {
	sync.Mutex
	m map[string]*destLock
}{m: map[string]*destLock{}}

type destLock struct {
	sync.Mutex
	refs int
}

func lockDest(realPath string) (unlock func()) {
	key := filepath.Clean(realPath)
	destLocks.Lock()
	l := destLocks.m[key]
	if l == nil {
		l = &destLock{}
		destLocks.m[key] = l
	}
	l.refs++
	destLocks.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		destLocks.Lock()
		if l.refs--; l.refs == 0 {
			delete(destLocks.m, key)
		}
		destLocks.Unlock()
	}
}
