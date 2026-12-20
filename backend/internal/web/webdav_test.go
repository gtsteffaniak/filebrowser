package web

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/app"
	databasequota "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	_ "github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb" // Import to register SQL driver
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	commonerrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// setupWebDAVTestEnv sets up the test environment with multiple sources and users
func setupWebDAVTestEnv(t *testing.T) (string, string) {
	lockWebGlobals(t)
	// Create temp directories for test sources
	tempDir := t.TempDir()
	source1Path := filepath.Join(tempDir, "source1")
	source2Path := filepath.Join(tempDir, "source2")
	dockerPath := filepath.Join(source1Path, "_docker")

	// Create directory structure
	dirs := []string{
		filepath.Join(source1Path, "public"),
		filepath.Join(source1Path, "private"),
		filepath.Join(source1Path, "viewable-only"),
		filepath.Join(source1Path, "not-viewable"),
		dockerPath,
		filepath.Join(dockerPath, "data"),
		filepath.Join(source2Path, "shared"),
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	// Create test files
	testFiles := map[string]string{
		filepath.Join(source1Path, "public", "readme.txt"):       "public content",
		filepath.Join(source1Path, "private", "secret.txt"):      "private content",
		filepath.Join(source1Path, "viewable-only", "data.txt"):  "viewable content",
		filepath.Join(source1Path, "not-viewable", "hidden.txt"): "hidden content",
		filepath.Join(dockerPath, "data", "config.yml"):          "docker config",
		filepath.Join(source2Path, "shared", "document.txt"):     "shared content",
	}

	for path, content := range testFiles {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Setup database with state
	dbPath := filepath.Join(tempDir, "test.sqlite")
	_, err := state.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	app.MustWireServices(state.Default())
	stopTranscodeManagerOnCleanup(t)
	t.Cleanup(func() {
		state.Close()
	})

	// Set cache directory for index database
	settings.Config.Server.CacheDir = tempDir
	settings.Config.Http.BaseURL = "/"
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		source1Path: {
			Path: source1Path,
			Name: "source1",
		},
		source2Path: {
			Path: source2Path,
			Name: "source2",
		},
	}
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"source1": {
			Path: source1Path,
			Name: "source1",
		},
		"source2": {
			Path: source2Path,
			Name: "source2",
		},
	}

	// Initialize user resolvers
	settings.InitializeUserResolvers()

	// Create minimal mock indices for webdav handler
	indexing.SetTestIndex("source1", source1Path)
	indexing.SetTestIndex("source2", source2Path)
	t.Cleanup(func() {
		indexing.ClearTestIndices()
	})

	// Mock CheckPermissions to bypass index requirement
	mockCheckPermissions(t, source1Path, source2Path)

	// Initialize mock indexing - this mocks FileInfoFaster
	mockWebDAVIndexing(t, source1Path, source2Path)

	return source1Path, source2Path
}

func webDAVPermsForPaths(download, modify, create, delete bool, paths ...string) map[string]users.SourceFilePermissions {
	m := make(map[string]users.SourceFilePermissions, len(paths))
	perms := users.SourceFilePermissions{
		View:     true,
		Download: download,
		Modify:   modify,
		Create:   create,
		Delete:   delete,
	}
	for _, path := range paths {
		m[path] = perms
	}
	return m
}

func applyBackendSourcePerms(user *users.User, perms map[string]users.SourceFilePermissions) {
	user.BackendSourcePermissions = perms
	for i, scope := range user.BackendScopes {
		if p, ok := perms[scope.Path]; ok {
			user.BackendScopes[i].Permissions = p
		}
	}
}

// mockCheckPermissions mocks the CheckPermissions function to bypass index lookups
func mockCheckPermissions(t *testing.T, source1Path, source2Path string) {
	t.Helper()

	// Store original function
	originalCheckPermissions := files.CheckPermissionsFunc
	t.Cleanup(func() { files.CheckPermissionsFunc = originalCheckPermissions })

	// Mock the function
	files.CheckPermissionsFunc = func(opts utils.FileOptions, user *users.User) (string, string, error) {
		// Get the source path
		var sourcePath string
		if opts.Source == "source1" {
			sourcePath = source1Path
		} else if opts.Source == "source2" {
			sourcePath = source2Path
		} else {
			return "", "", fmt.Errorf("unknown source: %s", opts.Source)
		}

		// Get user scope for this source - match by source PATH, not name
		userScope := "/"
		hasScope := false
		for _, scope := range user.BackendScopes {
			if scope.Path == sourcePath {
				userScope = scope.Scope
				hasScope = true
				break
			}
		}

		// If user has no scope for this source, deny access
		if !hasScope && len(user.BackendScopes) > 0 {
			return "", "", fmt.Errorf("user has no access to source: %s", opts.Source)
		}

		// Sanitize path
		safePath, err := utils.SanitizePath(opts.Path)
		if err != nil {
			return "", "", commonerrors.ErrAccessDenied
		}

		// Combine scope + sanitized path
		indexPath := utils.JoinPathAsUnix(userScope, safePath)

		// Check access control
		if !state.AccessPermitted(sourcePath, utils.IndexPathFromNormalized(indexPath, true), user.Username) {
			return "", "", commonerrors.ErrAccessDenied
		}

		return indexPath, userScope, nil
	}
}

// mockWebDAVIndexing mocks the indexing system for WebDAV tests
func mockWebDAVIndexing(t *testing.T, source1Path, source2Path string) {
	// Mock FileInfoFaster to simulate indexing behavior
	originalFileInfoFaster := files.FileInfoFasterFunc
	t.Cleanup(func() { files.FileInfoFasterFunc = originalFileInfoFaster })

	files.FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
		// Resolve source name to source path first
		sourcePath := ""
		if opts.Source == "source1" {
			sourcePath = source1Path
		} else if opts.Source == "source2" {
			sourcePath = source2Path
		} else {
			return nil, fmt.Errorf("unknown source: %s", opts.Source)
		}

		// Simulate access control
		if user != nil {
			hasAccess := false
			for _, scope := range user.BackendScopes {
				if scope.Path == sourcePath {
					hasAccess = true
					userScope := scope.Scope
					fullPath := utils.JoinPathAsUnix(userScope, opts.Path)
					if !state.AccessPermitted(sourcePath, utils.IndexPathFromNormalized(fullPath, true), user.Username) {
						return nil, commonerrors.ErrAccessDenied
					}
					break
				}
			}
			if !hasAccess && len(user.BackendScopes) > 0 {
				return nil, commonerrors.ErrAccessDenied
			}
		}

		// Simulate indexing rules
		path := opts.Path

		// Paths containing "not-viewable" are not indexed and not viewable
		if strings.Contains(path, "not-viewable") {
			return nil, commonerrors.ErrNotViewable
		}

		// Paths containing "viewable-only" are not indexed but viewable
		if strings.Contains(path, "viewable-only") {
			return nil, commonerrors.ErrNotIndexed
		}

		// Simulate directory expansion
		var files []iteminfo.ExtendedItemInfo
		var folders []iteminfo.ItemInfo

		if opts.Expand && (path == "/" || strings.HasSuffix(path, "/")) {
			// Return mock directory contents based on path
			if path == "/" || path == "" {
				folders = []iteminfo.ItemInfo{
					{Name: "public", Type: "directory"},
					{Name: "private", Type: "directory"},
					{Name: "viewable-only", Type: "directory"},
				}
			} else if strings.Contains(path, "public") {
				files = []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "readme.txt", Size: 14, Type: "text/plain"}},
				}
			} else if strings.Contains(path, "private") {
				files = []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "secret.txt", Size: 15, Type: "text/plain"}},
				}
			}
		}

		return &iteminfo.ExtendedFileInfo{
			FileInfo: iteminfo.FileInfo{
				Path:    path,
				Files:   files,
				Folders: folders,
				ItemInfo: iteminfo.ItemInfo{
					Name: filepath.Base(path),
					Type: "directory",
				},
			},
		}, nil
	}
}

