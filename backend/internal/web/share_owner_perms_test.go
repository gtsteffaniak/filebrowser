package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

const ownerPermsShareHash = "owner_perms_share_01"

func setupOwnerPermsShareTest(t *testing.T) (sourceRoot, sourceName string, owner, admin *users.User) {
	t.Helper()
	sourceRoot, sourceName, owner = setupShareArchiveDownloadTest(t)
	mockFileInfoFaster(t)

	admin = &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "share_perms_admin",
			Permissions: users.Permissions{Admin: true},
		},
	}
	if err := state.CreateUser(admin, ""); err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	adminFetched, err := state.GetUserByUsername("share_perms_admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	admin = &adminFetched

	sh := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			ShareLimits:       share.ShareLimits{SourceName: sourceName},
		},
		ShareColumns: share.ShareColumns{
			Hash: ownerPermsShareHash,
			Path: "/shared",
		},
		SourcePath: sourceRoot,
		UserID:     owner.ID,
		Version:    1,
	}
	sh.AllowCreate = true
	sh.AllowDelete = true
	sh.AllowModify = true
	if createErr := state.CreateShare(sh); createErr != nil {
		t.Fatalf("CreateShare: %v", createErr)
	}

	ownerFetched, err := state.GetUserByID(owner.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	full := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	ownerFetched.BackendScopes = []users.BackendScope{{
		Path: sourceRoot, Scope: "/", Permissions: full,
	}}
	ownerFetched.BackendSourcePermissions = map[string]users.SourceFilePermissions{sourceRoot: full}
	users.SyncBackendSourcePermissionsMap(&ownerFetched)
	if err := state.UpdateUser(&ownerFetched, "", "backendScopes", "backendSourcePermissions"); err != nil {
		t.Fatalf("UpdateUser owner scopes: %v", err)
	}
	return sourceRoot, sourceName, &ownerFetched, admin
}

