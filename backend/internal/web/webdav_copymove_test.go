package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	databasequota "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// movetestUser builds a single-scope WebDAV user for copymove tests.
func movetestUser(username, sourcePath string) *users.User {
	user := &users.User{
		ID:           1,
		FrontendUser: users.FrontendUser{Username: username},
		BackendScopes: []users.BackendScope{
			{Path: sourcePath, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, sourcePath),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(user, user.BackendSourcePermissions)
	return user
}

// doWebDAVCopyMove issues one MOVE/COPY against source1 and returns the code.
func doWebDAVCopyMove(t *testing.T, user *users.User, method, path, destPath string) (int, error) {
	t.Helper()
	settings.Config.Http.BaseURL = "/"
	req := httptest.NewRequest(method, "/dav/source1"+path, nil)
	req.Header.Set("Destination", "http://example.com/dav/source1"+destPath)
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", path)
	w := httptest.NewRecorder()
	status, err := webDAVHandler(w, req, &requestContext{User: user})
	// Preflight refusals return (status, err) without writing a body, so the
	// recorder still shows its 200 default; the returned status is the answer.
	if status != 0 && status != http.StatusOK && (w.Code == 0 || w.Code == http.StatusOK) {
		w.Code = status
	}
	return w.Code, err
}

// M8 (WebDAV MOVE): an overwrite MOVE of an equal-size file into a folder quota
// that is exactly full by the destination credits the destination bytes at
// admission, so the move is admitted; the library's RemoveAll then skips its
// delete accounting (in-flight admission owns the destination), so the counter
// ends at the destination size once — not double-subtracted.
func TestWebDAV_MoveOverwriteTightQuotaAdmitted(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"dest", "src"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const size = 4 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "dest", "file.bin"), []byte(strings.Repeat("d", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "file.bin"), []byte(strings.Repeat("s", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	// Quota exactly full by the destination (limit == destination size).
	quota, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, size, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/dest/file.bin", "", size); applyErr != nil {
		t.Fatal(applyErr)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest/file.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/src/file.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("tight overwrite MOVE: code=%d want success (per-meter credit)", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "dest", "file.bin"))
	if err != nil || len(got) != size || string(got[:1]) != "s" {
		t.Fatalf("destination not replaced by source: err=%v len=%d", err, len(got))
	}
	if used, _ := state.GetQuotaCounterSnapshot(quota.ID); used != size {
		t.Fatalf("dest quota usage=%d want %d (destination counted once, no double-subtraction)", used, size)
	}
}

// M8 (WebDAV COPY): the same credit admits a tight-quota COPY overwrite; the
// engine Finalize is the sole charger (COPY uploads carry no Content-Length,
// so OpenFile's upload branch charges nothing), and the library's top-level
// RemoveAll skip prevents double-subtraction.
func TestWebDAV_CopyOverwriteTightQuotaAdmitted(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"dest", "src"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const size = 4 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "dest", "file.bin"), []byte(strings.Repeat("d", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "file.bin"), []byte(strings.Repeat("s", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	quota, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, size, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/dest/file.bin", "", size); applyErr != nil {
		t.Fatal(applyErr)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest/file.bin"
	code := doDownloadsWebDAV(t, &user, "COPY", "/src/file.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("tight overwrite COPY: code=%d want success (per-meter credit)", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "dest", "file.bin"))
	if err != nil || len(got) != size || string(got[:1]) != "s" {
		t.Fatalf("destination not replaced by source: err=%v len=%d", err, len(got))
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "src", "file.bin")); err != nil {
		t.Fatalf("copy source must remain: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quota.ID); used != size {
		t.Fatalf("dest quota usage=%d want %d (charged once by engine finalize, no double-subtraction)", used, size)
	}
}

// COPY into a destination quota without room is refused 507 before the library
// copies anything (the admission runs before copyFiles).
func TestWebDAV_CopyRespectsDestinationQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"limited", "outside"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	payload := strings.Repeat("x", 18*1024)
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "outside", "large.bin"), []byte(payload), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(err)
	}
	limited, err := state.CreateFolderQuota(sourcePath, "/limited", user.ID, 12*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	_ = limited

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/large.bin"
	code := doDownloadsWebDAV(t, &user, "COPY", "/outside/large.bin", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusInsufficientStorage {
		t.Fatalf("COPY over destination quota: code=%d want 507", code)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "limited", "large.bin")); !os.IsNotExist(err) {
		t.Fatalf("destination must not be created by refused COPY: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "outside", "large.bin")); err != nil {
		t.Fatalf("source must remain: %v", err)
	}
}

// setupWebDAVDescendantTest builds parent/{visible.txt,hidden/secret.txt} with
// the mover denied at /parent/hidden — the REST descendant fixture, WebDAV-flavored.
func setupWebDAVDescendantTest(t *testing.T) (sourcePath string, username string) {
	t.Helper()
	source1Path, _ := setupWebDAVTestEnv(t)
	parent := filepath.Join(source1Path, "parent")
	child := filepath.Join(parent, "hidden")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "visible.txt"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(child, "secret.txt"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	username = "mover"
	if err := state.DenyUser(source1Path, utils.IndexPathFromNormalized("/parent/hidden/", true), username); err != nil {
		t.Fatal(err)
	}
	return source1Path, username
}

// M11: a WebDAV MOVE of a tree containing a path denied to the mover is refused
// at preflight — before the library can rename anything.
func TestWebDAV_MoveRefusesDeniedSourceDescendant(t *testing.T) {
	sourcePath, username := setupWebDAVDescendantTest(t)
	user := movetestUser(username, sourcePath)

	code, err := doWebDAVCopyMove(t, user, "MOVE", "/parent", "/moved")
	if code != http.StatusForbidden {
		t.Fatalf("MOVE with denied source descendant: code=%d err=%v want 403", code, err)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "moved")); !os.IsNotExist(err) {
		t.Fatal("denied-descendant tree must not be moved")
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "parent", "visible.txt")); err != nil {
		t.Fatal("source tree must remain")
	}
}

// M5 at the WebDAV surface: a COPY whose source tree contains a denied
// descendant is refused before copyFiles copies anything.
func TestWebDAV_CopyRefusesDeniedSourceDescendant(t *testing.T) {
	sourcePath, username := setupWebDAVDescendantTest(t)
	user := movetestUser(username, sourcePath)
	if err := os.MkdirAll(filepath.Join(sourcePath, "dest"), 0755); err != nil {
		t.Fatal(err)
	}

	code, err := doWebDAVCopyMove(t, user, "COPY", "/parent", "/dest/parent-copy")
	if code != http.StatusForbidden {
		t.Fatalf("COPY with denied source descendant: code=%d err=%v want 403", code, err)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "dest", "parent-copy")); !os.IsNotExist(err) {
		t.Fatal("denied-descendant tree must not be copied")
	}
}

// M10: a WebDAV rename of a tree whose deny was stored under the LEXICAL path
// (via an alias symlink) relocates that rule to the lexical destination — the
// resolved-only relocation previously dropped it.
func TestWebDAV_RenameRelocatesLexicalDescendantRules(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	real := filepath.Join(source1Path, "real")
	if err := os.MkdirAll(filepath.Join(real, "inner"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(source1Path, "alias")); err != nil {
		t.Fatal(err)
	}
	// Deny + allow rules stored ONLY under the lexical alias representation.
	lexicalInner := utils.IndexPathFromNormalized("/alias/inner/", true)
	if err := state.DenyUser(source1Path, lexicalInner, "denied-user"); err != nil {
		t.Fatal(err)
	}
	if err := state.AllowUser(source1Path, lexicalInner, "allowed-user"); err != nil {
		t.Fatal(err)
	}

	user := movetestUser("moveuser", source1Path)

	// Move the lexical tree: /alias -> /alias-moved (symlink itself renamed).
	code, err := doWebDAVCopyMove(t, user, "MOVE", "/alias", "/alias-moved")
	if code >= 400 {
		t.Fatalf("MOVE status=%d err=%v", code, err)
	}
	newLexicalInner := utils.IndexPathFromNormalized("/alias-moved/inner/", true)
	if state.AccessPermitted(source1Path, newLexicalInner, "denied-user") {
		t.Fatal("lexical deny must relocate to the new lexical path (M10)")
	}
	if !state.AccessPermitted(source1Path, newLexicalInner, "allowed-user") {
		t.Fatal("lexical allow must relocate to the new lexical path (M10)")
	}
}

// Chunked-upload canary for the M8 RemoveAll skip: chunk files are charged on
// PUT and cleaned up by the assembly flow; their delete accounting must keep
// firing. If the skip keyed on the staging path instead of the admission-owned
// destination, every chunked upload would leak quota.
func TestWebDAV_ChunkedUploadDeleteAccountingPreserved(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "public"), 0755); mkErr != nil {
		t.Fatal(mkErr)
	}
	const part = "abcd"
	publicQuota, err := state.CreateFolderQuota(sourcePath, "/public", user.ID, 1<<20, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if code := doDownloadsWebDAV(t, &user, http.MethodPut, "/public/upload.bin-chunk-0", strings.NewReader(part), nil); code != http.StatusCreated {
		t.Fatalf("PUT chunk-0: code=%d", code)
	}
	if code := doDownloadsWebDAV(t, &user, http.MethodPut, "/public/upload.bin-chunk-1", strings.NewReader(part), nil); code != http.StatusCreated {
		t.Fatalf("PUT chunk-1: code=%d", code)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/public/upload.bin"
	if code := doDownloadsWebDAV(t, &user, "MOVE", "/public/upload.bin-chunk-1", nil, map[string]string{
		"Destination": destHeader,
	}); code != http.StatusCreated {
		t.Fatalf("chunked MOVE: code=%d", code)
	}
	wantSize := int64(len(part) * 2)
	if used, _ := state.GetQuotaCounterSnapshot(publicQuota.ID); used != wantSize {
		t.Fatalf("public quota usage=%d want %d (chunks freed, assembled file charged once)", used, wantSize)
	}
	// Chunk files must be gone and the assembled file present.
	for _, chunk := range []string{"upload.bin-chunk-0", "upload.bin-chunk-1"} {
		if _, err := os.Stat(filepath.Join(sourcePath, "public", chunk)); !os.IsNotExist(err) {
			t.Fatalf("chunk %s should be removed: %v", chunk, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "public", "upload.bin")); err != nil {
		t.Fatalf("assembled file missing: %v", err)
	}
}

// Round 4 C4 (WebDAV COPY): copying a directory into /dest when /dest/sub has a
// tight accounted quota is refused with 507 before any bytes land; with headroom
// it succeeds and charges /dest/sub only for the subtree bytes that landed there.
func TestWebDAV_CopyIntoNestedSubfolderQuotaEnforcedAndCharged(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "src", "sub"), 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "dest"), 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "top.bin"), []byte(strings.Repeat("t", 4*1024)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "sub", "child.bin"), []byte(strings.Repeat("c", 10*1024)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}

	tightQ, err := state.CreateFolderQuota(sourcePath, "/dest/sub", user.ID, 8*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest"
	if code := doDownloadsWebDAV(t, &user, "COPY", "/src", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	}); code != http.StatusInsufficientStorage {
		t.Fatalf("tight nested quota COPY: code=%d want 507", code)
	}
	if err = state.DeleteFolderQuota(tightQ.ID); err != nil {
		t.Fatal(err)
	}

	roomyQ, err := state.CreateFolderQuota(sourcePath, "/dest/sub", user.ID, 64*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if code := doDownloadsWebDAV(t, &user, "COPY", "/src", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	}); code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("roomy nested quota COPY: code=%d want success", code)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(roomyQ.ID); used != 10*1024 || reserved != 0 {
		t.Fatalf("nested quota usage=%d reserved=%d want %d/0 (only subtree bytes, not top.bin)", used, reserved, 10*1024)
	}
}

// Round 4 C3 (WebDAV COPY): a nested symlink inside a copied directory pointing
// to a large in-scope file must be sized by its referent at admission so a tight
// destination quota refuses 507 before any bytes are copied.
func TestWebDAV_CopyNestedSymlinkEnforcesReferentQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"src", "limited", "store"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, d), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	target := filepath.Join(sourcePath, "store", "big.bin")
	if writeErr := os.WriteFile(target, []byte(strings.Repeat("b", 16*1024)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if symErr := os.Symlink(target, filepath.Join(sourcePath, "src", "alias.bin")); symErr != nil {
		t.Fatal(symErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	if _, err := state.CreateFolderQuota(sourcePath, "/limited", user.ID, 12*1024, databasequota.MeterAccounted); err != nil {
		t.Fatal(err)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/copied"
	if code := doDownloadsWebDAV(t, &user, "COPY", "/src", nil, map[string]string{
		"Destination": destHeader,
	}); code != http.StatusInsufficientStorage {
		t.Fatalf("COPY with nested symlink over tight quota: code=%d want 507", code)
	}
	if _, statErr := os.Stat(filepath.Join(sourcePath, "limited", "copied")); !os.IsNotExist(statErr) {
		t.Fatalf("refused COPY must not create destination: %v", statErr)
	}
}

// Round 4 C5 + C4 (WebDAV overwrite MOVE): overwriting /dest (which holds a
// nested accounted quota at /dest/sub) with /src (which has no /sub) must clear
// the nested quota's counter to 0 while keeping the covering quota exact.
func TestWebDAV_MoveOverwriteDirectoryWithNestedQuotaResetsCleanly(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"src", "dest/sub"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, d), 0o755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const oldSize = 6 * 1024
	const newSize = 4 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "dest", "sub", "old.bin"), []byte(strings.Repeat("o", oldSize)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "new.bin"), []byte(strings.Repeat("n", newSize)), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	coverQ, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, 64*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	nestedQ, err := state.CreateFolderQuota(sourcePath, "/dest/sub", user.ID, 64*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{coverQ.ID: oldSize, nestedQ.ID: oldSize}); err != nil {
		t.Fatal(err)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest"
	if code := doDownloadsWebDAV(t, &user, "MOVE", "/src", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	}); code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("overwrite MOVE dir with nested quota: code=%d want success", code)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(nestedQ.ID); used != 0 || reserved != 0 {
		t.Fatalf("nested quota after overwrite used=%d reserved=%d want 0/0 (stale bytes must be cleared)", used, reserved)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(coverQ.ID); used != newSize || reserved != 0 {
		t.Fatalf("covering quota after overwrite used=%d reserved=%d want %d/0", used, reserved, newSize)
	}
}
