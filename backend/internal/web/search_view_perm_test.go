package web

import (
	"encoding/json"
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
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupSearchViewPermFixture(t *testing.T) (*users.User, *users.User, string, string) {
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
	db, _, err := dbsql.NewIndexDB("search_view_perm", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	indexing.SetIndexDBForTesting(db)

	viewSource := "view-src"
	noViewSource := "noview-src"
	for _, tc := range []struct {
		name string
	}{
		{viewSource},
		{noViewSource},
	} {
		source := &settings.Source{Name: tc.name, Path: filepath.Join(t.TempDir(), tc.name)}
		source.Config.ResolvedRules.IndexingDisabled = true
		settings.Config.Server.NameToSource[tc.name] = source
		settings.Config.Server.SourceMap[source.Path] = source
		indexing.Initialize(source, true, false)
		files := []iteminfo.ExtendedItemInfo{
			{ItemInfo: iteminfo.ItemInfo{Name: "secret.txt", Type: "text", Size: 42}},
		}
		indexing.GetIndex(tc.name).UpdateMetadata(&iteminfo.FileInfo{Path: "/", Files: files}, nil, true)
	}

	dropBoxPerms := users.MarkSourceFilePermissionsConfigured(users.SourceFilePermissions{
		Create: true,
	})
	viewPerms := users.SourceFilePermissions{View: true, Download: true}

	noViewUser := &users.User{
		FrontendUser: users.FrontendUser{Username: "dropbox"},
		BackendScopes: []users.BackendScope{
			{Path: settings.Config.Server.NameToSource[noViewSource].Path, Scope: "/", Permissions: dropBoxPerms},
			{Path: settings.Config.Server.NameToSource[viewSource].Path, Scope: "/", Permissions: viewPerms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			settings.Config.Server.NameToSource[noViewSource].Path: dropBoxPerms,
			settings.Config.Server.NameToSource[viewSource].Path:   viewPerms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	viewUser := &users.User{
		FrontendUser: users.FrontendUser{Username: "viewer"},
		BackendScopes: []users.BackendScope{
			{Path: settings.Config.Server.NameToSource[viewSource].Path, Scope: "/", Permissions: viewPerms},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			settings.Config.Server.NameToSource[viewSource].Path: viewPerms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	return noViewUser, viewUser, viewSource, noViewSource
}

func TestSearchHandlerRequiresViewPermission(t *testing.T) {
	noViewUser, _, _, noViewSource := setupSearchViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=secret&sources=%s", noViewSource), nil)
	status, err := searchHandler(httptest.NewRecorder(), req, &Context{User: noViewUser})
	if status != http.StatusForbidden {
		t.Fatalf("status=%d, want %d (err=%v)", status, http.StatusForbidden, err)
	}
	if !errors.Is(err, libErrors.ErrViewNotAllowedInSource) {
		t.Fatalf("err=%v, want %v", err, libErrors.ErrViewNotAllowedInSource)
	}
}

func TestSearchHandlerSkipsSourcesWithoutView(t *testing.T) {
	noViewUser, _, viewSource, noViewSource := setupSearchViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=secret&sources=%s,%s", noViewSource, viewSource), nil)
	rec := httptest.NewRecorder()
	status, err := searchHandler(rec, req, &Context{User: noViewUser})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	var results []indexing.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Source != viewSource {
		t.Fatalf("want one result from %q, got %#v", viewSource, results)
	}
}

func TestSearchLargestRequiresViewPermission(t *testing.T) {
	noViewUser, _, _, noViewSource := setupSearchViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=secret&sources=%s&largest=true", noViewSource), nil)
	status, err := searchHandler(httptest.NewRecorder(), req, &Context{User: noViewUser})
	if status != http.StatusForbidden {
		t.Fatalf("status=%d, want %d (err=%v)", status, http.StatusForbidden, err)
	}
}

func TestSearchHandlerViewUserUnchanged(t *testing.T) {
	_, viewUser, viewSource, _ := setupSearchViewPermFixture(t)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=secret&sources=%s", viewSource), nil)
	rec := httptest.NewRecorder()
	status, err := searchHandler(rec, req, &Context{User: viewUser})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	var results []indexing.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("want 1 result, got %d", len(results))
	}
}