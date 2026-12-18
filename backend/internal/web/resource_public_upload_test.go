package web

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	fberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func initPublicUploadHandlerTest(t *testing.T) {
	t.Helper()
	lockWebGlobals(t)
	users.SetSourceNameResolver(func(name string) (string, error) {
		if name == "srv" {
			return "/srv", nil
		}
		return "", fmt.Errorf("unknown source %s", name)
	})
	if settings.Config.Server.SourceMap == nil {
		settings.Config.Server.SourceMap = map[string]*settings.Source{}
	}
	settings.Config.Server.SourceMap["/srv"] = &settings.Source{Path: "/srv", Name: "srv"}
}

func publicUploadTestContext(perms users.SourceFilePermissions, info share.FrontendShareInfo) *Context {
	return &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{FrontendShareInfo: info},
			SourcePath:    "/srv",
		},
		ShareUser: &users.User{
			BackendScopes: []users.BackendScope{{Path: "/srv", Scope: "/", Permissions: perms}},
			BackendSourcePermissions: map[string]users.SourceFilePermissions{
				"/srv": perms,
			},
			Version: users.SourcePermissionsMigrationVersion,
		},
	}
}

func TestPublicUploadHandlerDeniesOverrideWhenReplacementsDisallowed(t *testing.T) {
	initPublicUploadHandlerTest(t)
	full := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	d := publicUploadTestContext(full, share.FrontendShareInfo{
		ShareType:         "upload",
		AllowCreate:       true,
		AllowReplacements: false,
	})

	for _, query := range []string{"override=true", "action=override"} {
		req := httptest.NewRequest(http.MethodPost, "/public/api/resources?"+query, nil)
		status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
		if status != http.StatusForbidden {
			t.Fatalf("query %q: expected 403, got %d", query, status)
		}
		if !errors.Is(err, fberrors.ErrShareReplaceNotAllowed) {
			t.Fatalf("query %q: unexpected err: %v", query, err)
		}
	}
}

func TestPublicUploadHandlerDeniesOverrideWhenOwnerLacksModify(t *testing.T) {
	initPublicUploadHandlerTest(t)
	noModify := users.SourceFilePermissions{View: true, Download: true, Modify: false, Create: true, Delete: true}
	d := publicUploadTestContext(noModify, share.FrontendShareInfo{
		ShareType:         "upload",
		AllowCreate:       true,
		AllowReplacements: true,
	})
	share.ClampShareInPlace(d.ShareUser, &d.Share, "srv")
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 when owner lacks modify, got %d", status)
	}
	if !errors.Is(err, fberrors.ErrShareReplaceNotAllowed) {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestPublicUploadHandlerDeniesOverrideWhenPersistedShareClampedAllowReplacements(t *testing.T) {
	setupTestEnv(t)
	indexing.SetTestIndex("srv", "/srv")
	t.Cleanup(func() { indexing.ClearTestIndices() })

	perms := users.SourceFilePermissions{
		View: true, Download: true, Modify: false, Create: true, Delete: true,
	}
	shareScope := users.BackendScope{Path: "/srv", Scope: "/", Permissions: perms}
	user := users.User{
		FrontendUser: users.FrontendUser{
			Username:    "upload_share_no_modify",
			Permissions: users.Permissions{Share: true},
		},
		BackendScopes:            []users.BackendScope{shareScope},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/srv": perms},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	if err := state.CreateUser(&user, ""); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	gotUser, err := state.GetUserByUsername("upload_share_no_modify")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}

	status, err := postUploadShareCreate(t, &gotUser, true)
	if status != http.StatusOK {
		t.Fatalf("expected 200 creating upload share, got status=%d err=%v", status, err)
	}

	shares, err := state.GetSharesByUserID(gotUser.ID)
	if err != nil {
		t.Fatalf("GetSharesByUserID: %v", err)
	}
	if len(shares) != 1 {
		t.Fatalf("expected 1 share, got %d", len(shares))
	}
	stored := shares[0]
	if stored.AllowReplacements {
		t.Fatal("expected persisted allowReplacements clamped to false without owner modify")
	}
	share.ClampShareInPlace(&gotUser, &stored, "srv")

	d := &Context{Share: stored, ShareUser: &gotUser}
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, err = publicUploadHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 on override for clamped share, got %d", status)
	}
	if !errors.Is(err, fberrors.ErrShareReplaceNotAllowed) {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestPublicUploadHandlerDeniesUploadWhenOwnerLacksCreate(t *testing.T) {
	initPublicUploadHandlerTest(t)
	noCreate := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: false, Delete: true}
	d := publicUploadTestContext(noCreate, share.FrontendShareInfo{
		ShareType:   "upload",
		AllowCreate: false,
	})
	// Simulates d.Share after withHashFileHelper's ClampShareInPlace when the owner lacks create.
	d.Share.AllowCreate = false
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources", nil)
	status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 when owner lacks create, got %d", status)
	}
	if !errors.Is(err, fberrors.ErrUploadNotAllowed) {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestPublicUploadHandlerAllowsLegacyUploadShareWhenOwnerHasCreate(t *testing.T) {
	root, user := setupUploadHTTPTest(t)
	body := []byte("legacy-public-upload")
	d := &Context{
		User: &users.User{
			FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
		},
		ShareUser: user,
		Share: share.Share{
			SourcePath: root,
			ShareColumns: share.ShareColumns{
				Hash: "legacy-upload-hash",
				Path: "/",
			},
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:   "upload",
					AllowCreate: false,
				},
			},
		},
		IndexPath: "/legacy.txt",
	}
	share.ClampShareInPlace(user, &d.Share, "uploads")
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources", bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Set("X-File-Upload-Session", "legacy-upload-session")
	req.Header.Set("X-File-Total-Size", strconv.Itoa(len(body)))
	rec := httptest.NewRecorder()
	status, err := publicUploadHandler(rec, req, d)
	if status != http.StatusOK || err != nil {
		t.Fatalf("expected legacy upload share to accept file, status=%d err=%v", status, err)
	}
	got, readErr := os.ReadFile(filepath.Join(root, "legacy.txt"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("file contents mismatch: got %q", got)
	}
}

func TestPublicUploadHandlerAllowsOverrideQueryWhenReplacementsAllowed(t *testing.T) {
	initPublicUploadHandlerTest(t)
	full := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	d := publicUploadTestContext(full, share.FrontendShareInfo{
		ShareType:         "upload",
		AllowCreate:       true,
		AllowReplacements: true,
	})
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, _ := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status == http.StatusForbidden {
		t.Fatal("expected override guard not to forbid when AllowReplacements is true")
	}
}
