package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	fberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func setupShareClampUploadUser(t *testing.T, create bool) *users.User {
	t.Helper()
	setupTestEnv(t)
	indexing.SetTestIndex("srv", "/srv")
	t.Cleanup(func() { indexing.ClearTestIndices() })

	perms := users.SourceFilePermissions{
		View: true, Download: true, Modify: true, Create: create, Delete: true,
	}
	shareScope := users.BackendScope{Path: "/srv", Scope: "/", Permissions: perms}
	u := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "upload_share_owner",
			Permissions: users.Permissions{Share: true},
		},
		BackendScopes:            []users.BackendScope{shareScope},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/srv": perms},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	if err := state.CreateUser(u, ""); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	got, err := state.GetUserByUsername("upload_share_owner")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	return &got
}

func postUploadShareCreate(t *testing.T, user *users.User, allowReplacements bool) (int, error) {
	t.Helper()
	raw, err := json.Marshal(share.SharePostBody{
		ShareEditable: share.ShareEditable{
			FrontendShareInfo: share.FrontendShareInfo{
				ShareType:         "upload",
				AllowReplacements: allowReplacements,
			},
			ShareLimits: share.ShareLimits{SourceName: "srv"},
		},
		Path: "/",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/share", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	return sharePostHandler(rec, req, &Context{User: user})
}

func postUploadShareUpdate(t *testing.T, user *users.User, hash string) (int, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]interface{}{
		"hash":              hash,
		"shareType":         "upload",
		"allowReplacements": true,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/share", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	return sharePostHandler(rec, req, &Context{User: user})
}

func TestSharePostCreateUploadShare_403WhenOwnerLacksCreate(t *testing.T) {
	user := setupShareClampUploadUser(t, false)

	status, err := postUploadShareCreate(t, user, true)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403, got status=%d err=%v", status, err)
	}
	if !errors.Is(err, fberrors.ErrShareOwnerLacksCreate) {
		t.Fatalf("expected ErrShareOwnerLacksCreate, got %v", err)
	}
}

func TestSharePostCreateUploadShare_OKWhenOwnerHasCreate(t *testing.T) {
	user := setupShareClampUploadUser(t, true)

	status, err := postUploadShareCreate(t, user, true)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got status=%d err=%v", status, err)
	}
}

func TestSharePostCreateUploadShare_AdminNormalizesAllowCreate(t *testing.T) {
	_, _, admin := setupShareAuthTestUsers(t)
	indexing.SetTestIndex("srv", "/srv")
	t.Cleanup(func() { indexing.ClearTestIndices() })

	status, err := postUploadShareCreate(t, admin, false)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got status=%d err=%v", status, err)
	}

	shares, err := state.GetSharesByUserID(admin.ID)
	if err != nil {
		t.Fatalf("GetSharesByUserID: %v", err)
	}
	if len(shares) != 1 {
		t.Fatalf("expected 1 share, got %d", len(shares))
	}
	if !shares[0].AllowCreate {
		t.Fatal("expected admin upload share to normalize allowCreate to true")
	}
}

func TestSharePostUpdateToUploadShare_403WhenOwnerLacksCreate(t *testing.T) {
	user := setupShareClampUploadUser(t, false)

	normal := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			ShareLimits:       share.ShareLimits{SourceName: "srv"},
		},
		ShareColumns: share.ShareColumns{
			Hash: "clamp_upload_update_test",
			Path: "/",
		},
		SourcePath: "/srv",
		UserID:     user.ID,
		Version:    1,
	}
	if err := state.CreateShare(normal); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}

	status, err := postUploadShareUpdate(t, user, "clamp_upload_update_test")
	if status != http.StatusForbidden {
		t.Fatalf("expected 403, got status=%d err=%v", status, err)
	}
	if !errors.Is(err, fberrors.ErrShareOwnerLacksCreate) {
		t.Fatalf("expected ErrShareOwnerLacksCreate, got %v", err)
	}
}