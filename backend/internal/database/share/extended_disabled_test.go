package share

import (
	"fmt"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func stubSourceForDisabledTests(t *testing.T) {
	t.Helper()
	oldMap := settings.Config.Server.SourceMap
	oldName := settings.Config.Server.NameToSource
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		"/default": {Name: "default", Path: "/default"},
	}
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"default": {Name: "default", Path: "/default"},
	}
	t.Cleanup(func() {
		settings.Config.Server.SourceMap = oldMap
		settings.Config.Server.NameToSource = oldName
	})
}

func enabledShareOwner(userID uint64) *users.User {
	perms := users.SourceFilePermissions{View: true, Download: true, Modify: true, Create: true, Delete: true}
	return &users.User{
		ID: userID,
		FrontendUser: users.FrontendUser{
			Permissions: users.Permissions{Share: true},
		},
		BackendScopes: []users.BackendScope{
			{Path: "/default", Scope: "/", Permissions: perms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{"/default": perms},
		Version:                  users.SourcePermissionsMigrationVersion,
	}
}

func TestShareIsDisabledWhenExpired(t *testing.T) {
	stubSourceForDisabledTests(t)
	initPermissionsTestSources(t)
	SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		return enabledShareOwner(userID), nil
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	past := time.Now().Add(-time.Hour).Unix()
	future := time.Now().Add(time.Hour).Unix()
	const ownerID uint64 = 7

	kept := &Share{
		ShareSettings: ShareSettings{
			FrontendShareInfo: FrontendShareInfo{KeepAfterExpiration: true},
		},
		ShareColumns: ShareColumns{Expire: past, Hash: "h1", Path: "/"},
		SourcePath:   "/default",
		UserID:       ownerID,
	}
	if !kept.IsDisabled() {
		t.Fatal("expired share must be disabled even when kept after expiration")
	}

	active := &Share{
		ShareColumns: ShareColumns{Expire: future, Hash: "h2", Path: "/"},
		SourcePath:   "/default",
		UserID:       ownerID,
	}
	if active.IsDisabled() {
		t.Fatal("non-expired share must not be disabled")
	}

	permanent := &Share{
		ShareColumns: ShareColumns{Expire: 0, Hash: "h3", Path: "/"},
		SourcePath:   "/default",
		UserID:       ownerID,
	}
	if permanent.IsDisabled() {
		t.Fatal("permanent share must not be disabled")
	}
}

func TestShareIsDisabledWhenOwnerLacksSharePermission(t *testing.T) {
	stubSourceForDisabledTests(t)
	initPermissionsTestSources(t)
	SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		u := enabledShareOwner(userID)
		u.Permissions.Share = false
		return u, nil
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{
		ShareColumns: ShareColumns{Expire: 0, Hash: "h", Path: "/"},
		SourcePath:   "/default",
		UserID:       42,
	}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner lacks Share permission")
	}
}

func TestShareIsDisabledWhenOwnerMissing(t *testing.T) {
	SetOwnerUserResolver(func(uint64) (*users.User, error) {
		return nil, fmt.Errorf("user not found")
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{ShareColumns: ShareColumns{Expire: 0, Hash: "h"}, UserID: 42}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner cannot be resolved")
	}
}

func TestShareIsDisabledWhenOwnerResolverUnset(t *testing.T) {
	SetOwnerUserResolver(nil)
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{ShareColumns: ShareColumns{Expire: 0, Hash: "h"}, UserID: 1}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner resolver is not configured")
	}
}

func TestShareIsDisabledWhenSourceUnresolved(t *testing.T) {
	stubSourceForDisabledTests(t)
	initPermissionsTestSources(t)
	SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		return enabledShareOwner(userID), nil
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{
		ShareColumns: ShareColumns{Expire: 0, Hash: "h", Path: "/"},
		SourcePath:   "/removed-source",
		UserID:       1,
	}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when source cannot be resolved")
	}
}