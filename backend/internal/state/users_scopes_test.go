package state

import (
	"slices"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestUpdateUserScopesKeepsUnconfiguredSourceScope(t *testing.T) {
	initSidebarLinkTestDB(t)
	const removedPath = "/srv/removed-from-config"

	u := &users.User{
		FrontendUser: users.FrontendUser{
			Username: "scope-user",
			FrontendScopes: []users.FrontendScope{
				{Name: "exclude", Scope: "/"},
				{Name: "include", Scope: "/"},
			},
		},
	}
	if err := CreateUser(u, "password"); err != nil {
		t.Fatal(err)
	}
	stored, err := GetUserByUsername("scope-user")
	if err != nil {
		t.Fatal(err)
	}
	stored.BackendScopes = append(stored.BackendScopes, users.BackendScope{
		Path:        removedPath,
		Scope:       "/kept",
		Permissions: users.SourceFilePermissions{View: true, Configured: true},
	})
	if err = UpdateUser(&stored, "", "backendScopes"); err != nil {
		t.Fatal(err)
	}

	edit, err := GetUserByUsername("scope-user")
	if err != nil {
		t.Fatal(err)
	}
	edit.FrontendScopes = []users.FrontendScope{{Name: "exclude", Scope: "/"}}
	if err = UpdateUser(&edit, "", "scopes"); err != nil {
		t.Fatal(err)
	}

	loaded, err := GetUserByUsername("scope-user")
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(loaded.BackendScopes))
	for _, scope := range loaded.BackendScopes {
		paths = append(paths, scope.Path)
	}
	includeInfo, ok := users.ResolveSourceKey("include")
	if !ok {
		t.Fatal("include source not configured")
	}
	if slices.Contains(paths, includeInfo.Path) {
		t.Fatalf("include should be removed by the edit: %v", paths)
	}
	i := slices.IndexFunc(loaded.BackendScopes, func(s users.BackendScope) bool { return s.Path == removedPath })
	if i < 0 {
		t.Fatalf("scope for a source missing from the config was dropped: %v", paths)
	}
	if loaded.BackendScopes[i].Scope != "/kept" || !loaded.BackendScopes[i].Permissions.View {
		t.Fatalf("unconfigured scope changed: %#v", loaded.BackendScopes[i])
	}
}

func TestUpdateUserScopesKeepsDeclineWhileSourceIsNotDefault(t *testing.T) {
	initSidebarLinkTestDB(t)
	include, ok := users.ResolveSourceKey("include")
	if !ok {
		t.Fatal("include source not configured")
	}
	src := settings.Config.Server.SourceMap[include.Path]

	u := &users.User{
		FrontendUser: users.FrontendUser{
			Username:       "scope-user",
			FrontendScopes: []users.FrontendScope{{Name: "exclude", Scope: "/"}, {Name: "include", Scope: "/"}},
		},
	}
	if err := CreateUser(u, "password"); err != nil {
		t.Fatal(err)
	}
	editScopes := func(scope string) {
		t.Helper()
		edit, err := GetUserByUsername("scope-user")
		if err != nil {
			t.Fatal(err)
		}
		edit.FrontendScopes = []users.FrontendScope{{Name: "exclude", Scope: scope}}
		if err = UpdateUser(&edit, "", "scopes"); err != nil {
			t.Fatal(err)
		}
	}
	editScopes("/")

	src.Config.DefaultEnabled = false
	editScopes("/other")
	src.Config.DefaultEnabled = true

	loaded, err := GetUserByUsername("scope-user")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(loaded.DeclinedDefaultSources, include.Path) {
		t.Fatalf("decline for include was dropped: %v", loaded.DeclinedDefaultSources)
	}
}