func sharesPersistedEqual(a, b share.Share) bool {
	if a.ShareColumns != b.ShareColumns {
		return false
	}
	if a.UserID != b.UserID || a.SourcePath != b.SourcePath || a.PasswordHash != b.PasswordHash {
		return false
	}
	ab, err := json.Marshal(share.EditableFromShare(&a))
	if err != nil {
		return false
	}
	bb, err := json.Marshal(share.EditableFromShare(&b))
	if err != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

func shareBeforeAfter(t *testing.T, hash string, fn func()) {
	t.Helper()
	before, err := state.GetShare(hash)
	if err != nil {
		t.Fatalf("GetShare before: %v", err)
	}
	beforeDownloads := before.Downloads
	fn()
	after, err := state.GetShare(hash)
	if err != nil {
		t.Fatalf("GetShare after: %v", err)
	}
	if !sharesPersistedEqual(before, after) {
		t.Fatalf("share row mutated in DB:\nbefore=%+v\nafter=%+v", before, after)
	}
	if after.Downloads != beforeDownloads {
		t.Fatalf("share download counter changed: %d -> %d", beforeDownloads, after.Downloads)
	}
}

func publicShareContext(t *testing.T, hash, sourceName, relPath string) *Context {
	t.Helper()
	link, err := state.GetShare(hash)
	if err != nil {
		t.Fatalf("GetShare: %v", err)
	}
	owner, err := state.UserForShareOwner(link)
	if err != nil {
		t.Fatalf("UserForShareOwner: %v", err)
	}
	if !share.OwnerAllowsPublicShareAccess(&owner, &link, sourceName) {
		t.Fatal("owner access check failed in test setup")
	}
	share.ClampShareInPlace(&owner, &link, sourceName)
	return &Context{
		User: &users.User{
			FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
		},
		ShareUser: &owner,
		Share:     link,
		IndexPath: relPath,
	}
}

func adminStripOwnerFilePerms(t *testing.T, ownerID uint64, sourceRoot string) {
	t.Helper()
	fetched, err := state.GetUserByID(ownerID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	reduced := users.SourceFilePermissions{View: true, Download: false, Modify: false, Create: false, Delete: false}
	fetched.BackendScopes = []users.BackendScope{{
		Path:        sourceRoot,
		Scope:       "/shared",
		Permissions: reduced,
	}}
	fetched.BackendSourcePermissions = map[string]users.SourceFilePermissions{sourceRoot: reduced}
	users.SyncBackendSourcePermissionsMap(&fetched)
	if err := state.UpdateUser(&fetched, "", "backendScopes", "backendSourcePermissions"); err != nil {
		t.Fatalf("UpdateUser downgrade owner: %v", err)
	}
}

func TestPublicShare_afterOwnerDowngrade_downloadRefused(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	adminStripOwnerFilePerms(t, owner.ID, sourceRoot)

	shareBeforeAfter(t, ownerPermsShareHash, func() {
		d := publicShareContext(t, ownerPermsShareHash, sourceName, "")
		req := httptest.NewRequest(http.MethodGet, "/public/api/resources/download?hash="+ownerPermsShareHash+"&file=hello.txt", nil)
		rec := httptest.NewRecorder()
		status, err := publicDownloadHandler(rec, req, d)
		if status != http.StatusForbidden {
			t.Fatalf("expected forbidden, status=%d err=%v", status, err)
		}
	})
}

func TestPublicShare_afterOwnerDowngrade_deleteRefused(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	adminStripOwnerFilePerms(t, owner.ID, sourceRoot)

	shareBeforeAfter(t, ownerPermsShareHash, func() {
		d := publicShareContext(t, ownerPermsShareHash, sourceName, "hello.txt")
		req := httptest.NewRequest(http.MethodDelete, "/public/api/resources?hash="+ownerPermsShareHash, nil)
		rec := httptest.NewRecorder()
		status, err := publicDeleteHandler(rec, req, d)
		if status != http.StatusForbidden {
			t.Fatalf("expected forbidden, status=%d err=%v", status, err)
		}
	})
}

func TestPublicShare_afterOwnerDowngrade_uploadRefused(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	adminStripOwnerFilePerms(t, owner.ID, sourceRoot)

	createShare := ownerPermsShareHash + "_create"
	sh := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			ShareLimits:       share.ShareLimits{SourceName: sourceName},
		},
		ShareColumns: share.ShareColumns{Hash: createShare, Path: "/shared"},
		SourcePath:   sourceRoot,
		UserID:       owner.ID,
		Version:      1,
	}
	sh.AllowCreate = true
	if err := state.CreateShare(sh); err != nil {
		t.Fatalf("CreateShare create-capable: %v", err)
	}

	shareBeforeAfter(t, createShare, func() {
		d := publicShareContext(t, createShare, sourceName, "incoming.txt")
		req := httptest.NewRequest(http.MethodPost, "/public/api/resources?hash="+createShare, nil)
		rec := httptest.NewRecorder()
		status, err := publicUploadHandler(rec, req, d)
		if status != http.StatusForbidden {
			t.Fatalf("expected forbidden, status=%d err=%v", status, err)
		}
	})
}

func TestPublicShare_uploadTypeRefusedWhenOwnerLosesCreate(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	adminStripOwnerFilePerms(t, owner.ID, sourceRoot)

	uploadShare := ownerPermsShareHash + "_upload_type"
	sh := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "upload"},
			ShareLimits:       share.ShareLimits{SourceName: sourceName},
		},
		ShareColumns: share.ShareColumns{Hash: uploadShare, Path: "/shared"},
		SourcePath:   sourceRoot,
		UserID:       owner.ID,
		Version:      1,
	}
	sh.AllowCreate = true
	if err := state.CreateShare(sh); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}

	shareBeforeAfter(t, uploadShare, func() {
		d := publicShareContext(t, uploadShare, sourceName, "drop.dat")
		req := httptest.NewRequest(http.MethodPost, "/public/api/resources?hash="+uploadShare, nil)
		rec := httptest.NewRecorder()
		status, err := publicUploadHandler(rec, req, d)
		if status != http.StatusForbidden {
			t.Fatalf("upload share expected forbidden without create, status=%d err=%v", status, err)
		}
	})
}

