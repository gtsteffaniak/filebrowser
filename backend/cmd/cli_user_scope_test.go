package cmd

import (
	"bytes"
	"slices"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createScopeTestUser creates user graham with every defaultEnabled source and returns the database path.
func createScopeTestUser(t *testing.T) string {
	t.Helper()
	dbPath := setupCLIUserTest(t)
	user := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "graham",
			LoginMethod: users.LoginMethodPassword,
		},
	}
	require.NoError(t, state.CreateUser(user, "secret-password"))
	loaded, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	require.Len(t, loaded.GetFrontendScopes(), 3, "every defaultEnabled source")
	return dbPath
}

func frontendScopeFor(t *testing.T, username, sourceName string) (users.FrontendScope, bool) {
	t.Helper()
	user, err := state.GetUserByUsername(username)
	require.NoError(t, err)
	for _, s := range user.GetFrontendScopes() {
		if s.Name == sourceName {
			return s, true
		}
	}
	return users.FrontendScope{}, false
}

func sourcePath(t *testing.T, name string) string {
	t.Helper()
	info, ok := users.ResolveSourceKey(name)
	require.True(t, ok)
	return info.Path
}

func TestParseUserScopeCommands(t *testing.T) {
	cli := freshCLI()
	parser := newCLIParser(t, &cli)
	ctx, err := parser.Parse([]string{"user", "scope", "set", "alice", "--source", "Media", "--scope", "/shared", "--permissions", "view,download"})
	require.NoError(t, err)
	assert.Equal(t, "user scope set <username>", ctx.Command())
	assert.Equal(t, "alice", cli.User.Scope.Set.Username)
	assert.Equal(t, "Media", cli.User.Scope.Set.Source)
	assert.Equal(t, "/shared", cli.User.Scope.Set.Scope)
	assert.Equal(t, []string{"view", "download"}, cli.User.Scope.Set.Permissions)

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	ctx, err = parser.Parse([]string{"user", "scope", "set", "alice", "-s", "Media"})
	require.NoError(t, err)
	assert.Equal(t, "user scope set <username>", ctx.Command())
	assert.Nil(t, cli.User.Scope.Set.Permissions)

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	ctx, err = parser.Parse([]string{"user", "scope", "remove", "alice", "--source", "Media"})
	require.NoError(t, err)
	assert.Equal(t, "user scope remove <username>", ctx.Command())

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	ctx, err = parser.Parse([]string{"user", "scope", "list", "alice"})
	require.NoError(t, err)
	assert.Equal(t, "user scope list <username>", ctx.Command())

	cli = freshCLI()
	parser = newCLIParser(t, &cli)
	_, err = parser.Parse([]string{"user", "scope", "remove", "alice"})
	require.Error(t, err, "--source is required")
}

func TestSetUserScopeChangesExistingGrant(t *testing.T) {
	createScopeTestUser(t)
	before, ok := frontendScopeFor(t, "graham", "access")
	require.True(t, ok)

	perms, err := settings.SourceFilePermissionsFromFlags([]string{"view"})
	require.NoError(t, err)
	require.NoError(t, setUserScope("graham", "docker", "myfolder/", &perms))

	got, ok := frontendScopeFor(t, "graham", "docker")
	require.True(t, ok)
	assert.Equal(t, "/myfolder", got.Scope)
	assert.Equal(t, []string{"view"}, settings.GrantedSourcePermissionFlags(*got.Permissions))

	untouched, ok := frontendScopeFor(t, "graham", "access")
	require.True(t, ok)
	assert.Equal(t, before, untouched)
}

func TestSetUserScopeKeepsUnspecifiedFields(t *testing.T) {
	createScopeTestUser(t)
	perms, err := settings.SourceFilePermissionsFromFlags([]string{"view", "delete"})
	require.NoError(t, err)
	require.NoError(t, setUserScope("graham", "docker", "/myfolder", &perms))

	require.NoError(t, setUserScope("graham", "docker", "", nil))
	got, ok := frontendScopeFor(t, "graham", "docker")
	require.True(t, ok)
	assert.Equal(t, "/myfolder", got.Scope)
	assert.Equal(t, []string{"view", "delete"}, settings.GrantedSourcePermissionFlags(*got.Permissions))

	none, err := settings.SourceFilePermissionsFromFlags([]string{"none"})
	require.NoError(t, err)
	require.NoError(t, setUserScope("graham", "docker", "", &none))
	got, ok = frontendScopeFor(t, "graham", "docker")
	require.True(t, ok)
	assert.Empty(t, settings.GrantedSourcePermissionFlags(*got.Permissions))
}

func TestRemoveUserScopeSurvivesRestart(t *testing.T) {
	dbPath := createScopeTestUser(t)
	dockerPath := sourcePath(t, "docker")

	require.NoError(t, removeUserScope("graham", "docker"))

	require.NoError(t, state.Close())
	_, _, err := state.Open(dbPath)
	require.NoError(t, err)
	validateUserInfo(false)

	user, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	assert.Contains(t, user.DeclinedDefaultSources, dockerPath)
	assert.False(t, slices.ContainsFunc(user.BackendScopes, func(s users.BackendScope) bool { return s.Path == dockerPath }),
		"startup must not re-add a removed defaultEnabled source")
	assert.Len(t, user.BackendScopes, 2)
}

func TestSetUserScopeNewGrantUsesSourceDefaults(t *testing.T) {
	createScopeTestUser(t)
	require.NoError(t, removeUserScope("graham", "docker"))

	require.NoError(t, setUserScope("graham", sourcePath(t, "docker"), "", nil))

	got, ok := frontendScopeFor(t, "graham", "docker")
	require.True(t, ok)
	assert.Equal(t, "/", got.Scope)
	assert.Equal(t,
		settings.GrantedSourcePermissionFlags(settings.DefaultSourceFilePermissions()),
		settings.GrantedSourcePermissionFlags(*got.Permissions))

	user, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	assert.Empty(t, user.DeclinedDefaultSources)
}