// Test PROPFIND with different user scopes
func TestWebDAV_PROPFIND_UserScopes(t *testing.T) {
	source1Path, source2Path := setupWebDAVTestEnv(t)

	// Create users with different scopes
	// IMPORTANT: SourceScope.Name should be the source PATH, not the source name
	adminUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "admin",
			Permissions: users.Permissions{
				Admin: true,
			},
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
			{Path: source2Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path, source2Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(adminUser, adminUser.BackendSourcePermissions)

	scopedUser := &users.User{
		ID: 2,
		FrontendUser: users.FrontendUser{
			Username: "scoped",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/_docker"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, false, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	restrictedUser := &users.User{
		ID: 3,
		FrontendUser: users.FrontendUser{
			Username: "restricted",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/public"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, false, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	// Users are passed in requestContext only; do not call state.CreateUser here.
	// CreateUser runs MakeUserDirs which rewrites scope "/" to "/<username>", breaking
	// WebDAV chroot (expects index scope "/" to map to the source root).

	testCases := []struct {
		name              string
		user              *users.User
		source            string
		path              string
		expectedStatus    int
		shouldHaveContent bool
	}{
		{
			name:              "Admin can access root of source1",
			user:              adminUser,
			source:            "source1",
			path:              "/",
			expectedStatus:    207, // PROPFIND returns 207 Multi-Status
			shouldHaveContent: true,
		},
		{
			name:              "Scoped user can access their scope root",
			user:              scopedUser,
			source:            "source1",
			path:              "/",
			expectedStatus:    207,   // PROPFIND returns 207 Multi-Status
			shouldHaveContent: false, // Empty because _docker is not viewable
		},
		{
			name:              "Restricted user can only see public folder",
			user:              restrictedUser,
			source:            "source1",
			path:              "/",
			expectedStatus:    207, // PROPFIND returns 207 Multi-Status
			shouldHaveContent: true,
		},
		{
			name:              "Admin can access source2",
			user:              adminUser,
			source:            "source2",
			path:              "/",
			expectedStatus:    207, // PROPFIND returns 207 Multi-Status
			shouldHaveContent: true,
		},
		{
			name:           "Scoped user cannot access source2",
			user:           scopedUser,
			source:         "source2",
			path:           "/",
			expectedStatus: http.StatusForbidden,
		},
	}

	// Initialize indexing for sources
	initTestIndex(t, "source1", source1Path)
	initTestIndex(t, "source2", source2Path)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("PROPFIND", "/dav/"+tc.source+tc.path, nil)
			req.SetPathValue("source", tc.source)
			req.SetPathValue("path", tc.path)

			w := httptest.NewRecorder()
			ctx := &requestContext{User: tc.user}

			status, err := webDAVHandler(w, req, ctx)

			// If handler returned an error status, use that instead of response code
			if status != 0 && status != http.StatusOK {
				if w.Code == 0 || w.Code == http.StatusOK {
					w.Code = status
				}
			}

			// Check the actual HTTP response status code from ResponseWriter
			if w.Code != tc.expectedStatus {
				t.Errorf("expected status %d, got %d (err: %v)", tc.expectedStatus, w.Code, err)
			}

			if tc.shouldHaveContent && w.Code == 207 {
				body := w.Body.String()
				if body == "" {
					t.Error("expected response body to have content")
				}
			}
		})
	}
}

// Test WebDAV write operations with access control
func TestWebDAV_WriteOperations(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	// Create users with different permissions
	// IMPORTANT: SourceScope.Name should be the source PATH, not the source name
	fullAccessUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "fullaccess",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	readOnlyUser := &users.User{
		ID: 2,
		FrontendUser: users.FrontendUser{
			Username: "readonly",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, false, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	scopedUser := &users.User{
		ID: 3,
		FrontendUser: users.FrontendUser{
			Username: "scoped",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/public"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	initTestIndex(t, "source1", source1Path)

	testCases := []struct {
		name           string
		user           *users.User
		method         string
		path           string
		expectedStatus int
	}{
		{
			name:           "Full access user can PUT file",
			user:           fullAccessUser,
			method:         http.MethodPut,
			path:           "/public/newfile.txt",
			expectedStatus: http.StatusCreated, // 201 for new file creation
		},
		{
			name:           "Read-only user cannot PUT file",
			user:           readOnlyUser,
			method:         http.MethodPut,
			path:           "/public/newfile.txt",
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Full access user can MKCOL",
			user:           fullAccessUser,
			method:         "MKCOL",
			path:           "/newdir",
			expectedStatus: http.StatusCreated, // 201 for new directory
		},
		{
			name:           "Read-only user cannot MKCOL",
			user:           readOnlyUser,
			method:         "MKCOL",
			path:           "/newdir",
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Full access user can DELETE",
			user:           fullAccessUser,
			method:         http.MethodDelete,
			path:           "/public/readme.txt",
			expectedStatus: http.StatusNoContent, // 204 for successful deletion
		},
		{
			name:           "Read-only user cannot DELETE",
			user:           readOnlyUser,
			method:         http.MethodDelete,
			path:           "/public/readme.txt",
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Scoped user can write in their scope",
			user:           scopedUser,
			method:         http.MethodPut,
			path:           "/scopedfile.txt",  // Path relative to scope (/public)
			expectedStatus: http.StatusCreated, // 201 for new file
		},
		{
			name:           "User cannot write to not-viewable directory",
			user:           fullAccessUser,
			method:         http.MethodPut,
			path:           "/not-viewable/file.txt",
			expectedStatus: 404, // Not viewable = acts like it doesn't exist
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.method == http.MethodPut {
				body = strings.NewReader("test content")
			}

			req := httptest.NewRequest(tc.method, "/dav/source1"+tc.path, body)
			req.SetPathValue("source", "source1")
			req.SetPathValue("path", tc.path)

			w := httptest.NewRecorder()
			ctx := &requestContext{User: tc.user}

			status, err := webDAVHandler(w, req, ctx)

			// If handler returned an error status, use that instead of response code
			if status != 0 && status != http.StatusOK {
				if w.Code == 0 || w.Code == http.StatusOK {
					w.Code = status
				}
			}

			// Check the actual HTTP response status code from ResponseWriter
			if w.Code != tc.expectedStatus {
				t.Errorf("expected status %d, got %d (err: %v)", tc.expectedStatus, w.Code, err)
			}
		})
	}
}

// Test access control rules
func TestWebDAV_AccessControl(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	// Create users
	// IMPORTANT: SourceScope.Name should be the source PATH, not the source name
	user1 := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "user1",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	user2 := &users.User{
		ID: 2,
		FrontendUser: users.FrontendUser{
			Username: "user2",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, false, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	// Initialize index
	initTestIndex(t, "source1", source1Path)

	err := state.DenyUser(source1Path, utils.IndexPathFromNormalized("/private/", true), "user2")
	if err != nil {
		t.Fatalf("failed to set up access rule: %v", err)
	}

	testCases := []struct {
		name           string
		user           *users.User
		path           string
		expectedStatus int
	}{
		{
			name:           "User1 can access private folder",
			user:           user1,
			path:           "/private",
			expectedStatus: 207, // PROPFIND returns 207 Multi-Status
		},
		{
			name:           "User2 cannot access private folder",
			user:           user2,
			path:           "/private",
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Both users can access public folder",
			user:           user1,
			path:           "/public",
			expectedStatus: 207, // PROPFIND returns 207 Multi-Status
		},
		{
			name:           "User2 can also access public folder",
			user:           user2,
			path:           "/public",
			expectedStatus: 207, // PROPFIND returns 207 Multi-Status
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("PROPFIND", "/dav/source1"+tc.path, nil)
			req.SetPathValue("source", "source1")
			req.SetPathValue("path", tc.path)

			w := httptest.NewRecorder()
			ctx := &requestContext{User: tc.user}

			status, err := webDAVHandler(w, req, ctx)

			// If handler returned an error status, use that instead of response code
			if status != 0 && status != http.StatusOK {
				if w.Code == 0 || w.Code == http.StatusOK {
					w.Code = status
				}
			}

			// Check the actual HTTP response status code from ResponseWriter
			if w.Code != tc.expectedStatus {
				t.Errorf("expected status %d, got %d (err: %v)", tc.expectedStatus, w.Code, err)
			}
		})
	}
}

// Test indexing states (indexed, viewable, not-viewable)
func TestWebDAV_IndexingStates(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	// IMPORTANT: SourceScope.Name should be the source PATH, not the source name
	user := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "testuser",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}

	initTestIndex(t, "source1", source1Path)

	testCases := []struct {
		name           string
		path           string
		method         string
		expectedStatus int
		description    string
	}{
		{
			name:           "Can read indexed directory",
			path:           "/public",
			method:         "PROPFIND",
			expectedStatus: 207, // PROPFIND returns 207 Multi-Status
			description:    "Indexed directories should be accessible",
		},
		{
			name:           "Can read viewable-only directory",
			path:           "/viewable-only",
			method:         "PROPFIND",
			expectedStatus: 207, // PROPFIND returns 207 Multi-Status
			description:    "Not indexed but viewable directories should be readable",
		},
		{
			name:           "Cannot read not-viewable directory",
			path:           "/not-viewable",
			method:         "PROPFIND",
			expectedStatus: 405, // WebDAV returns 405 Method Not Allowed when resource denied
			description:    "Not viewable directories should be denied",
		},
		{
			name:           "Cannot write to viewable-only directory",
			path:           "/viewable-only/newfile.txt",
			method:         http.MethodPut,
			expectedStatus: 404, // Returns 404 when trying to write to non-existent file in denied location
			description:    "Viewable-only directories should deny write",
		},
		{
			name:           "Cannot write to not-viewable directory",
			path:           "/not-viewable/newfile.txt",
			method:         http.MethodPut,
			expectedStatus: 404, // Not viewable = acts like it doesn't exist
			description:    "Not viewable directories should deny all access",
		},
		{
			name:           "Can write to indexed directory",
			path:           "/public/newfile.txt",
			method:         http.MethodPut,
			expectedStatus: http.StatusCreated, // 201 for new file creation
			description:    "Indexed directories should allow write with permissions",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.method == http.MethodPut {
				body = strings.NewReader("test content")
			}

			req := httptest.NewRequest(tc.method, "/dav/source1"+tc.path, body)
			req.SetPathValue("source", "source1")
			req.SetPathValue("path", tc.path)

			w := httptest.NewRecorder()
			ctx := &requestContext{User: user}

			status, err := webDAVHandler(w, req, ctx)

			// If handler returned an error status, use that instead of response code
			if status != 0 && status != http.StatusOK {
				if w.Code == 0 || w.Code == http.StatusOK {
					w.Code = status
				}
			}

			// Check the actual HTTP response status code from ResponseWriter
			if w.Code != tc.expectedStatus {
				t.Errorf("%s: expected status %d, got %d (err: %v)", tc.description, tc.expectedStatus, w.Code, err)
			}
		})
	}
}

// Test that PUT with X-OC-Mtime header applies the mod time to the file on initial creation and on overwrite
func TestWebDAV_PutSetsMtimeFromOCHeader(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	user := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "mtimeuser",
		},
		BackendScopes:            []users.BackendScope{{Path: source1Path, Scope: "/"}},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	filePath := filepath.Join(source1Path, "public", "file.txt")

	put := func(body string, mtime time.Time, wantStatus int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/dav/source1/public/file.txt", strings.NewReader(body))
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", "/public/file.txt")
		req.Header.Set("X-OC-Mtime", strconv.FormatInt(mtime.Unix(), 10))

		w := httptest.NewRecorder()
		if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
			t.Fatalf("webDAVHandler: %v", err)
		}
		if w.Code != wantStatus {
			t.Fatalf("expected %d, got %d", wantStatus, w.Code)
		}

		got, err := os.Stat(filePath)
		if err != nil {
			t.Fatalf("stat file: %v", err)
		}
		if !got.ModTime().Equal(mtime) {
			t.Errorf("mtime = %v, want %v", got.ModTime(), mtime)
		}
	}
	put("hi", time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC), http.StatusCreated)
	put("updated!", time.Date(2021, 6, 7, 8, 9, 10, 0, time.UTC), http.StatusCreated)
}

