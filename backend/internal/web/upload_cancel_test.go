package web

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func chunkHeaders(session string, offset, total int) map[string]string {
	return map[string]string{
		"X-File-Upload-Session": session,
		"X-File-Chunk-Offset":   strconv.Itoa(offset),
		"X-File-Total-Size":     strconv.Itoa(total),
	}
}

func postChunk(t *testing.T, user *users.User, path, session string, offset int, data string, total int) (int, error) {
	t.Helper()
	return postUpload(t, user, path, strings.NewReader(data), int64(len(data)), chunkHeaders(session, offset, total))
}

func wantStatus(t *testing.T, step string, status int, err error, want int) {
	t.Helper()
	if status != want || (want == http.StatusOK) != (err == nil) {
		t.Fatalf("%s: status=%d err=%v, want %d", step, status, err, want)
	}
}

func cancelUpload(user *users.User, source, session, path string) (int, error) {
	req := httptest.NewRequest(http.MethodPost, "/api/resources/cancel?source="+source+"&path="+url.QueryEscape(path), nil)
	req.Header.Set("X-File-Upload-Session", session)
	return resourceCancelHandler(httptest.NewRecorder(), req, &requestContext{User: user})
}

func uploadShareContext(root string, owner *users.User, hash, sharePath, relPath string) *Context {
	return &Context{
		User:      owner,
		ShareUser: owner,
		IndexPath: filepath.ToSlash(filepath.Join("/", sharePath, relPath)) + "/",
		Share: share.Share{
			ShareColumns:  share.ShareColumns{Hash: hash, Path: sharePath},
			ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareType: "upload", AllowCreate: true}},
			SourcePath:    root,
		},
	}
}

func publicChunk(t *testing.T, d *Context, session string, data string, total int) (int, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?hash="+d.Share.Hash, strings.NewReader(data))
	req.ContentLength = int64(len(data))
	for k, v := range chunkHeaders(session, 0, total) {
		req.Header.Set(k, v)
	}
	return publicUploadHandler(httptest.NewRecorder(), req, d)
}

func publicCancel(d *Context, session string) (int, error) {
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources/cancel?hash="+d.Share.Hash, nil)
	req.Header.Set("X-File-Upload-Session", session)
	return PublicCancelHandler(httptest.NewRecorder(), req, d)
}

// seedReservation stands in for the reservation a chunk of an accounted quota makes.
func seedReservation(t *testing.T, session string, bytes int64) {
	t.Helper()
	if err := state.InitQuotas(settings.Database{}); err != nil {
		t.Fatal(err)
	}
	check := state.QuotaReserveCheck{QuotaID: "quota-" + session, LimitBytes: 1000, DeltaBytes: bytes}
	if err := state.ReserveQuota(session, []state.QuotaReserveCheck{check}); err != nil {
		t.Fatal(err)
	}
}

func reservedBytes(session string) int64 {
	return state.SessionReservedForQuota("quota-" + session)
}

// setupUploadTest is setupUploadHTTPTest that also forgets every upload session when the test ends.
func setupUploadTest(t *testing.T) (string, *users.User) {
	root, user := setupUploadHTTPTest(t)
	t.Cleanup(func() {
		activeUploadSessions.mu.Lock()
		activeUploadSessions.sessions, activeUploadSessions.cancelled = nil, nil
		activeUploadSessions.mu.Unlock()
	})
	return root, user
}

// hookReader runs before once, when the server first reads the chunk body, to stand in for a
// request that lands mid chunk. After that it reads body, or fails like an abort when body is nil.
type hookReader struct {
	before func()
	body   io.Reader
}

func (h *hookReader) Read(p []byte) (int, error) {
	if f := h.before; f != nil {
		h.before = nil
		f()
	}
	if h.body == nil {
		return 0, errors.New("client aborted the request")
	}
	return h.body.Read(p)
}

