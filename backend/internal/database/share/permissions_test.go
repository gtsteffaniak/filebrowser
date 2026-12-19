package share

import (
	"errors"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	fberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func initPermissionsTestSources(t *testing.T) {
	t.Helper()
	users.SetSourceNameResolver(func(name string) (string, error) {
		if name == "default" {
			return "/default", nil
		}
		return "", nil
	})
}

func fullPerms() users.SourceFilePermissions {
	return users.SourceFilePermissions{
		View: true, Download: true, Modify: true, Create: true, Delete: true,
	}
}

func TestEffectiveFilePermissionsUsesUserSourcePerms(t *testing.T) {
	initPermissionsTestSources(t)

	userPerms := fullPerms()
	user := &users.User{
		FrontendUser: users.FrontendUser{Username: "alice"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: userPerms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			"/default": userPerms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}

	got, err := EffectiveFilePermissions(user, nil, "default")
	if err != nil {
		t.Fatalf("EffectiveFilePermissions: %v", err)
	}
	if got != userPerms {
		t.Fatalf("EffectiveFilePermissions = %+v, want %+v", got, userPerms)
	}
}

func TestShareFilePermissions(t *testing.T) {
	t.Parallel()
	link := Share{ShareColumns: ShareColumns{Hash: "abc"}}
	link.DisableFileViewer = true
	link.DisableDownload = true
	link.AllowModify = true
	link.AllowDelete = false
	link.AllowCreate = true
	got := link.FilePermissions()
	want := users.SourceFilePermissions{
		View: false, Download: false, Modify: true, Delete: false, Create: true,
	}
	if got != want {
		t.Fatalf("FilePermissions = %+v, want %+v", got, want)
	}
}

func TestClampShareEditable(t *testing.T) {
	t.Parallel()
	ownerPerms := users.SourceFilePermissions{
		View: true, Download: false, Modify: false, Create: true, Delete: false,
	}
	editable := ShareEditable{}
	editable.AllowModify = true
	editable.AllowCreate = true
	editable.AllowDelete = true
	editable.DisableDownload = false
	editable.DisableFileViewer = false
	editable.EnableOnlyOffice = true

	if err := ClampShareEditable(ownerPerms, &editable); err != nil {
		t.Fatalf("ClampShareEditable: %v", err)
	}

	if editable.AllowModify {
		t.Fatal("expected AllowModify clamped to false")
	}
	if !editable.DisableDownload {
		t.Fatal("expected DisableDownload forced true when owner lacks download")
	}
	if editable.AllowCreate != true {
		t.Fatal("expected AllowCreate to remain true")
	}
	if editable.AllowDelete {
		t.Fatal("expected AllowDelete clamped to false")
	}

	noView := users.SourceFilePermissions{View: false, Download: true, Modify: true, Create: true, Delete: true}
	editable2 := ShareEditable{FrontendShareInfo: FrontendShareInfo{EnableOnlyOffice: true}}
	if err := ClampShareEditable(noView, &editable2); err != nil {
		t.Fatalf("ClampShareEditable: %v", err)
	}
	if !editable2.DisableFileViewer {
		t.Fatal("expected DisableFileViewer when owner lacks view")
	}
	if editable2.EnableOnlyOffice {
		t.Fatal("expected EnableOnlyOffice false when owner lacks view")
	}
}

func TestClampShareToOwnerNeverWidens(t *testing.T) {
	initPermissionsTestSources(t)

	stored := Share{ShareColumns: ShareColumns{Hash: "h", Path: "/"}}
	stored.AllowModify = true
	stored.AllowDelete = true
	stored.AllowCreate = true

	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: users.SourceFilePermissions{View: true, Download: true, Modify: false, Create: false, Delete: false}},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			"/default": {View: true, Download: true, Modify: false, Create: false, Delete: false},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}

	got := ClampShareToOwner(owner, &stored, "default")
	if got.Modify || got.Delete || got.Create {
		t.Fatalf("clamp widened or kept disallowed flags: %+v", got)
	}
	if !got.View || !got.Download {
		t.Fatalf("expected view+download retained: %+v", got)
	}
}