func TestWebDAV_PutIgnoresInvalidOCMtimeHeader(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	user := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "mtimeuser2",
		},
		BackendScopes:            []users.BackendScope{{Path: source1Path, Scope: "/"}},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	filePath := filepath.Join(source1Path, "public", "file2.txt")

	before := time.Now()
	req := httptest.NewRequest(http.MethodPut, "/dav/source1/public/file2.txt", strings.NewReader("hi"))
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/public/file2.txt")
	req.Header.Set("X-OC-Mtime", "not-a-number")

	w := httptest.NewRecorder()
	if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
		t.Fatalf("webDAVHandler: %v", err)
	}
	after := time.Now()
	if w.Code != http.StatusCreated {
		t.Fatalf("expected %d, got %d", http.StatusCreated, w.Code)
	}

	got, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if got.ModTime().Before(before.Add(-time.Second)) || got.ModTime().After(after.Add(time.Second)) {
		t.Errorf("mtime = %v, want between %v and %v", got.ModTime(), before, after)
	}
}

func TestWebDAV_CopyPreservesModTime(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	user := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "testcopy",
		},
		BackendScopes:            []users.BackendScope{{Path: source1Path, Scope: "/"}},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	fileTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	readme := filepath.Join(source1Path, "public", "readme.txt")
	if err := os.Chtimes(readme, fileTime, fileTime); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("COPY", "/dav/source1/public/", nil)
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/public/")
	req.Header.Set("Destination", "/dav/source1/copy")
	req.Header.Set("Depth", "infinity")

	w := httptest.NewRecorder()
	if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
		t.Fatalf("webDAVHandler: %v", err)
	}
	if w.Code != http.StatusCreated {
		t.Fatalf("expected %d, got %d", http.StatusCreated, w.Code)
	}
	got, err := os.Stat(filepath.Join(source1Path, "copy", "readme.txt"))
	if err != nil {
		t.Fatalf("stat copy: %v", err)
	}
	if !got.ModTime().Equal(fileTime) {
		t.Errorf("mtime = %v, want %v", got.ModTime(), fileTime)
	}
}

// TestWebDAV_ListingsIncludeHidden verifies that dotfiles/dotdirs are listed
// over WebDAV even when the user's showHidden UI preference is false, and that
// hidden paths are writable (needed for two-way sync clients like rclone).
func TestWebDAV_ListingsIncludeHidden(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	user := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username:   "hiddentest",
			ShowHidden: false, // WebDAV should ignore this UI preference
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(user, user.BackendSourcePermissions)

	// Hidden directory creation must succeed when create permissions are granted
	t.Run("MKCOL creates dot directory", func(t *testing.T) {
		dotPath := filepath.Join(source1Path, ".dotdir")
		req := httptest.NewRequest("MKCOL", "/dav/source1/.dotdir", nil)
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", "/.dotdir")

		w := httptest.NewRecorder()
		if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
			t.Fatalf("webDAVHandler: %v", err)
		}
		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d", w.Code)
		}
		if _, err := os.Stat(dotPath); err != nil {
			t.Fatalf("dot directory not created: %v", err)
		}
	})

	// Create real hidden items in the source to be listed. These must exist on
	// disk so the webdav library can stat/open them when building the response.
	if err := os.WriteFile(filepath.Join(source1Path, ".dotfile"), []byte("hidden"), 0644); err != nil {
		t.Fatalf("create dot file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(source1Path, ".hiddendir"), 0755); err != nil {
		t.Fatalf("create dot dir: %v", err)
	}

	// Capture the mock set up by setupWebDAVTestEnv and override to assert ShowHidden,
	// returning a root listing that mirrors the real hidden items we just created.
	prev := files.FileInfoFasterFunc
	var gotShowHidden bool
	files.FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
		gotShowHidden = opts.ShowHidden
		base := iteminfo.ItemInfo{Name: filepath.Base(opts.Path), Type: "directory"}
		if base.Name == "/" || base.Name == "." {
			base.Name = ""
		}
		if opts.Expand && (opts.Path == "/" || opts.Path == "") {
			return &iteminfo.ExtendedFileInfo{
				FileInfo: iteminfo.FileInfo{
					ItemInfo: base,
					Files: []iteminfo.ExtendedItemInfo{
						{ItemInfo: iteminfo.ItemInfo{Name: ".dotfile", Size: 6, Type: "text/plain"}},
					},
					Folders: []iteminfo.ItemInfo{
						{Name: ".dotdir", Type: "directory"},
						{Name: ".hiddendir", Type: "directory"},
						{Name: "public", Type: "directory"},
					},
				},
			}, nil
		}
		return &iteminfo.ExtendedFileInfo{
			FileInfo: iteminfo.FileInfo{
				ItemInfo: base,
			},
		}, nil
	}
	t.Cleanup(func() { files.FileInfoFasterFunc = prev })

	// PROPFIND should list hidden entries despite user.ShowHidden=false
	t.Run("PROPFIND lists dot entries", func(t *testing.T) {
		req := httptest.NewRequest("PROPFIND", "/dav/source1/", nil)
		req.Header.Set("Depth", "1")
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", "/")

		w := httptest.NewRecorder()
		if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
			t.Fatalf("webDAVHandler: %v", err)
		}
		if w.Code != http.StatusMultiStatus {
			t.Fatalf("expected 207, got %d", w.Code)
		}
		body := w.Body.String()
		if !gotShowHidden {
			t.Fatalf("expected ShowHidden=true in listing call, got false")
		}
		if !strings.Contains(body, ".dotfile") {
			t.Fatalf("PROPFIND body missing .dotfile: %s", body)
		}
		if !strings.Contains(body, ".dotdir") {
			t.Fatalf("PROPFIND body missing .dotdir: %s", body)
		}
		if !strings.Contains(body, ".hiddendir") {
			t.Fatalf("PROPFIND body missing .hiddendir: %s", body)
		}
		if !strings.Contains(body, "public") {
			t.Fatalf("PROPFIND body missing non-hidden entry: %s", body)
		}
	})
}

