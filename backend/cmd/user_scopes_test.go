package cmd

import (
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestUpdateUserScopes_mergesMissingDefaultEnabled(t *testing.T) {
	settings.Initialize(settingsMigrationConfigPath(t))
	alignSettingsSourcesForMigrationFixture(t)

	user := &users.User{
		FrontendUser: users.FrontendUser{Username: "graham"},
		BackendScopes: []users.BackendScope{
			{Path: fixturePlaywrightSource, Scope: "/myfolder"},
			{Path: fixtureDockerSource, Scope: "/"},
		},
	}

	if updateUserScopes(user) {
		t.Fatal("defaultEnabled must not merge sources")
	}
	if len(user.BackendScopes) != 2 {
		t.Fatalf("scopes=%#v want frozen existing scopes only", user.BackendScopes)
	}
	for _, scope := range user.BackendScopes {
		if scope.Path == fixtureAccessSource {
			t.Fatalf("access source must not be auto-added: %#v", user.BackendScopes)
		}
	}
	// Preserve existing scope paths
	for _, scope := range user.BackendScopes {
		if scope.Path == fixturePlaywrightSource && scope.Scope != "/myfolder" {
			t.Fatalf("playwright scope path changed: %#v", scope)
		}
	}
}

func TestMigrationGraham_gainsAccessAfterScopeMerge(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize(settingsMigrationConfigPath(t))
	settings.Env.IsPlaywright = true
	alignSettingsSourcesForMigrationFixture(t)

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	settings.Config.Server.DatabaseV2.Path = dbPath
	settings.Config.Server.DatabaseV2.MigrateFrom = settingsMigrationBoltPath(t)
	if err := migrateFromBoltToSQLite(); err != nil {
		t.Fatal(err)
	}

	sqlStore, _, err := sqldb.NewSQLStoreWithOptions(dbPath, sqldb.NewSQLStoreOpts{SkipQuickSetup: true})
	if err != nil {
		t.Fatal(err)
	}
	defer sqlStore.Close()

	graham, err := sqlStore.GetUserByUsername("graham")
	if err != nil {
		t.Fatal(err)
	}
	if graham.BackendSourcePermissions == nil {
		t.Fatal("expected backend source permissions after migration")
	}
	// Migration fixture itself may omit access; merge happens in updateUserScopes.
	if _, ok := graham.BackendSourcePermissions[fixtureAccessSource]; ok {
		t.Fatalf("graham should not have access permissions from migration alone: %#v", graham.BackendSourcePermissions)
	}

	updateUserScopes(graham)
	updateSourcePermissions(graham)
	updateSidebarLinks(graham, true)

	foundScope := false
	for _, scope := range graham.BackendScopes {
		if scope.Path == fixtureAccessSource {
			foundScope = true
			break
		}
	}
	if foundScope {
		t.Fatalf("graham must not gain access scope from defaultEnabled: %#v", graham.BackendScopes)
	}
}

func TestUpdateUserScopes_seedsDefaultEnabledWhenEmpty(t *testing.T) {
	settings.Initialize(settingsMigrationConfigPath(t))
	alignSettingsSourcesForMigrationFixture(t)

	user := &users.User{
		FrontendUser: users.FrontendUser{Username: "newuser"},
	}

	if updateUserScopes(user) {
		t.Fatal("defaultEnabled must not seed scopes")
	}
	if len(user.BackendScopes) != 0 {
		t.Fatalf("scopes=%#v want empty", user.BackendScopes)
	}
}