func TestEffectiveFilePermissionsOwnerDowngradeRefusesActions(t *testing.T) {
	initPermissionsTestSources(t)

	link := &Share{ShareColumns: ShareColumns{Hash: "h", Path: "/docs"}}
	link.AllowModify = true
	link.AllowDelete = true
	link.AllowCreate = true

	cases := []struct {
		name    string
		owner   users.SourceFilePermissions
		check   func(users.SourceFilePermissions) bool
	}{
		{"download", users.SourceFilePermissions{View: true, Download: false, Modify: true, Create: true, Delete: true}, func(p users.SourceFilePermissions) bool { return !p.Download }},
		{"modify", users.SourceFilePermissions{View: true, Download: true, Modify: false, Create: true, Delete: true}, func(p users.SourceFilePermissions) bool { return !p.Modify }},
		{"create", users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: false, Delete: true}, func(p users.SourceFilePermissions) bool { return !p.Create }},
		{"delete", users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: false}, func(p users.SourceFilePermissions) bool { return !p.Delete }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			owner := &users.User{
				FrontendUser: users.FrontendUser{Username: "owner"},
				BackendScopes: []users.BackendScope{
					{Path: "/default", Scope: "/", Permissions: tc.owner},
				},
				BackendSourcePermissions: map[string]users.SourceFilePermissions{
					"/default": tc.owner,
				},
				Version: users.SourcePermissionsMigrationVersion,
			}
			got, err := EffectiveFilePermissions(owner, link, "default")
			if err != nil {
				t.Fatalf("EffectiveFilePermissions: %v", err)
			}
			if !tc.check(got) {
				t.Fatalf("expected %s denied, got %+v", tc.name, got)
			}
		})
	}
}

func TestShareIsDisabled_scopeMovedOffPath(t *testing.T) {
	initPermissionsTestSources(t)

	link := &Share{
		ShareColumns: ShareColumns{Hash: "h", Path: "/team/a/share"},
		SourcePath:   "/default",
		UserID:       1,
	}
	owner := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username:    "owner",
			Permissions: users.Permissions{Share: true},
		},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/team/b", Permissions: fullPerms()},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/default": fullPerms()},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	SetOwnerUserResolver(func(uint64) (*users.User, error) { return owner, nil })
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	// GetSourceName resolves via settings; patch NameToSource for this test.
	old := settings.Config.Server.NameToSource
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"default": {Name: "default", Path: "/default"},
	}
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		"/default": {Name: "default", Path: "/default"},
	}
	t.Cleanup(func() {
		settings.Config.Server.NameToSource = old
	})

	if !link.IsDisabled() {
		t.Fatal("share must be disabled when link path is outside owner scope")
	}
}

func TestOwnerAllowsPublicShareAccess_scopeMovedOffPath(t *testing.T) {
	initPermissionsTestSources(t)

	link := &Share{ShareColumns: ShareColumns{Hash: "h", Path: "/team/a/share"}}
	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/team/b", Permissions: fullPerms()},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/default": fullPerms()},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	if OwnerAllowsPublicShareAccess(owner, link, "default") {
		t.Fatal("expected share refused when link path outside owner scope")
	}
}

func TestOwnerAllowsPublicShareAccess_widenedScopeUnchanged(t *testing.T) {
	initPermissionsTestSources(t)

	link := &Share{ShareColumns: ShareColumns{Hash: "h", Path: "/team/a/share"}}
	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: fullPerms()},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/default": fullPerms()},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	if !OwnerAllowsPublicShareAccess(owner, link, "default") {
		t.Fatal("expected widened scope to allow existing share path")
	}
}

func TestClampShareInPlace_preservesReplacementsWhenShareModifyFalseButOwnerHasModify(t *testing.T) {
	initPermissionsTestSources(t)

	link := Share{ShareColumns: ShareColumns{Hash: "h", Path: "/"}}
	link.ShareType = "upload"
	link.AllowModify = false
	link.AllowCreate = true
	link.AllowReplacements = true

	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: users.SourceFilePermissions{
				View: true, Download: true, Modify: true, Create: true, Delete: false,
			}},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			"/default": {View: true, Download: true, Modify: true, Create: true, Delete: false},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	ClampShareInPlace(owner, &link, "default")
	if !link.AllowReplacements {
		t.Fatal("expected AllowReplacements to remain when owner still has modify")
	}
}