// Helper function to initialize a test index - simplified for WebDAV tests
func initTestIndex(t *testing.T, name, path string) {
	// For WebDAV tests, indices are already initialized in setupWebDAVTestEnv
	t.Helper()
}

// Test that OPTIONS advertises only the methods actually supported and
// permitted for the user, rather than the webdav library's hardcoded list.
func TestWebDAV_OPTIONS(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)

	fullAccessUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username: "optionsfull",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(fullAccessUser, fullAccessUser.BackendSourcePermissions)

	readOnlyUser := &users.User{
		ID: 2,
		FrontendUser: users.FrontendUser{
			Username: "optionsreadonly",
		},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(false, false, false, false, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(readOnlyUser, readOnlyUser.BackendSourcePermissions)

	initTestIndex(t, "source1", source1Path)

	// Methods the handler can never allow (they hit the default: -> 403 branch
	// of webDAVMethodPermission) must never be advertised.
	neverAllowed := []string{"LOCK", "UNLOCK", "PROPPATCH", "POST"}

	doOptions := func(t *testing.T, user *users.User, path string) map[string]bool {
		t.Helper()
		req := httptest.NewRequest(http.MethodOptions, "/dav/source1"+path, nil)
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", path)

		w := httptest.NewRecorder()
		status, err := webDAVHandler(w, req, &requestContext{User: user})
		if err != nil {
			t.Fatalf("webDAVHandler OPTIONS %s: %v", path, err)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("OPTIONS %s: expected status 200, got %d (status=%d)", path, w.Code, status)
		}
		if dav := w.Header().Get("DAV"); dav != "1" {
			t.Errorf("OPTIONS %s: expected DAV \"1\", got %q", path, dav)
		}
		if via := w.Header().Get("MS-Author-Via"); via != "DAV" {
			t.Errorf("OPTIONS %s: expected MS-Author-Via \"DAV\", got %q", path, via)
		}

		allowed := make(map[string]bool)
		for _, m := range strings.Split(w.Header().Get("Allow"), ", ") {
			if m != "" {
				allowed[m] = true
			}
		}
		if !allowed[http.MethodOptions] {
			t.Errorf("OPTIONS %s: Allow %q missing OPTIONS", path, w.Header().Get("Allow"))
		}
		for _, m := range neverAllowed {
			if allowed[m] {
				t.Errorf("OPTIONS %s: Allow %q advertises unsupported method %s", path, w.Header().Get("Allow"), m)
			}
		}
		// Consistency: everything advertised must pass webDAVMethodPermission
		// for this user, so Allow never lies about what would succeed.
		perms := user.BackendSourcePermissions[source1Path]
		for m := range allowed {
			if _, permErr := webDAVMethodPermission(m, perms); permErr != nil {
				t.Errorf("OPTIONS %s: Allow advertises %s but webDAVMethodPermission denies it: %v", path, m, permErr)
			}
		}
		return allowed
	}

	t.Run("directory advertises only supported methods", func(t *testing.T) {
		allowed := doOptions(t, fullAccessUser, "/public/")
		for _, m := range []string{"PROPFIND", http.MethodDelete, "COPY", "MOVE"} {
			if !allowed[m] {
				t.Errorf("expected %s in Allow for directory, got %v", m, allowed)
			}
		}
		// GET/PUT/MKCOL don't apply to a collection URL itself
		for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPut, "MKCOL"} {
			if allowed[m] {
				t.Errorf("unexpected %s in Allow for directory, got %v", m, allowed)
			}
		}
	})

	t.Run("file advertises read and write methods", func(t *testing.T) {
		allowed := doOptions(t, fullAccessUser, "/public/readme.txt")
		for _, m := range []string{http.MethodGet, http.MethodHead, "PROPFIND", http.MethodPut, http.MethodDelete, "COPY", "MOVE"} {
			if !allowed[m] {
				t.Errorf("expected %s in Allow for file, got %v", m, allowed)
			}
		}
	})

	t.Run("missing path advertises creation methods", func(t *testing.T) {
		allowed := doOptions(t, fullAccessUser, "/public/newfile.txt")
		for _, m := range []string{http.MethodPut, "MKCOL"} {
			if !allowed[m] {
				t.Errorf("expected %s in Allow for missing path, got %v", m, allowed)
			}
		}
	})

	t.Run("restricted path does not advertise creation methods", func(t *testing.T) {
		path := "/public/not-viewable.txt"
		req := httptest.NewRequest(http.MethodOptions, "/dav/source1"+path, nil)
		req.SetPathValue("source", "source1")
		req.SetPathValue("path", path)
		w := httptest.NewRecorder()
		status, err := webDAVHandler(w, req, &requestContext{User: fullAccessUser})
		if err == nil {
			t.Fatalf("expected error for restricted path, got status %d with Allow %q", status, w.Header().Get("Allow"))
		}
		if allow := w.Header().Get("Allow"); strings.Contains(allow, http.MethodPut) || strings.Contains(allow, "MKCOL") {
			t.Errorf("restricted path advertises creation methods: %q", allow)
		}
	})

	t.Run("read-only user is not told writes are allowed", func(t *testing.T) {
		allowed := doOptions(t, readOnlyUser, "/public/readme.txt")
		for _, m := range []string{http.MethodPut, http.MethodDelete, "MOVE", "COPY", "MKCOL"} {
			if allowed[m] {
				t.Errorf("read-only user unexpectedly sees %s in Allow: %v", m, allowed)
			}
		}
		if !allowed["PROPFIND"] {
			t.Errorf("expected PROPFIND in Allow for read-only user, got %v", allowed)
		}
	})

	t.Run("read-only user sees no read methods without download", func(t *testing.T) {
		allowed := doOptions(t, readOnlyUser, "/public/readme.txt")
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			if allowed[m] {
				t.Errorf("read-only (no download) user unexpectedly sees %s in Allow: %v", m, allowed)
			}
		}
	})
}

type failedDeleteFileSystem struct{ webdav.FileSystem }

func (failedDeleteFileSystem) RemoveAll(context.Context, string) error { return os.ErrPermission }

func TestWebDAVDeleteNestedQuota(t *testing.T) {
	for _, scope := range []string{"/", "/scoped"} {
		t.Run(scope, func(t *testing.T) {
			sourcePath := setupDeleteQuotaTest(t)
			user, err := state.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			user.BackendScopes[0].Scope = scope
			nested, sibling := seedNestedQuotaFixture(t, sourcePath, scope, &user)
			ffs := &filteredFileSystem{fs: failedDeleteFileSystem{webdav.Dir(filepath.Join(sourcePath, scope))}, source: "Downloads", user: &user}
			if err = ffs.RemoveAll(context.Background(), "/public"); err == nil {
				t.Fatal("expected forbidden deletion")
			}
			ffs.filePerms = users.SourceFilePermissions{Delete: true}
			if err = ffs.RemoveAll(context.Background(), "/public"); err == nil {
				t.Fatal("expected underlying deletion failure")
			}
			if used, _ := state.GetQuotaCounterSnapshot(nested.ID); used != 5 {
				t.Fatalf("failed delete changed usage: %d", used)
			}

			req := httptest.NewRequest(http.MethodDelete, "/dav/Downloads/public", nil)
			req.SetPathValue("source", "Downloads")
			req.SetPathValue("path", "/public")
			rec := httptest.NewRecorder()
			_, err = webDAVHandler(rec, req, &requestContext{User: &user})
			if err != nil || rec.Code != http.StatusNoContent {
				t.Fatalf("delete: code=%d err=%v body=%s", rec.Code, err, rec.Body.String())
			}
			if _, err := os.Stat(filepath.Join(sourcePath, scope, "public")); !os.IsNotExist(err) {
				t.Fatalf("ancestor still exists: %v", err)
			}
			if used, _ := state.GetQuotaCounterSnapshot(nested.ID); used != 0 {
				t.Fatalf("nested usage=%d, want 0", used)
			}
			if used, _ := state.GetQuotaCounterSnapshot(sibling.ID); used != 7 {
				t.Fatalf("sibling usage=%d, want 7", used)
			}
			req = httptest.NewRequest(http.MethodDelete, "/dav/Downloads/sibling/file", nil)
			req.SetPathValue("source", "Downloads")
			req.SetPathValue("path", "/sibling/file")
			rec = httptest.NewRecorder()
			if _, err := webDAVHandler(rec, req, &requestContext{User: &user}); err != nil || rec.Code != http.StatusNoContent {
				t.Fatalf("file delete: code=%d err=%v", rec.Code, err)
			}
			if used, _ := state.GetQuotaCounterSnapshot(sibling.ID); used != 0 {
				t.Fatalf("file delete usage=%d, want 0", used)
			}
		})
	}
}