func TestUserScopeCommandErrors(t *testing.T) {
	createScopeTestUser(t)

	require.ErrorContains(t, setUserScope("nobody", "docker", "", nil), "not found")
	require.ErrorContains(t, setUserScope("graham", "missing", "", nil), "invalid source name")
	require.ErrorContains(t, setUserScope("graham", "docker", "../outside", nil), "invalid --scope")

	require.NoError(t, removeUserScope("graham", "docker"))
	require.ErrorContains(t, removeUserScope("graham", "docker"), "no access")
	require.NoError(t, removeUserScope("graham", "playwright + files"))
	require.ErrorContains(t, removeUserScope("graham", "access"), "only source")
	_, ok := frontendScopeFor(t, "graham", "access")
	assert.True(t, ok)
}

func TestListUserScopes(t *testing.T) {
	createScopeTestUser(t)
	perms, err := settings.SourceFilePermissionsFromFlags([]string{"view", "download"})
	require.NoError(t, err)
	require.NoError(t, setUserScope("graham", "docker", "/myfolder", &perms))

	var out bytes.Buffer
	require.NoError(t, listUserScopes(&out, "graham"))
	assert.Contains(t, out.String(), "SOURCE")
	assert.Regexp(t, `(?m)^docker\s+/myfolder\s+view,download$`, out.String())
	assert.Regexp(t, `(?m)^access\s+/\s+`, out.String())

	require.ErrorContains(t, listUserScopes(&out, "nobody"), "not found")
}

func TestSetUserScopeKeepsUnmergedDefaultSource(t *testing.T) {
	createScopeTestUser(t)
	dockerPath := sourcePath(t, "docker")

	user, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	user.BackendScopes = slices.DeleteFunc(user.BackendScopes, func(s users.BackendScope) bool { return s.Path == dockerPath })
	require.NoError(t, state.UpdateUser(&user, "", "backendScopes"))
	_, ok := frontendScopeFor(t, "graham", "docker")
	require.False(t, ok, "fixture: docker stands in for a defaultEnabled source added after the user was saved")

	var out bytes.Buffer
	require.NoError(t, listUserScopes(&out, "graham"))
	assert.Regexp(t, `(?m)^docker\s+/\s+`, out.String(), "list shows the source startup would merge")

	require.NoError(t, setUserScope("graham", "access", "/shared", nil))

	updated, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	assert.NotContains(t, updated.DeclinedDefaultSources, dockerPath)
	got, ok := frontendScopeFor(t, "graham", "docker")
	require.True(t, ok, "a CLI edit must not decline a defaultEnabled source it never removed")
	assert.Equal(t,
		settings.GrantedSourcePermissionFlags(settings.DefaultSourceFilePermissions()),
		settings.GrantedSourcePermissionFlags(*got.Permissions))
}

func TestScopeEditOnLegacyUserSurvivesMigration(t *testing.T) {
	t.Setenv("FILEBROWSER_DISABLE_AUTOMATIC_BACKUP", "true")
	t.Cleanup(func() { createBackup = false })
	dbPath := createScopeTestUser(t)
	user, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	user.Version = users.SourcePermissionsMigrationVersion - 1
	require.NoError(t, state.UpdateUser(&user, "", "version"))

	none, err := settings.SourceFilePermissionsFromFlags([]string{"none"})
	require.NoError(t, err)
	require.NoError(t, setUserScope("graham", "access", "", &none))

	saved, err := state.GetUserByUsername("graham")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, saved.Version, users.SourcePermissionsMigrationVersion, "the migration is saved with the edit")

	require.NoError(t, state.Close())
	_, _, err = state.Open(dbPath)
	require.NoError(t, err)
	validateUserInfo(false)
	require.NoError(t, setUserScope("graham", "docker", "/myfolder", nil))

	got, ok := frontendScopeFor(t, "graham", "access")
	require.True(t, ok)
	assert.Empty(t, settings.GrantedSourcePermissionFlags(*got.Permissions), "a later migration must not re-grant view")
}

func TestScopeEditOnLegacyUserSavesMigratedUnconfiguredScope(t *testing.T) {
	edits := map[string]func() error{
		"set":    func() error { return setUserScope("graham", "access", "/shared", nil) },
		"remove": func() error { return removeUserScope("graham", "access") },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			t.Setenv("FILEBROWSER_DISABLE_AUTOMATIC_BACKUP", "true")
			t.Cleanup(func() { createBackup = false })
			createScopeTestUser(t)
			const removedPath = "/srv/removed-from-config"

			user, err := state.GetUserByUsername("graham")
			require.NoError(t, err)
			user.BackendScopes = append(user.BackendScopes, users.BackendScope{Path: removedPath, Scope: "/"})
			user.Version = users.SourcePermissionsMigrationVersion - 1
			user.Permissions.Modify = true
			require.NoError(t, state.UpdateUser(&user, "", "backendScopes", "version", "permissions"))

			require.NoError(t, edit())

			saved, err := state.GetUserByUsername("graham")
			require.NoError(t, err)
			i := slices.IndexFunc(saved.BackendScopes, func(s users.BackendScope) bool { return s.Path == removedPath })
			require.GreaterOrEqual(t, i, 0, "the unconfigured scope is kept")
			assert.True(t, saved.BackendScopes[i].Permissions.Modify,
				"the unconfigured scope carries the migrated legacy permissions")
		})
	}
}
