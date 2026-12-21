package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupSearchAccessTest(t *testing.T) (sourceName string, sourcePath string) {
	t.Helper()
	original := settings.Config
	originalDB := indexing.GetIndexDB()
	t.Cleanup(func() {
		settings.Config = original
		indexing.SetIndexDBForTesting(originalDB)
		indexing.ClearTestIndices()
	})
	settings.Config = settings.SetDefaults(true)
	setupTestEnv(t)
	settings.Config.Server.CacheDir = t.TempDir()
	fileutils.SetFsPermissions(0644, 0755)
	db, _, err := dbsql.NewIndexDB("search_access", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	indexing.SetIndexDBForTesting(db)

	sourceName = "files"
	sourcePath = filepath.Join(t.TempDir(), "files")
	source := &settings.Source{Name: sourceName, Path: sourcePath}
	source.Config.ResolvedRules.IndexingDisabled = true
	settings.Config.Server.NameToSource[sourceName] = source
	settings.Config.Server.SourceMap[sourcePath] = source
	indexing.Initialize(source, true, false)

	files := []iteminfo.ExtendedItemInfo{
		{ItemInfo: iteminfo.ItemInfo{Name: "ok.txt", Type: "text", Size: 4}},
		{ItemInfo: iteminfo.ItemInfo{Name: "secretA.txt", Type: "text", Size: 8}},
	}
	indexing.GetIndex(sourceName).UpdateMetadata(&iteminfo.FileInfo{Path: "/userA/", Files: files}, nil, true)
	return sourceName, sourcePath
}

func searchAccessTestUser(username, sourcePath, scope string, view bool) *users.User {
	perms := users.MarkSourceFilePermissionsConfigured(users.SourceFilePermissions{
		View: view, Download: true,
	})
	return &users.User{
		FrontendUser: users.FrontendUser{Username: username},
		BackendScopes: []users.BackendScope{{
			Path:        sourcePath,
			Scope:       scope,
			Permissions: perms,
		}},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			sourcePath: perms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
}

func searchResultNames(t *testing.T, recorder *httptest.ResponseRecorder) []string {
	t.Helper()
	var results []indexing.SearchResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(results))
	for _, r := range results {
		names = append(names, strings.TrimPrefix(filepath.Base(r.Path), "/"))
	}
	return names
}

func TestSearchHandlerHonorsDenyRuleForScopedUser(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("userA", sourcePath, "/userA", true)
	if err := state.DenyUser(sourcePath, utils.IndexPathFromNormalized("/userA/secretA.txt", false), user.Username); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&sources=%s", sourceName), nil)
	recorder := httptest.NewRecorder()
	status, err := searchHandler(recorder, req, &Context{User: user})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	names := searchResultNames(t, recorder)
	if contains(names, "secretA.txt") {
		t.Fatalf("denied file secretA.txt must not appear in search results, got %v", names)
	}
	if !contains(names, "ok.txt") {
		t.Fatalf("ok.txt must appear in search results, got %v", names)
	}
}

func TestSearchHandlerHonorsDenyRuleForSubfolderSearch(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("rootuser", sourcePath, "/", true)
	if err := state.DenyUser(sourcePath, utils.IndexPathFromNormalized("/userA/secretA.txt", false), user.Username); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&scope=%s:/userA", sourceName), nil)
	recorder := httptest.NewRecorder()
	status, err := searchHandler(recorder, req, &Context{User: user})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	names := searchResultNames(t, recorder)
	if contains(names, "secretA.txt") {
		t.Fatalf("denied file secretA.txt must not appear in subfolder search results, got %v", names)
	}
	if !contains(names, "ok.txt") {
		t.Fatalf("ok.txt must appear in subfolder search results, got %v", names)
	}
}

// When the source filesystem path ends with a segment that also appears at the
// start of an index-relative path, access checks must use the index path as stored
// (not MakeIndexPath, which strips the source root prefix).
func TestSearchHandlerHonorsDenyWhenIndexPathSharesSourcePrefix(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTestSourceRoot(t, "/data")
	user := searchAccessTestUser("datauser", sourcePath, "/", true)
	if err := state.DenyUser(sourcePath, utils.IndexPathFromNormalized("/data/secret.txt", false), user.Username); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&sources=%s", sourceName), nil)
	recorder := httptest.NewRecorder()
	status, err := searchHandler(recorder, req, &Context{User: user})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	names := searchResultNames(t, recorder)
	if contains(names, "secret.txt") {
		t.Fatalf("denied file secret.txt must not appear when index path shares source prefix, got %v", names)
	}
	if !contains(names, "ok.txt") {
		t.Fatalf("ok.txt must appear in search results, got %v", names)
	}
}

func setupSearchAccessTestSourceRoot(t *testing.T, sourcePath string) (sourceName string, root string) {
	t.Helper()
	sourceName = "files"
	original := settings.Config
	originalDB := indexing.GetIndexDB()
	t.Cleanup(func() {
		settings.Config = original
		indexing.SetIndexDBForTesting(originalDB)
		indexing.ClearTestIndices()
	})
	settings.Config = settings.SetDefaults(true)
	setupTestEnv(t)
	settings.Config.Server.CacheDir = t.TempDir()
	fileutils.SetFsPermissions(0644, 0755)
	db, _, err := dbsql.NewIndexDB("search_access_prefix", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	indexing.SetIndexDBForTesting(db)
	source := &settings.Source{Name: sourceName, Path: sourcePath}
	source.Config.ResolvedRules.IndexingDisabled = true
	settings.Config.Server.NameToSource[sourceName] = source
	settings.Config.Server.SourceMap[sourcePath] = source
	indexing.Initialize(source, true, false)
	files := []iteminfo.ExtendedItemInfo{
		{ItemInfo: iteminfo.ItemInfo{Name: "ok.txt", Type: "text", Size: 4}},
		{ItemInfo: iteminfo.ItemInfo{Name: "secret.txt", Type: "text", Size: 8}},
	}
	indexing.GetIndex(sourceName).UpdateMetadata(&iteminfo.FileInfo{Path: "/data/", Files: files}, nil, true)
	return sourceName, sourcePath
}

func TestSearchHandlerNoDenyRulesListsAll(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("userA", sourcePath, "/userA", true)

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&sources=%s", sourceName), nil)
	recorder := httptest.NewRecorder()
	status, err := searchHandler(recorder, req, &Context{User: user})
	if err != nil {
		t.Fatalf("status %d: %v", status, err)
	}
	names := searchResultNames(t, recorder)
	if !contains(names, "ok.txt") || !contains(names, "secretA.txt") {
		t.Fatalf("expected both files without deny rules, got %v", names)
	}
}

func contains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

func TestSearchHandlerRequiresViewPermission(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("noview", sourcePath, "/userA", false)

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&sources=%s", sourceName), nil)
	status, err := searchHandler(httptest.NewRecorder(), req, &Context{User: user})
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
	if !errors.Is(err, liberrors.ErrViewNotAllowedInSource) {
		t.Fatalf("err = %v, want ErrViewNotAllowedInSource", err)
	}
}

func TestSearchHandlerLargestRequiresViewPermission(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("noview", sourcePath, "/userA", false)

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/search?query=txt&sources=%s&largest=true", sourceName), nil)
	status, err := searchHandler(httptest.NewRecorder(), req, &Context{User: user})
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
	if !errors.Is(err, liberrors.ErrViewNotAllowedInSource) {
		t.Fatalf("err = %v, want ErrViewNotAllowedInSource", err)
	}
}

func TestDuplicatesHandlerRequiresViewPermission(t *testing.T) {
	sourceName, sourcePath := setupSearchAccessTest(t)
	user := searchAccessTestUser("noview", sourcePath, "/userA", false)

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tools/duplicate-finder?source=%s&scope=/userA", sourceName), nil)
	status, err := duplicatesHandler(httptest.NewRecorder(), req, &Context{User: user})
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
	if !errors.Is(err, liberrors.ErrViewNotAllowedInSource) {
		t.Fatalf("err = %v, want ErrViewNotAllowedInSource", err)
	}
}