// A WebDAV DELETE must free the deleted bytes from the quota counters, the way the
// API delete path does, or the old bytes stay charged until the next recount.
func TestWebDAV_DeleteFreesQuota(t *testing.T) {
	testCases := []struct {
		name       string
		scope      string
		webdavPath string
		quotaPath  string
		indexPath  string
	}{
		{
			name:       "root scope",
			scope:      "/",
			webdavPath: "/public/readme.txt",
			quotaPath:  "/",
			indexPath:  "/public/readme.txt",
		},
		{
			// The WebDAV path is relative to the user's scope; the quota and the
			// index are not, so this case pins the scope join.
			name:       "scoped user",
			scope:      "/public",
			webdavPath: "/readme.txt",
			quotaPath:  "/public",
			indexPath:  "/public/readme.txt",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			source1Path, _ := setupWebDAVTestEnv(t)

			user := &users.User{
				ID: 1,
				FrontendUser: users.FrontendUser{
					Username: "quotauser",
				},
				BackendScopes: []users.BackendScope{
					{Path: source1Path, Scope: tc.scope},
				},
				BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
				Version:                  users.SourcePermissionsMigrationVersion,
			}
			applyBackendSourcePerms(user, user.BackendSourcePermissions)

			folderQuota, err := state.CreateFolderQuota(source1Path, tc.quotaPath, 0, 1<<20, databasequota.MeterAccounted)
			if err != nil {
				t.Fatal(err)
			}

			size := int64(len("public content"))
			if err = state.ApplyAccountedUsageDelta(user, "source1", source1Path, tc.indexPath, "", size); err != nil {
				t.Fatal(err)
			}
			if used, _ := state.GetQuotaCounterSnapshot(folderQuota.ID); used != size {
				t.Fatalf("seeded counter = %d, want %d", used, size)
			}

			req := httptest.NewRequest(http.MethodDelete, "/dav/source1"+tc.webdavPath, nil)
			req.SetPathValue("source", "source1")
			req.SetPathValue("path", tc.webdavPath)

			w := httptest.NewRecorder()
			status, err := webDAVHandler(w, req, &requestContext{User: user})
			if status != 0 && status != http.StatusOK && w.Code == 0 {
				w.Code = status
			}
			if w.Code != http.StatusNoContent {
				t.Fatalf("DELETE status = %d (err %v), want %d", w.Code, err, http.StatusNoContent)
			}

			if used, _ := state.GetQuotaCounterSnapshot(folderQuota.ID); used != 0 {
				t.Fatalf("counter after DELETE = %d, want 0", used)
			}
		})
	}
}

func doDownloadsWebDAV(t *testing.T, user *users.User, method, path string, body io.Reader, headers map[string]string) int {
	t.Helper()
	settings.Config.Http.BaseURL = "/"
	req := httptest.NewRequest(method, "/dav/Downloads"+path, body)
	req.SetPathValue("source", "Downloads")
	req.SetPathValue("path", path)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	status, err := webDAVHandler(w, req, &requestContext{User: user})
	if status != 0 && status != http.StatusOK && (w.Code == 0 || w.Code == http.StatusOK) {
		w.Code = status
	}
	// Quota refusals are rendered as a JSON body with a nil error, so only a status with no body is a bug.
	if status >= 400 && err == nil && w.Body.Len() == 0 {
		t.Fatalf("%s %s: status %d without an error or body", method, path, status)
	}
	return w.Code
}

func TestWebDAV_MoveRespectsDestinationQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{"limited", "outside"} {
		if err := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	payload := strings.Repeat("x", 18*1024)
	if err := os.WriteFile(filepath.Join(sourcePath, "outside", "large.bin"), []byte(payload), 0644); err != nil {
		t.Fatal(err)
	}
	if err := indexing.GetIndex("Downloads").RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	if _, err := state.CreateFolderQuota(sourcePath, "/limited", user.ID, 12*1024, databasequota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	if err := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/outside/large.bin", "", int64(len(payload))); err != nil {
		t.Fatal(err)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/large.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/outside/large.bin", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusInsufficientStorage {
		t.Fatalf("MOVE over destination quota: code=%d, want 507", code)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "outside", "large.bin")); err != nil {
		t.Fatalf("source file missing after rejected move: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "limited", "large.bin")); !os.IsNotExist(err) {
		t.Fatalf("destination file should not exist: %v", err)
	}
}

func TestWebDAV_MoveWithinQuotaSucceedsAndCommits(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{"src", "dest"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const fileSize = 10 * 1024
	payload := strings.Repeat("y", fileSize)
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "src", "file.bin"), []byte(payload), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	destQuota, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, 50*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest/file.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/src/file.bin", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("MOVE within quota: code=%d, want success", code)
	}
	if used, _ := state.GetQuotaCounterSnapshot(destQuota.ID); used != fileSize {
		t.Fatalf("destination quota usage=%d, want %d (not doubled)", used, fileSize)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "src", "file.bin")); !os.IsNotExist(err) {
		t.Fatalf("source should be gone after move: %v", err)
	}
}

func TestWebDAV_ChunkedUploadStagingRenameNotDoubleCounted(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "public"), 0755); mkErr != nil {
		t.Fatal(mkErr)
	}

	const part = "abcd"
	publicQuota, err := state.CreateFolderQuota(sourcePath, "/public", user.ID, 1<<20, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}

	if code := doDownloadsWebDAV(t, &user, http.MethodPut, "/public/upload.bin-chunk-0", strings.NewReader(part), nil); code != http.StatusCreated {
		t.Fatalf("PUT chunk-0: code=%d", code)
	}
	if code := doDownloadsWebDAV(t, &user, http.MethodPut, "/public/upload.bin-chunk-1", strings.NewReader(part), nil); code != http.StatusCreated {
		t.Fatalf("PUT chunk-1: code=%d", code)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/public/upload.bin"
	if code := doDownloadsWebDAV(t, &user, "MOVE", "/public/upload.bin-chunk-1", nil, map[string]string{
		"Destination": destHeader,
	}); code != http.StatusCreated {
		t.Fatalf("chunked MOVE: code=%d", code)
	}

	wantSize := int64(len(part) * 2)
	if used, _ := state.GetQuotaCounterSnapshot(publicQuota.ID); used != wantSize {
		t.Fatalf("public quota usage=%d, want %d (staging rename must not double-count)", used, wantSize)
	}
}

// TestWebDAV_MoveQuota_SourceRootPrefixInChildName guards MakeIndexPath usage: the source
// root must not be confused with a sibling path when the root name is a prefix of a folder
// (e.g. root /tmp/x/srv vs folder srv-backups). Quota checks must use real paths under the root.
func TestWebDAV_MoveQuota_SourceRootPrefixInChildName(t *testing.T) {
	tempDir := t.TempDir()
	sourcePath := filepath.Join(tempDir, "x", "srv")
	sourcePath = setupDeleteQuotaTestAt(t, sourcePath)
	for _, dir := range []string{"srv-backups", "dest"} {
		if err := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	payload := strings.Repeat("z", 18*1024)
	if err := os.WriteFile(filepath.Join(sourcePath, "srv-backups", "large.bin"), []byte(payload), 0644); err != nil {
		t.Fatal(err)
	}

	idx := indexing.GetIndex("Downloads")
	realFile := filepath.Join(sourcePath, "srv-backups", "large.bin")
	if got := idx.MakeIndexPath(realFile, false).String(); got != "/srv-backups/large.bin" {
		t.Fatalf("MakeIndexPath(real child): got %q want /srv-backups/large.bin", got)
	}
	// MOVE quota paths are built from GetRealPathForRemoval/Scoped results only (not raw WebDAV strings).

	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	if _, err := state.CreateFolderQuota(sourcePath, "/dest", user.ID, 12*1024, databasequota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	if err := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/srv-backups/large.bin", "", int64(len(payload))); err != nil {
		t.Fatal(err)
	}

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/dest/large.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/srv-backups/large.bin", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusInsufficientStorage {
		t.Fatalf("MOVE over destination quota with prefix root name: code=%d, want 507", code)
	}
	if _, err := os.Stat(realFile); err != nil {
		t.Fatalf("source file missing after rejected move: %v", err)
	}
}