func TestResourceCancelHandler_FreesPathAndRefusesLateChunks(t *testing.T) {
	root, user := setupUploadTest(t)
	temp := uploadTempPath(filepath.Join(root, "cancel.bin"), "a")

	status, err := postChunk(t, user, "/cancel.bin", "a", 0, "aaaa", 8)
	wantStatus(t, "first chunk", status, err, http.StatusOK)
	seedReservation(t, "a", 8)
	for _, c := range []struct{ session, path string }{{"other", "/cancel.bin"}, {"a", "/elsewhere.bin"}} {
		status, err = cancelUpload(user, "uploads", c.session, c.path)
		wantStatus(t, "cancel "+c.session+" "+c.path, status, err, http.StatusOK)
		if _, err = os.Stat(temp); err != nil || reservedBytes("a") != 8 {
			t.Fatalf("cancel %+v touched the live upload: stat=%v reserved=%d, want the file and 8", c, err, reservedBytes("a"))
		}
		status, err = postChunk(t, user, "/cancel.bin", "b", 0, "bbbbbbbb", 8)
		wantStatus(t, "new session after cancel "+c.session+" "+c.path, status, err, http.StatusConflict)
	}

	status, err = cancelUpload(user, "uploads", "a", "/cancel.bin")
	wantStatus(t, "cancel", status, err, http.StatusOK)
	status, err = postChunk(t, user, "/cancel.bin", "a", 4, "aaaa", 8)
	wantStatus(t, "late chunk of the cancelled session", status, err, http.StatusConflict)
	if _, err = os.Stat(temp); !os.IsNotExist(err) || reservedBytes("a") != 0 {
		t.Fatalf("after the cancel and a late chunk: stat=%v reserved=%d, want no partial file and 0", err, reservedBytes("a"))
	}
	status, err = postChunk(t, user, "/cancel.bin", "b", 0, "bbbbbbbb", 8)
	wantStatus(t, "new session after the cancel", status, err, http.StatusOK)
}