func TestPublicShare_ownerDowngrade_scopeOffPathRefused(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	fetched, err := state.GetUserByID(owner.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	full := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	fetched.BackendScopes = []users.BackendScope{{
		Path: sourceRoot, Scope: "/other", Permissions: full,
	}}
	fetched.BackendSourcePermissions = map[string]users.SourceFilePermissions{sourceRoot: full}
	users.SyncBackendSourcePermissionsMap(&fetched)
	if err := state.UpdateUser(&fetched, "", "backendScopes", "backendSourcePermissions"); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	shareBeforeAfter(t, ownerPermsShareHash, func() {
		link, err := state.GetShare(ownerPermsShareHash)
		if err != nil {
			t.Fatalf("GetShare: %v", err)
		}
		ownerNow, err := state.UserForShareOwner(link)
		if err != nil {
			t.Fatalf("UserForShareOwner: %v", err)
		}
		if share.OwnerAllowsPublicShareAccess(&ownerNow, &link, sourceName) {
			t.Fatal("expected scope check to refuse share")
		}
		req := httptest.NewRequest(http.MethodGet, "/public/api/resources?hash="+ownerPermsShareHash+"&path=", nil)
		rec := httptest.NewRecorder()
		withHashFile(publicGetResourceHandler)(rec, req)
		if rec.Result().StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for out-of-scope share, got %d", rec.Result().StatusCode)
		}
	})
}

func TestPublicShare_middlewareRefusesOutOfScopeShare(t *testing.T) {
	sourceRoot, sourceName, owner, _ := setupOwnerPermsShareTest(t)
	_ = sourceName
	fetched, err := state.GetUserByID(owner.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	full := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	fetched.BackendScopes = []users.BackendScope{{
		Path: sourceRoot, Scope: "/other", Permissions: full,
	}}
	users.SyncBackendSourcePermissionsMap(&fetched)
	if err := state.UpdateUser(&fetched, "", "backendScopes", "backendSourcePermissions"); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources?hash="+ownerPermsShareHash+"&path=", nil)
	rec := httptest.NewRecorder()
	withHashFile(publicGetResourceHandler)(rec, req)
	if rec.Result().StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Result().StatusCode)
	}
}

func TestPublicShare_legitimateUseStillWorks(t *testing.T) {
	_, sourceName, _, _ := setupOwnerPermsShareTest(t)
	d := publicShareContext(t, ownerPermsShareHash, sourceName, "")
	req := httptest.NewRequest(http.MethodGet, "/public/api/resources/download?hash="+ownerPermsShareHash+"&file=hello.txt", nil)
	rec := httptest.NewRecorder()
	status, err := publicDownloadHandler(rec, req, d)
	if status != http.StatusOK && status != 0 {
		t.Fatalf("expected download OK, status=%d err=%v", status, err)
	}
	if rec.Body.Len() == 0 && status == 0 {
		t.Fatal("expected non-empty body")
	}
}

func TestPublicShare_clampedFlagsStillAllowDeleteWhenOwnerRetainsPermission(t *testing.T) {
	_, sourceName, _, _ := setupOwnerPermsShareTest(t)
	d := publicShareContext(t, ownerPermsShareHash, sourceName, "hello.txt")
	if !d.Share.AllowDelete {
		t.Fatal("expected delete to remain allowed when owner still has delete permission")
	}
	perms, err := effectiveFilePerms(d, sourceName)
	if err != nil {
		t.Fatalf("effectiveFilePerms: %v", err)
	}
	if !perms.Delete {
		t.Fatal("expected effective delete permission")
	}
}