func TestWebDAV_RemoveAllRefusesDeniedDescendant(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	parent := filepath.Join(source1Path, "tree")
	child := filepath.Join(parent, "hidden")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "top.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	user := &users.User{
		ID:           1,
		FrontendUser: users.FrontendUser{Username: "deluser"},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(user, user.BackendSourcePermissions)

	if err := state.DenyUser(source1Path, utils.IndexPathFromNormalized("/tree/hidden/", true), "deluser"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/dav/source1/tree", nil)
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/tree")
	w := httptest.NewRecorder()
	_, _ = webDAVHandler(w, req, &requestContext{User: user})
	if w.Code == http.StatusNoContent {
		t.Fatal("DELETE should be refused when a denied path is inside the folder")
	}
	if _, err := os.Stat(filepath.Join(parent, "top.txt")); err != nil {
		t.Fatal("folder should remain on disk")
	}
}

func TestWebDAV_RenameRelocatesDescendantRules(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	oldDir := filepath.Join(source1Path, "moveme")
	newDir := filepath.Join(source1Path, "moved")
	if err := os.MkdirAll(filepath.Join(oldDir, "inner"), 0755); err != nil {
		t.Fatal(err)
	}

	user := &users.User{
		ID:           1,
		FrontendUser: users.FrontendUser{Username: "moveuser"},
		BackendScopes: []users.BackendScope{
			{Path: source1Path, Scope: "/"},
		},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, source1Path),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
	applyBackendSourcePerms(user, user.BackendSourcePermissions)

	innerPath := utils.IndexPathFromNormalized("/moveme/inner/", true)
	if err := state.DenyUser(source1Path, innerPath, "denied-user"); err != nil {
		t.Fatal(err)
	}
	if err := state.AllowUser(source1Path, innerPath, "allowed-user"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("MOVE", "/dav/source1/moveme", nil)
	req.Header.Set("Destination", "http://example.com/dav/source1/moved")
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/moveme")
	w := httptest.NewRecorder()
	status, err := webDAVHandler(w, req, &requestContext{User: user})
	if status != 0 && w.Code == 0 {
		w.Code = status
	}
	if w.Code >= 400 {
		t.Fatalf("MOVE status=%d err=%v", w.Code, err)
	}

	newInner := utils.IndexPathFromNormalized("/moved/inner/", true)
	if state.AccessPermitted(source1Path, newInner, "denied-user") {
		t.Fatal("denied-user should stay denied at relocated inner path")
	}
	if !state.AccessPermitted(source1Path, newInner, "allowed-user") {
		t.Fatal("allowed-user rule should relocate with the folder")
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("moved folder missing: %v", err)
	}
}

// setupOverwriteQuotaTest creates a 4-byte destination inside a 12 KiB accounted folder quota
// and an 18 KiB source outside it. Callers choose the MOVE headers.
func setupOverwriteQuotaTest(t *testing.T) (sourcePath string, user users.User, limitedQuotaID string) {
	t.Helper()
	sourcePath = setupDeleteQuotaTest(t)
	u, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"limited", "outside"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "limited", "keep.bin"), []byte("dest"), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "outside", "large.bin"), []byte(strings.Repeat("x", 18*1024)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	limited, err := state.CreateFolderQuota(sourcePath, "/limited", u.ID, 12*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&u, "Downloads", sourcePath, "/limited/keep.bin", "", 4); applyErr != nil {
		t.Fatal(applyErr)
	}
	return sourcePath, u, limited.ID
}

func TestWebDAV_MoveOverwriteRejectedPreservesDestination(t *testing.T) {
	sourcePath, user, limitedID := setupOverwriteQuotaTest(t)
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/keep.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/outside/large.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code != http.StatusInsufficientStorage {
		t.Fatalf("overwrite MOVE over quota: code=%d want 507", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "limited", "keep.bin"))
	if err != nil || string(got) != "dest" {
		t.Fatalf("destination overwritten or missing: err=%v got=%q", err, got)
	}
	if used, _ := state.GetQuotaCounterSnapshot(limitedID); used != 4 {
		t.Fatalf("limited quota usage=%d want 4 (dest preserved)", used)
	}
}

func TestWebDAV_MoveOverwriteFalseReturnsPreconditionBeforeQuota(t *testing.T) {
	sourcePath, user, limitedID := setupOverwriteQuotaTest(t)
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/keep.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/outside/large.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "F",
	})
	if code != http.StatusPreconditionFailed {
		t.Fatalf("Overwrite: F onto existing destination: code=%d want 412", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "limited", "keep.bin"))
	if err != nil || string(got) != "dest" {
		t.Fatalf("destination changed: err=%v got=%q", err, got)
	}
	if used, _ := state.GetQuotaCounterSnapshot(limitedID); used != 4 {
		t.Fatalf("limited quota usage=%d want 4", used)
	}
}

func TestWebDAV_MoveOverwriteWithinQuotaReplacesDestination(t *testing.T) {
	sourcePath, user, limitedID := setupOverwriteQuotaTest(t)
	small := filepath.Join(sourcePath, "outside", "small.bin")
	if err := os.WriteFile(small, []byte(strings.Repeat("y", 1024)), 0644); err != nil {
		t.Fatal(err)
	}
	if err := indexing.GetIndex("Downloads").RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/keep.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/outside/small.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("overwrite MOVE within quota: code=%d", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "limited", "keep.bin"))
	if err != nil || len(got) != 1024 {
		t.Fatalf("destination not replaced: err=%v len=%d", err, len(got))
	}
	// The replaced 4-byte destination is released by the delete accounting and the 1 KiB source is committed.
	if used, _ := state.GetQuotaCounterSnapshot(limitedID); used != 1024 {
		t.Fatalf("limited quota usage=%d want 1024", used)
	}
}

// Moving a charged file out of an accounted quota folder frees the folder's usage.
func TestWebDAV_MoveOutDebitsSourceFolderQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"box", "outside"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const size = 10 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "box", "file.bin"), []byte(strings.Repeat("m", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	box, err := state.CreateFolderQuota(sourcePath, "/box", user.ID, 50*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/box/file.bin", "", size); applyErr != nil {
		t.Fatal(applyErr)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/outside/file.bin"
	if code := doDownloadsWebDAV(t, &user, "MOVE", "/box/file.bin", nil, map[string]string{"Destination": destHeader}); code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("move out of quota folder: code=%d", code)
	}
	if used, _ := state.GetQuotaCounterSnapshot(box.ID); used != 0 {
		t.Fatalf("source quota usage after move out=%d want 0", used)
	}
}

// Moving within the same accounted quota folder must not change its usage.
func TestWebDAV_MoveWithinSourceFolderQuotaKeepsUsage(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "box"), 0755); mkErr != nil {
		t.Fatal(mkErr)
	}
	const size = 10 * 1024
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "box", "file.bin"), []byte(strings.Repeat("m", size)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	box, err := state.CreateFolderQuota(sourcePath, "/box", user.ID, 50*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if applyErr := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/box/file.bin", "", size); applyErr != nil {
		t.Fatal(applyErr)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/box/renamed.bin"
	if code := doDownloadsWebDAV(t, &user, "MOVE", "/box/file.bin", nil, map[string]string{"Destination": destHeader}); code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("rename within quota folder: code=%d", code)
	}
	if used, _ := state.GetQuotaCounterSnapshot(box.ID); used != size {
		t.Fatalf("quota usage after in-folder rename=%d want %d", used, size)
	}
}