func TestResourceCancelHandler_ChecksPermissionScopeAndAccess(t *testing.T) {
	lockWebGlobals(t)
	root, owner := setupUploadTest(t)
	if _, err := state.Initialize(filepath.Join(t.TempDir(), "access.sqlite")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	for _, dir := range []string{"b", "open1", "open2"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"deniedlink": "open1", "okaylink": "open2"} {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	view := users.SourceFilePermissions{View: true, Download: true}
	modify, create := view, view
	modify.Modify, create.Create = true, true
	// The last two rows have a rule on the path the user sends and on the folder behind a symlink.
	for i, c := range []struct {
		name, scope, source, prefix, path, deny string
		perms                                   users.SourceFilePermissions
		want, next                              int
	}{
		{"modify only", "/", "uploads", "", "/p0.bin", "", modify, http.StatusOK, http.StatusOK},
		{"create only", "/", "uploads", "", "/p1.bin", "", create, http.StatusOK, http.StatusOK},
		{"neither", "/", "uploads", "", "/p2.bin", "", view, http.StatusForbidden, http.StatusConflict},
		{"unknown source", "/", "missing", "", "/p3.bin", "", create, http.StatusForbidden, http.StatusConflict},
		{"other scope", "/b", "uploads", "", "/p4.bin", "", create, http.StatusOK, http.StatusConflict},
		{"above the scope", "/b", "uploads", "/..", "/p5.bin", "", create, http.StatusOK, http.StatusConflict},
		{"denied path", "/", "uploads", "", "/deniedlink/a.bin", "/deniedlink/", create, http.StatusForbidden, http.StatusConflict},
		{"denied folder behind a link", "/", "uploads", "", "/okaylink/b.bin", "/open2/", create, http.StatusForbidden, http.StatusConflict},
	} {
		n, path := strconv.Itoa(i), c.path
		status, err := postChunk(t, owner, path, "a"+n, 0, "aaaa", 8)
		wantStatus(t, c.name+": first chunk", status, err, http.StatusOK)
		user := &users.User{
			ID:                       uint64(10 + i),
			FrontendUser:             users.FrontendUser{Username: "user" + n},
			BackendScopes:            []users.BackendScope{{Path: root, Scope: c.scope, Permissions: c.perms}},
			BackendSourcePermissions: map[string]users.SourceFilePermissions{root: c.perms},
			Version:                  users.SourcePermissionsMigrationVersion,
		}
		if c.deny != "" {
			if err = state.DenyUser(root, utils.IndexPathFromNormalized(c.deny, true), user.Username); err != nil {
				t.Fatal(err)
			}
		}
		status, err = cancelUpload(user, c.source, "a"+n, c.prefix+path)
		wantStatus(t, c.name+": cancel", status, err, c.want)
		status, err = postChunk(t, owner, path, "b"+n, 0, "bbbbbbbb", 8)
		wantStatus(t, c.name+": second session", status, err, c.next)
	}
}

func TestPublicCancelHandler_NeedsUploadShareAndPathInsideIt(t *testing.T) {
	root, owner := setupUploadTest(t)
	if err := os.Mkdir(filepath.Join(root, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := uploadShareContext(root, owner, "share-1", "/shared", "/shared.bin")
	status, err := publicChunk(t, d, "a", "aaaa", 8)
	wantStatus(t, "first chunk", status, err, http.StatusOK)

	for _, c := range []struct {
		name string
		edit func(*Context)
		want int
	}{
		{"normal share", func(c *Context) { c.Share.ShareType, c.Share.AllowCreate = "normal", false }, http.StatusForbidden},
		{"upload share without create", func(c *Context) { c.Share.AllowCreate = false }, http.StatusForbidden},
		{"path outside the share", func(c *Context) { c.IndexPath = "/outside.bin/" }, http.StatusNotFound},
	} {
		ctx := uploadShareContext(root, owner, "share-1", "/shared", "/shared.bin")
		c.edit(ctx)
		status, err = publicCancel(ctx, "a")
		wantStatus(t, c.name, status, err, c.want)
	}
	status, err = publicChunk(t, d, "b", "bbbbbbbb", 8)
	wantStatus(t, "second session while the upload lives", status, err, http.StatusConflict)

	status, err = publicCancel(d, "a")
	wantStatus(t, "cancel through the upload share", status, err, http.StatusOK)
	status, err = publicChunk(t, d, "b", "bbbbbbbb", 8)
	wantStatus(t, "second session after the cancel", status, err, http.StatusOK)
}

func TestCancelWhileChunkIsRunning(t *testing.T) {
	for _, c := range []struct {
		name, cancel string
		final, idle  bool
		reserved     int64
	}{
		{"aborted chunk", "/run.bin", false, false, 0},
		{"final chunk", "/run.bin", true, false, 0},
		{"aborted chunk, the session holds another path", "/run.bin", false, true, 8},
		{"final chunk, the other path is cancelled", "/idle.bin", true, true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, user := setupUploadTest(t)
			run, idle := filepath.Join(root, "run.bin"), filepath.Join(root, "idle.bin")
			offset, want := 0, http.StatusInternalServerError
			if c.final {
				status, err := postChunk(t, user, "/run.bin", "a", 0, "abcd", 8)
				wantStatus(t, "first chunk", status, err, http.StatusOK)
				offset, want = 4, http.StatusOK
			}
			if c.idle {
				status, err := postChunk(t, user, "/idle.bin", "a", 0, "abcd", 8)
				wantStatus(t, "chunk of the other path", status, err, http.StatusOK)
			}
			seedReservation(t, "a", 8)
			body := &hookReader{before: func() {
				cs, cerr := cancelUpload(user, "uploads", "a", c.cancel)
				if cs != http.StatusOK || cerr != nil || reservedBytes("a") != 8 {
					t.Errorf("cancel of %s mid chunk: status=%d err=%v reserved=%d, want 200 nil 8", c.cancel, cs, cerr, reservedBytes("a"))
				}
				if bs, berr := postChunk(t, user, "/run.bin", "b", 0, "bbbbbbbb", 8); bs != http.StatusConflict {
					t.Errorf("other session on /run.bin mid chunk: status=%d err=%v, want 409", bs, berr)
				}
			}}
			if c.final {
				body.body = strings.NewReader("efgh")
			}

			status, err := postUpload(t, user, "/run.bin", body, 4, chunkHeaders("a", offset, 8))
			wantStatus(t, "chunk", status, err, want)
			got, _ := os.ReadFile(run)
			_, runErr := os.Stat(uploadTempPath(run, "a"))
			_, idleErr := os.Stat(uploadTempPath(idle, "a"))
			if reservedBytes("a") != c.reserved || (c.final && string(got) != "abcdefgh") ||
				(!c.final && !os.IsNotExist(runErr)) || (c.cancel == "/idle.bin" && !os.IsNotExist(idleErr)) {
				t.Fatalf("after the chunk: file=%q reserved=%d runTemp=%v idleTemp=%v, want reserved %d", got, reservedBytes("a"), runErr, idleErr, c.reserved)
			}
			if !c.final {
				status, err = postChunk(t, user, "/run.bin", "b", 0, "bbbbbbbb", 8)
				wantStatus(t, "new session", status, err, http.StatusOK)
			}
		})
	}
}

func TestCancelledSessionKeepsThePathUntilItsChunkEnds(t *testing.T) {
	var reg uploadSessionRegistry
	if err := reg.acquire("/p", "a"); err != nil {
		t.Fatal(err)
	}
	if removed, running := reg.cancel("/p", "a"); !removed || !running {
		t.Fatalf("cancel mid chunk: removed=%v running=%v, want true true", removed, running)
	}
	reg.expireForTest("/p")
	if err := reg.acquire("/p", "b"); !isUploadSessionConflict(err) {
		t.Fatalf("other session while the chunk runs: %v, want a conflict", err)
	}
	if err := reg.acquire("/p", "a"); !errors.Is(err, errUploadSessionCancelled) {
		t.Fatalf("same session while the chunk runs: %v, want cancelled", err)
	}
	if !reg.finish("/p", "a") {
		t.Fatal("the chunk that ends does not own the cleanup")
	}
	if err := reg.acquire("/p", "b"); err != nil {
		t.Fatalf("other session after the chunk ended: %v", err)
	}
	if reg.finish("/p", "a") {
		t.Fatal("cleanup reported twice")
	}
}

func TestOnlyTheLastChunkOfACancelledSessionCleansUp(t *testing.T) {
	var reg uploadSessionRegistry
	for range 2 {
		if err := reg.acquire("/p", "a"); err != nil {
			t.Fatal(err)
		}
	}
	reg.cancel("/p", "a")
	reg.release("/p", "a")
	if reg.finish("/p", "a") {
		t.Fatal("the first of two chunks owns the cleanup")
	}
	if err := reg.acquire("/p", "b"); !isUploadSessionConflict(err) {
		t.Fatalf("other session while a chunk still runs: %v, want a conflict", err)
	}
	if !reg.finish("/p", "a") {
		t.Fatal("the last chunk does not own the cleanup")
	}
}

func TestQuotaReleaseCannotRaceANewAcquisition(t *testing.T) {
	var reg uploadSessionRegistry
	acquired := make(chan struct{})
	raced := false
	reg.releaseQuotaIfIdle("a", func(string) {
		go func() {
			_ = reg.acquire("/q", "a")
			close(acquired)
		}()
		select {
		case <-acquired:
			raced = true
		case <-time.After(100 * time.Millisecond):
		}
	})
	if raced {
		t.Fatal("another path took the session while its quota was being released")
	}
	select {
	case <-acquired:
	case <-time.After(2 * time.Second):
		t.Fatal("the acquire never went through after the release")
	}
	called := false
	reg.releaseQuotaIfIdle("a", func(string) { called = true })
	if called {
		t.Fatal("quota released while a path still holds the session")
	}
}

func TestQuotaKeptWhileACancelledChunkOutlivesTheTTL(t *testing.T) {
	var reg uploadSessionRegistry
	if err := reg.acquire("/q", "a"); err != nil {
		t.Fatal(err)
	}
	reg.cancel("/q", "a")
	reg.expireForTest("/q")
	released := false
	reg.releaseQuotaIfIdle("a", func(string) { released = true })
	if released {
		t.Fatal("quota released while a cancelled chunk is still running past the TTL")
	}
	if !reg.finish("/q", "a") {
		t.Fatal("the last chunk of a cancelled path should own the cleanup")
	}
	reg.releaseQuotaIfIdle("a", func(string) { released = true })
	if !released {
		t.Fatal("quota not released once no path holds the session")
	}
}

func TestCancelDropsExpiredPairsAtMostOncePerMinute(t *testing.T) {
	var reg uploadSessionRegistry
	cancel := func(path string) {
		if err := reg.acquire(path, "s"); err != nil {
			t.Fatal(err)
		}
		reg.cancel(path, "s")
	}
	key := cancelledKey("/a", "s")
	cancel("/a")
	reg.cancelled[key] = time.Now().Add(-time.Second)
	cancel("/b")
	if _, ok := reg.cancelled[key]; !ok {
		t.Fatal("expired pair dropped within a minute of the last prune")
	}
	reg.pruned = time.Now().Add(-2 * time.Minute)
	cancel("/c")
	if _, ok := reg.cancelled[key]; ok {
		t.Fatal("expired pair kept after a minute")
	}
}