func TestClampShareInPlace_uploadBaselineCreateBeforeOwnerClamp(t *testing.T) {
	initPermissionsTestSources(t)

	link := Share{ShareColumns: ShareColumns{Hash: "h", Path: "/"}}
	link.ShareType = "upload"
	link.AllowCreate = false

	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: fullPerms()},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/default": fullPerms()},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	ClampShareInPlace(owner, &link, "default")
	if !link.AllowCreate {
		t.Fatal("expected upload share to allow create when owner retains create")
	}
}

func TestClampShareInPlace_adminUploadShareGetsCreateBaseline(t *testing.T) {
	initPermissionsTestSources(t)

	link := Share{ShareColumns: ShareColumns{Hash: "h", Path: "/"}}
	link.ShareType = "upload"
	link.AllowCreate = false

	admin := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "admin",
			Permissions: users.Permissions{Admin: true},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	ClampShareInPlace(admin, &link, "default")
	if !link.AllowCreate {
		t.Fatal("expected admin-owned upload share request copy to allow create")
	}
}

func TestClampShareInPlace_clearsReplacementsWhenModifyLost(t *testing.T) {
	initPermissionsTestSources(t)

	link := Share{ShareColumns: ShareColumns{Hash: "h", Path: "/"}}
	link.AllowModify = true
	link.AllowCreate = true
	link.AllowReplacements = true

	owner := &users.User{
		FrontendUser: users.FrontendUser{Username: "owner"},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: users.SourceFilePermissions{
				View: true, Download: true, Modify: false, Create: true, Delete: false,
			}},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			"/default": {View: true, Download: true, Modify: false, Create: true, Delete: false},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	ClampShareInPlace(owner, &link, "default")
	if link.AllowReplacements {
		t.Fatal("expected AllowReplacements false when owner lacks modify")
	}
	if !link.AllowCreate {
		t.Fatal("expected AllowCreate to remain true")
	}
}

func TestClampShareToOwner_adminUnchanged(t *testing.T) {
	initPermissionsTestSources(t)

	link := &Share{ShareColumns: ShareColumns{Hash: "h", Path: "/any"}}
	link.AllowDelete = true
	link.AllowCreate = true
	link.DisableDownload = false

	admin := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "admin",
			Permissions: users.Permissions{Admin: true},
		},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/tiny", Permissions: users.DenyAllSourceFilePermissions()},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	got := ClampShareToOwner(admin, link, "default")
	want := link.FilePermissions()
	if got != want {
		t.Fatalf("admin clamp changed share perms: got %+v want %+v", got, want)
	}
}

func TestClampShareEditable_clearsAllowReplacementsWithoutModify(t *testing.T) {
	t.Parallel()
	ownerPerms := users.SourceFilePermissions{
		View: true, Download: true, Modify: false, Create: true, Delete: true,
	}
	editable := ShareEditable{
		FrontendShareInfo: FrontendShareInfo{
			ShareType:         "normal",
			AllowReplacements: true,
		},
	}
	if err := ClampShareEditable(ownerPerms, &editable); err != nil {
		t.Fatalf("ClampShareEditable: %v", err)
	}
	if editable.AllowReplacements {
		t.Fatal("expected AllowReplacements clamped to false without owner Modify")
	}
}

func TestClampShareEditable_uploadShareWithoutCreate(t *testing.T) {
	t.Parallel()
	ownerPerms := users.SourceFilePermissions{
		View: true, Download: true, Modify: true, Create: false, Delete: true,
	}
	editable := ShareEditable{
		FrontendShareInfo: FrontendShareInfo{ShareType: "upload"},
	}
	err := ClampShareEditable(ownerPerms, &editable)
	if !errors.Is(err, fberrors.ErrShareOwnerLacksCreate) {
		t.Fatalf("expected ErrShareOwnerLacksCreate, got %v", err)
	}
}