// Renaming within one accounted folder quota must not walk the tree for destination admission
// or finalization; otherwise a huge tree hits the engine's measure bound and fails even
// though the quota delta is zero. The file count (51) exceeds the old measured bound of 50
// the engine no longer needs — in-root renames never measure (probe-guarded Finalize).
func TestWebDAV_MoveHugeDirectoryWithinQuotaRootSucceeds(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	hugeDir := filepath.Join(sourcePath, "box", "huge")
	if mkErr := os.MkdirAll(hugeDir, 0755); mkErr != nil {
		t.Fatal(mkErr)
	}
	fileCount := int64(51)
	for i := int64(0); i < fileCount; i++ {
		name := filepath.Join(hugeDir, fmt.Sprintf("f%06d", i))
		if writeErr := os.WriteFile(name, []byte("x"), 0644); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	box, err := state.CreateFolderQuota(sourcePath, "/box", user.ID, 500<<20, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, "/box/huge", "", fileCount); err != nil {
		t.Fatal(err)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/box/huge-renamed"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/box/huge", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("in-quota rename of huge directory: code=%d", code)
	}
	if _, statErr := os.Stat(filepath.Join(sourcePath, "box", "huge-renamed", "f000000")); statErr != nil {
		t.Fatalf("renamed tree missing: %v", statErr)
	}
	if used, _ := state.GetQuotaCounterSnapshot(box.ID); used != fileCount {
		t.Fatalf("quota usage after rename=%d want %d", used, fileCount)
	}
}

// A directory created moments ago has no index rollup yet. Moving it into a quota that it fits
// must succeed, using the measured (zero-byte) size rather than refusing with 507.
func TestWebDAV_MoveEmptyDirectoryWithoutRollupWithinQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sourcePath, "limited"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := state.CreateFolderQuota(sourcePath, "/limited", user.ID, 12*1024, databasequota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	if code := doDownloadsWebDAV(t, &user, "MKCOL", "/limited/a", nil, nil); code != http.StatusCreated {
		t.Fatalf("MKCOL: code=%d", code)
	}
	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/limited/b"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/limited/a", nil, map[string]string{
		"Destination": destHeader,
	})
	if code != http.StatusCreated && code != http.StatusNoContent {
		t.Fatalf("empty directory rename within quota: code=%d want 201", code)
	}
	if _, err := os.Stat(filepath.Join(sourcePath, "limited", "b")); err != nil {
		t.Fatalf("moved directory missing: %v", err)
	}
}

// If the source cannot be measured for a source-folder debit, the MOVE must be refused before the
// library deletes an overwritten destination. The destination must survive.
func TestWebDAV_MoveOverwriteSourceMeasureFailurePreservesDestination(t *testing.T) {
	// Root and Windows do not enforce the directory mode this test relies on.
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("directory permissions are not enforced for this user")
	}
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"box/locked", "outside"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "box", "locked", "a.bin"), []byte("a"), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(sourcePath, "outside", "keep.bin"), []byte("dest"), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	box, err := state.CreateFolderQuota(sourcePath, "/box", user.ID, 50*1024, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	// Make the subdirectory unreadable after indexing, so the source walk fails.
	locked := filepath.Join(sourcePath, "box", "locked")
	if chErr := os.Chmod(locked, 0); chErr != nil {
		t.Fatal(chErr)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0755) })

	destHeader := settings.Config.Http.BaseURL + "dav/Downloads/outside/keep.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/box", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code == http.StatusCreated || code == http.StatusNoContent {
		t.Fatalf("MOVE with unmeasurable source succeeded: code=%d", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "outside", "keep.bin"))
	if err != nil || string(got) != "dest" {
		t.Fatalf("destination lost: err=%v got=%q", err, got)
	}
	_ = box
}

// A destination outside the WebDAV prefix must be refused before the library can delete an existing
// file through a trimmed path. Here "/dav/Downloadslimited/keep.bin" trims to "limited/keep.bin".
func TestWebDAV_MoveDestinationOutsidePrefixRefusedBeforeOverwrite(t *testing.T) {
	sourcePath, user, _ := setupOverwriteQuotaTest(t)
	destHeader := settings.Config.Http.BaseURL + "dav/Downloadslimited/keep.bin"
	code := doDownloadsWebDAV(t, &user, "MOVE", "/outside/large.bin", nil, map[string]string{
		"Destination": destHeader,
		"Overwrite":   "T",
	})
	if code != http.StatusBadGateway {
		t.Fatalf("destination outside prefix: code=%d want 502", code)
	}
	got, err := os.ReadFile(filepath.Join(sourcePath, "limited", "keep.bin"))
	if err != nil || string(got) != "dest" {
		t.Fatalf("existing file was deleted or changed: err=%v got=%q", err, got)
	}
}

// quotaProbeStub replaces the filesystem probe and the clock behind webDAVQuota.
type quotaProbeStub struct {
	calls int
	usage webDAVQuotaUsage
	err   error
	now   time.Time
}

// stubWebDAVQuota installs a fresh quota cache for the duration of the test.
func stubWebDAVQuota(t *testing.T) *quotaProbeStub {
	t.Helper()
	stub := &quotaProbeStub{
		usage: webDAVQuotaUsage{used: 39000, available: 181000},
		now:   time.Unix(1_700_000_000, 0),
	}
	cache := newWebDAVQuotaCache(func(string) (webDAVQuotaUsage, error) {
		stub.calls++
		return stub.usage, stub.err
	})
	cache.now = func() time.Time { return stub.now }
	original := webDAVQuota
	webDAVQuota = cache
	t.Cleanup(func() { webDAVQuota = original })
	return stub
}

func quotaTestUser(sourcePath, scope string) *users.User {
	return &users.User{
		ID:                       1,
		FrontendUser:             users.FrontendUser{Username: "quotauser"},
		BackendScopes:            []users.BackendScope{{Path: sourcePath, Scope: scope}},
		BackendSourcePermissions: webDAVPermsForPaths(true, true, true, true, sourcePath),
		Version:                  users.SourcePermissionsMigrationVersion,
	}
}

// propfindQuota asks source1 for both quota properties, as `rclone about` does.
func propfindQuota(t *testing.T, user *users.User, path, depth string) string {
	t.Helper()
	body := `<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:prop><D:quota-available-bytes/><D:quota-used-bytes/></D:prop></D:propfind>`
	req := httptest.NewRequest("PROPFIND", "/dav/source1"+path, strings.NewReader(body))
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", path)
	req.Header.Set("Depth", depth)
	w := httptest.NewRecorder()
	if _, err := webDAVHandler(w, req, &requestContext{User: user}); err != nil {
		t.Fatalf("PROPFIND %q: %v", path, err)
	}
	if w.Code != http.StatusMultiStatus {
		t.Fatalf("PROPFIND %q: status %d, want 207", path, w.Code)
	}
	return w.Body.String()
}

// assertQuota checks that the response carries exactly one set of quota values.
func assertQuota(t *testing.T, body string, used, available uint64) {
	t.Helper()
	for _, want := range []string{
		fmt.Sprintf("<D:quota-used-bytes>%d</D:quota-used-bytes>", used),
		fmt.Sprintf("<D:quota-available-bytes>%d</D:quota-available-bytes>", available),
	} {
		if strings.Count(body, want) != 1 {
			t.Errorf("response should contain %q once: %s", want, body)
		}
	}
}

// assertNoQuota checks that requested quota properties are only reported as
// not found, i.e. as empty elements.
func assertNoQuota(t *testing.T, body string) {
	t.Helper()
	for _, name := range []string{"quota-used-bytes", "quota-available-bytes"} {
		for _, part := range strings.Split(body, name)[1:] {
			if len(part) > 1 && part[0] == '>' && part[1] >= '0' && part[1] <= '9' {
				t.Errorf("response must not contain a %s value: %s", name, body)
			}
		}
		if !strings.Contains(body, name) {
			t.Errorf("response should report %s as not found: %s", name, body)
		}
	}
	if !strings.Contains(body, "404 Not Found") {
		t.Errorf("expected 404 propstat: %s", body)
	}
}

func TestWebDAVQuota_Root(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stubWebDAVQuota(t)
	user := quotaTestUser(source1Path, "/")
	for _, path := range []string{"/", ""} {
		assertQuota(t, propfindQuota(t, user, path, "0"), 39000, 181000)
	}
}

func TestWebDAVQuota_NotOnChildren(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stub := stubWebDAVQuota(t)
	user := quotaTestUser(source1Path, "/")
	for _, path := range []string{"/public/", "/public/readme.txt"} {
		assertNoQuota(t, propfindQuota(t, user, path, "0"))
	}
	if stub.calls != 0 {
		t.Errorf("probe ran %d times for non-root paths, want 0", stub.calls)
	}

	listing := propfindQuota(t, user, "/", "1")
	if !strings.Contains(listing, "/dav/source1/public") {
		t.Fatalf("depth 1 listing has no children: %s", listing)
	}
	assertQuota(t, listing, 39000, 181000)
}

func TestWebDAVQuota_RestrictedScope(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stub := stubWebDAVQuota(t)
	assertNoQuota(t, propfindQuota(t, quotaTestUser(source1Path, "/public"), "/", "0"))
	if stub.calls != 0 {
		t.Errorf("probe ran %d times for a restricted scope, want 0", stub.calls)
	}
}

