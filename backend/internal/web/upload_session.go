package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const uploadSessionHeader = "X-File-Upload-Session"

// uploadSessionTTL is how long an incomplete upload may keep exclusive claim on a path.
// Successful chunks refresh the lease; abandoned sessions expire and can be replaced.
var uploadSessionTTL = 30 * time.Minute

var errUploadSessionConflict = errors.New("conflicting upload session")

var errUploadSessionCancelled = fmt.Errorf("%w: upload session was cancelled", errUploadSessionConflict)

type uploadSessionEntry struct {
	id        string
	lastSeen  time.Time
	running   int
	cancelled bool
}

type uploadSessionRegistry struct {
	mu        sync.Mutex
	sessions  map[string]uploadSessionEntry // realPath -> active session
	cancelled map[string]time.Time
	pruned    time.Time
}

var activeUploadSessions uploadSessionRegistry

func cancelledKey(realPath, sessionID string) string {
	return realPath + "\x00" + sessionID
}

func (r *uploadSessionRegistry) acquire(realPath, sessionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessions == nil {
		r.sessions = make(map[string]uploadSessionEntry)
	}
	now := time.Now()
	if until, ok := r.cancelled[cancelledKey(realPath, sessionID)]; ok && now.Before(until) {
		return fmt.Errorf("%w for %q", errUploadSessionCancelled, realPath)
	}
	running := 0
	if active, ok := r.sessions[realPath]; ok {
		cancelledAndRunning := active.cancelled && active.running > 0
		if !cancelledAndRunning && now.Sub(active.lastSeen) > uploadSessionTTL {
			delete(r.sessions, realPath)
		} else if active.id != sessionID {
			return fmt.Errorf("%w for %q", errUploadSessionConflict, realPath)
		} else if active.cancelled {
			return fmt.Errorf("%w for %q", errUploadSessionCancelled, realPath)
		} else {
			running = active.running
		}
	}
	r.sessions[realPath] = uploadSessionEntry{id: sessionID, lastSeen: now, running: running + 1}
	return nil
}

func (r *uploadSessionRegistry) release(realPath, sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if active, ok := r.sessions[realPath]; ok && active.id == sessionID && !active.cancelled {
		delete(r.sessions, realPath)
	}
}

func (r *uploadSessionRegistry) cancel(realPath, sessionID string) (removed, running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	active, ok := r.sessions[realPath]
	if !ok || active.id != sessionID {
		return false, false
	}
	running = active.running > 0
	if running {
		active.cancelled = true
		r.sessions[realPath] = active
	} else {
		delete(r.sessions, realPath)
	}
	now := time.Now()
	if r.cancelled == nil {
		r.cancelled = make(map[string]time.Time)
	}
	if now.Sub(r.pruned) > time.Minute {
		for key, until := range r.cancelled {
			if now.After(until) {
				delete(r.cancelled, key)
			}
		}
		r.pruned = now
	}
	r.cancelled[cancelledKey(realPath, sessionID)] = now.Add(uploadSessionTTL)
	return true, running
}

// finish ends one running chunk. A cancelled session keeps the path until its last chunk ends,
// and that chunk gets true: it owns the cleanup.
func (r *uploadSessionRegistry) finish(realPath, sessionID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	active, ok := r.sessions[realPath]
	if !ok || active.id != sessionID {
		return false
	}
	if active.running > 0 {
		active.running--
	}
	if active.cancelled && active.running == 0 {
		delete(r.sessions, realPath)
		return true
	}
	r.sessions[realPath] = active
	return false
}

// releaseQuotaIfIdle calls release for the session when no path holds it any more. The check and the
// release run under the registry lock, so acquire cannot hand the session to another path in between
// and have the reservation it is about to make released. A cancelled path with a chunk still running
// holds the session whatever its age, because acquire keeps that path claimed the same way.
func (r *uploadSessionRegistry) releaseQuotaIfIdle(sessionID string, release func(string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, active := range r.sessions {
		if active.id != sessionID {
			continue
		}
		if (active.cancelled && active.running > 0) || time.Since(active.lastSeen) <= uploadSessionTTL {
			return
		}
	}
	release(sessionID)
}

// expireForTest marks a path's session as expired without deleting it (for unit tests).
func (r *uploadSessionRegistry) expireForTest(realPath string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if active, ok := r.sessions[realPath]; ok {
		active.lastSeen = time.Now().Add(-uploadSessionTTL - time.Second)
		r.sessions[realPath] = active
	}
}

func isUploadSessionConflict(err error) bool {
	return errors.Is(err, errUploadSessionConflict)
}

// parseUploadSession reads X-File-Upload-Session. The value must be a short safe token.
func parseUploadSession(r *http.Request) (string, error) {
	s := strings.TrimSpace(r.Header.Get(uploadSessionHeader))
	if s == "" {
		return "", fmt.Errorf("missing %s", uploadSessionHeader)
	}
	if len(s) > 128 {
		return "", fmt.Errorf("invalid upload session")
	}
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return "", fmt.Errorf("invalid upload session")
	}
	return s, nil
}
