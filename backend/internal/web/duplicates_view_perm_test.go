package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	libErrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupDuplicatesViewPermFixture(t *testing.T) (*users.User, *users.User, string) {
	t.Helper()
	original := settings.Config
	originalDB := indexing.GetIndexDB()
	t.Cleanup(func() {
		settings.SwapConfigForTest(original)
		indexing.SetIndexDBForTesting(originalDB)
	})
	settings.SwapConfigForTest(settings.SetDefaults(true))
	setupTestEnv(t)
	settings.Config.Server.CacheDir = t.TempDir()
	fileutils.SetFsPermissions(0644, 0755)
	db, _, err := dbsql.NewIndexDB("duplicates_view_perm", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	indexing.SetIndexDBForTesting(db)

	sourceName := "dup-src"
	source := &settings.Source{Name: sourceName, Path: filepath.Join(t.TempDir(), sourceName)}
	source.Config.ResolvedRules.IndexingDisabled = true
	settings.Config.Server.NameToSource[sourceName] = source
	settings.Config.Server.SourceMap[source.Path] = source
	indexing.Initialize(source, true, false)

	dropBoxPerms := users.MarkSourceFilePermissionsConfigured(users.SourceFilePermissions{
		Create: true,
	})
	viewPerms := users.SourceFilePermissions{View: true, Download: true}

	noViewUser := &users.User{
		FrontendUser: users.FrontendUser{Username: "dropbox"},
		BackendScopes: []users.BackendScope{
			{Path: source.Path, Scope: "/", Permissions: dropBoxPerms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			source.Path: dropBoxPerms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	viewUser := &users.User{
		FrontendUser: users.FrontendUser{Username: "viewer"},
		BackendScopes: []users.BackendScope{
			{Path: source.Path, Scope: "/", Permissions: viewPerms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			source.Path: viewPerms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	return noViewUser, viewUser, sourceName
}

func TestDuplicatesHandlerRequiresViewPermission(t *testing.T) {
	noViewUser, _, sourceName := setupDuplicatesViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/duplicate-finder?source=%s&scope=/", sourceName), nil)
	status, err := duplicatesHandler(httptest.NewRecorder(), req, &Context{User: noViewUser})
	if status != http.StatusForbidden {
		t.Fatalf("status=%d, want %d (err=%v)", status, http.StatusForbidden, err)
	}
	if !errors.Is(err, libErrors.ErrViewNotAllowedInSource) {
		t.Fatalf("err=%v, want %v", err, libErrors.ErrViewNotAllowedInSource)
	}
}

func TestDuplicatesHandlerViewUserAllowed(t *testing.T) {
	_, viewUser, sourceName := setupDuplicatesViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/duplicate-finder?source=%s&scope=/", sourceName), nil)
	status, err := duplicatesHandler(httptest.NewRecorder(), req, &Context{User: viewUser})
	if err != nil {
		t.Fatalf("view user request failed: status=%d err=%v", status, err)
	}
	if status != http.StatusOK {
		t.Fatalf("view user want status %d, got %d", http.StatusOK, status)
	}
}