func TestWebDAVQuota_DisabledUsage(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stub := stubWebDAVQuota(t)
	original := settings.Config.Frontend.DisableUsedPercentage
	t.Cleanup(func() { settings.Config.Frontend.DisableUsedPercentage = original })
	settings.Config.Frontend.DisableUsedPercentage = true

	assertNoQuota(t, propfindQuota(t, quotaTestUser(source1Path, "/"), "/", "0"))
	if stub.calls != 0 {
		t.Errorf("probe ran %d times with usage hidden, want 0", stub.calls)
	}
}

func TestWebDAVQuota_Cache(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stub := stubWebDAVQuota(t)
	user := quotaTestUser(source1Path, "/")

	assertQuota(t, propfindQuota(t, user, "/", "0"), 39000, 181000)
	stub.usage = webDAVQuotaUsage{used: 40000, available: 180000}
	stub.now = stub.now.Add(webDAVQuotaTTL - time.Millisecond)
	assertQuota(t, propfindQuota(t, user, "/", "0"), 39000, 181000)
	if stub.calls != 1 {
		t.Fatalf("probe ran %d times within the TTL, want 1", stub.calls)
	}

	stub.now = stub.now.Add(time.Millisecond)
	assertQuota(t, propfindQuota(t, user, "/", "0"), 40000, 180000)
	if stub.calls != 2 {
		t.Fatalf("probe ran %d times after the TTL, want 2", stub.calls)
	}
}

func TestWebDAVQuota_ProbeFailure(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	user := quotaTestUser(source1Path, "/")

	t.Run("keeps the last valid value and backs off", func(t *testing.T) {
		stub := stubWebDAVQuota(t)
		assertQuota(t, propfindQuota(t, user, "/", "0"), 39000, 181000)

		stub.err = os.ErrPermission
		stub.now = stub.now.Add(webDAVQuotaTTL)
		assertQuota(t, propfindQuota(t, user, "/", "0"), 39000, 181000)
		stub.now = stub.now.Add(webDAVQuotaTTL - time.Millisecond)
		assertQuota(t, propfindQuota(t, user, "/", "0"), 39000, 181000)
		if stub.calls != 2 {
			t.Fatalf("probe ran %d times within the back-off, want 2", stub.calls)
		}

		stub.err = nil
		stub.usage = webDAVQuotaUsage{used: 40000, available: 180000}
		stub.now = stub.now.Add(time.Millisecond)
		assertQuota(t, propfindQuota(t, user, "/", "0"), 40000, 180000)
		if stub.calls != 3 {
			t.Fatalf("probe ran %d times after the back-off, want 3", stub.calls)
		}
	})

	t.Run("omits quota without a valid value", func(t *testing.T) {
		stub := stubWebDAVQuota(t)
		stub.err = os.ErrPermission
		assertNoQuota(t, propfindQuota(t, user, "/", "0"))
		assertNoQuota(t, propfindQuota(t, user, "/", "0"))
		if stub.calls != 1 {
			t.Fatalf("probe ran %d times within the back-off, want 1", stub.calls)
		}
	})
}

// waitQuota fails the test if done is not closed within a second.
func waitQuota(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestWebDAVQuota_Concurrent(t *testing.T) {
	want := webDAVQuotaUsage{used: 1, available: 2}
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	cache := newWebDAVQuotaCache(func(string) (webDAVQuotaUsage, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return want, nil
	})
	frozen := time.Unix(1_700_000_000, 0)
	cache.now = func() time.Time { return frozen }

	// getAll calls get from 32 goroutines and checks every result.
	getAll := func(want webDAVQuotaUsage, wantOK bool, what string) {
		t.Helper()
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() {
				if usage, ok := cache.get("/source"); ok != wantOK || usage != want {
					t.Errorf("%s: get = %+v, %v; want %+v, %v", what, usage, ok, want, wantOK)
				}
			})
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		waitQuota(t, done, what)
	}

	first := make(chan struct{})
	go func() {
		defer close(first)
		if usage, ok := cache.get("/source"); !ok || usage != want {
			t.Errorf("probing caller: get = %+v, %v", usage, ok)
		}
	}()
	waitQuota(t, started, "the probe to start")
	getAll(webDAVQuotaUsage{}, false, "callers during the first probe")

	unblock()
	waitQuota(t, first, "the probing caller")
	getAll(want, true, "callers after the probe")
	if got := calls.Load(); got != 1 {
		t.Errorf("concurrent callers ran %d probes, want 1", got)
	}
}

// A hung filesystem must not delay callers that can be served from the cache.
func TestWebDAVQuota_BlockedProbe(t *testing.T) {
	older := webDAVQuotaUsage{used: 1, available: 2}
	newer := webDAVQuotaUsage{used: 3, available: 4}
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	cache := newWebDAVQuotaCache(func(string) (webDAVQuotaUsage, error) {
		switch calls.Add(1) {
		case 1:
			return older, nil
		case 2:
			close(started)
		}
		<-release
		return newer, nil
	})
	now := time.Unix(1_700_000_000, 0)
	cache.now = func() time.Time { return now }

	if usage, ok := cache.get("/source"); !ok || usage != older {
		t.Fatalf("initial get = %+v, %v; want %+v", usage, ok, older)
	}
	now = now.Add(webDAVQuotaTTL) // no other goroutine is running yet

	first := make(chan struct{})
	go func() {
		defer close(first)
		if usage, ok := cache.get("/source"); !ok || usage != newer {
			t.Errorf("probing caller: get = %+v, %v; want %+v", usage, ok, newer)
		}
	}()
	waitQuota(t, started, "the second probe to start")

	second := make(chan struct{})
	go func() {
		defer close(second)
		if usage, ok := cache.get("/source"); !ok || usage != older {
			t.Errorf("get during the probe = %+v, %v; want %+v", usage, ok, older)
		}
	}()
	waitQuota(t, second, "a cached value during a blocked probe")

	unblock()
	waitQuota(t, first, "the probing caller")
	if usage, ok := cache.get("/source"); !ok || usage != newer {
		t.Errorf("get after the probe = %+v, %v; want %+v", usage, ok, newer)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("probe ran %d times, want 2", got)
	}
}

func TestWebDAVQuota_ProppatchRejected(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stubWebDAVQuota(t)
	body := `<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><D:quota-used-bytes>1</D:quota-used-bytes></D:prop></D:set></D:propertyupdate>`
	req := httptest.NewRequest("PROPPATCH", "/dav/source1/", strings.NewReader(body))
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/")
	status, err := webDAVHandler(httptest.NewRecorder(), req, &requestContext{User: quotaTestUser(source1Path, "/")})
	if status != http.StatusForbidden || err == nil {
		t.Errorf("PROPPATCH = %d, %v; want 403 with an error", status, err)
	}

	// The method is blocked before the library, but Patch must refuse on its own too.
	name := xml.Name{Space: "DAV:", Local: "quota-used-bytes"}
	propstats, err := (&filteredFile{}).Patch([]webdav.Proppatch{{Props: []webdav.Property{{XMLName: name}}}})
	if err != nil || len(propstats) != 1 || propstats[0].Status != http.StatusForbidden ||
		len(propstats[0].Props) != 1 || propstats[0].Props[0].XMLName != name {
		t.Errorf("Patch = %+v, %v; want one 403 propstat for %v", propstats, err, name)
	}
}

// The library's COPY calls Patch on the destination file, so it must not fail.
func TestWebDAVQuota_CopyStillWorks(t *testing.T) {
	source1Path, _ := setupWebDAVTestEnv(t)
	stubWebDAVQuota(t)
	req := httptest.NewRequest("COPY", "/dav/source1/public/readme.txt", nil)
	req.SetPathValue("source", "source1")
	req.SetPathValue("path", "/public/readme.txt")
	req.Header.Set("Destination", "/dav/source1/public/copy.txt")
	w := httptest.NewRecorder()
	if _, err := webDAVHandler(w, req, &requestContext{User: quotaTestUser(source1Path, "/")}); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusCreated {
		t.Fatalf("COPY status = %d, want 201", w.Code)
	}
	if got, err := os.ReadFile(filepath.Join(source1Path, "public", "copy.txt")); err != nil || string(got) != "public content" {
		t.Errorf("copied content = %q, %v", got, err)
	}
}

func TestProbeWebDAVQuota(t *testing.T) {
	dir := t.TempDir()
	usage, err := probeWebDAVQuota(dir)
	if err != nil || usage.used+usage.available == 0 {
		t.Errorf("probe = %+v, %v; want non-zero capacity", usage, err)
	}
	if _, err := probeWebDAVQuota(filepath.Join(dir, "missing")); err == nil {
		t.Error("probe of a missing path should fail")
	}
}
