package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/app"
	"github.com/gtsteffaniak/filebrowser/backend/internal/auth"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	_ "github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb" // Import to register SQL driver
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	libErrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"golang.org/x/crypto/bcrypt"
)

func setupTestEnv(t *testing.T) {
	lockWebGlobals(t)
	utils.BcryptCost = bcrypt.MinCost
	for _, src := range settings.Config.Server.Sources {
		if src == nil {
			continue
		}
		src.Config.DefaultEnabled = false
		src.Config.DefaultPermissions = nil
	}
	dbPath := filepath.Join(t.TempDir(), "test.sqlite")

	suppressQuickSetupAdmin(t)
	// Initialize state with SQLite database
	_, err := state.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	app.MustWireServices(state.Default())
	t.Cleanup(func() {
		state.Close()
	})
	stopTranscodeManagerOnCleanup(t)

	srv := &settings.Source{
		Path: "/srv",
		Name: "srv",
	}
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		"/srv": srv,
	}
	settings.Config.Server.Sources = []*settings.Source{srv}
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"srv": srv,
	}
	// Initialize user resolvers so users package can resolve source names
	settings.InitializeUserResolvers()
	settings.RecordConfigAccessGroupLocks()
	if err := state.ApplyYAMLAccessGroups(); err != nil {
		t.Fatal(err)
	}
	mockFileInfoFaster(t) // Mock FileInfoFasterFunc for this test
}

func testSessionToken(t *testing.T, user *users.User, duration time.Duration) string {
	t.Helper()
	if duration == 0 {
		duration = time.Hour * 2
	}
	tokenString, _, err := auth.MakeSignedTokenAPI(user, "WEB_TOKEN_"+utils.InsecureRandomIdentifier(4), duration, user.Permissions, true)
	if err != nil {
		t.Fatalf("MakeSignedTokenAPI: %v", err)
	}
	if err := state.RegisterSessionToken(tokenString, user.ID); err != nil {
		t.Fatalf("RegisterSessionToken: %v", err)
	}
	return tokenString
}

func mockFileInfoFaster(t *testing.T) {
	// Backup the original function
	originalFileInfoFaster := FileInfoFasterFunc
	// Defer restoration of the original function
	t.Cleanup(func() { FileInfoFasterFunc = originalFileInfoFaster })

	// Mock the function to skip execution
	FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
		return &iteminfo.ExtendedFileInfo{
			FileInfo: iteminfo.FileInfo{
				Path: opts.Path,
				ItemInfo: iteminfo.ItemInfo{
					Name: "mocked_file",
					Size: 12345,
				},
			},
		}, nil
	}
}

func TestWithAdminHelper(t *testing.T) {
	setupTestEnv(t)
	// Mock a user who has admin permissions
	adminUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username:    "admin",
			Permissions: users.Permissions{Admin: true}, // Ensure the user is an admin
		},
	}
	nonAdminUser := &users.User{
		ID: 2,
		FrontendUser: users.FrontendUser{
			Username:    "non-admin",
			Permissions: users.Permissions{Admin: false}, // Non-admin user
		},
	}
	// Save the users to the mock database
	if err := state.CreateUser(adminUser, ""); err != nil {
		t.Fatal("failed to create admin user:", err)
	}
	// CreateUser runs ApplyUserDefaults, which replaces permissions from global UserDefaults.
	adminUser.Permissions = users.Permissions{Admin: true}
	if err := state.UpdateUser(adminUser, "", "permissions"); err != nil {
		t.Fatal("failed to set admin permissions:", err)
	}
	if err := state.CreateUser(nonAdminUser, ""); err != nil {
		t.Fatal("failed to create non-admin user:", err)
	}
	nonAdminUser.Permissions = users.Permissions{Admin: false}
	if err := state.UpdateUser(nonAdminUser, "", "permissions"); err != nil {
		t.Fatal("failed to set non-admin permissions:", err)
	}
	// Test cases for different scenarios
	testCases := []struct {
		name               string
		expectedStatusCode int
		user               *users.User
	}{
		{
			name:               "Admin access allowed",
			expectedStatusCode: http.StatusOK, // Admin should be able to access
			user:               adminUser,
		},
		{
			name:               "Non-admin access forbidden",
			expectedStatusCode: http.StatusForbidden, // Non-admin should be forbidden
			user:               nonAdminUser,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tokenString := testSessionToken(t, tc.user, time.Hour*2)

			handler := withAdmin(mockHandler)

			recorder := httptest.NewRecorder()
			req, err := http.NewRequest(http.MethodGet, "/users", http.NoBody)
			if err != nil {
				t.Fatalf("Error creating request: %v", err)
			}
			req.AddCookie(&http.Cookie{
				Name:  "filebrowser_quantum_jwt",
				Value: tokenString,
			})

			handler(recorder, req)

			if recorder.Code != tc.expectedStatusCode {
				t.Errorf("\"%v\" expected status code %d, got %d", tc.name, tc.expectedStatusCode, recorder.Code)
			}
		})
	}
}

func TestPublicShare_RejectsRevokedJWT(t *testing.T) {
	setupTestEnv(t)

	victim := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "victim",
			Permissions: users.Permissions{Api: true},
		},
		BackendScopes: []users.BackendScope{
			{Path: "/srv", Scope: "/"},
		},
	}
	if err := state.CreateUser(victim, ""); err != nil {
		t.Fatal("failed to create victim user:", err)
	}
	victim.Permissions = users.Permissions{Api: true, Share: true}
	if err := state.UpdateUser(victim, "", "permissions"); err != nil {
		t.Fatal("failed to set victim permissions:", err)
	}

	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })

	tokenString := testSessionToken(t, victim, time.Hour*2)

	shareLink := &share.Share{
		ShareSettings: share.ShareSettings{
			ShareLimits: share.ShareLimits{
				SourceName:       "srv",
				AllowedUsernames: []string{"victim"},
			},
		},
		ShareColumns: share.ShareColumns{
			Hash: "revoked_jwt_hash",
			Path: "/",
		},
		SourcePath: "/srv",
		UserID:     victim.ID,
	}
	if err := state.CreateShare(shareLink); err != nil {
		t.Fatal("failed to create share:", err)
	}

	handler := withHashFile(publicGetResourceHandler)

	makeRequest := func(jwt string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/public/api/resources?hash=revoked_jwt_hash&path=/", http.NoBody)
		req.AddCookie(&http.Cookie{
			Name:  "filebrowser_quantum_jwt",
			Value: jwt,
		})
		handler(recorder, req)
		return recorder
	}

	// Valid token: allow-listed user can access the share.
	rec := makeRequest(tokenString)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token: expected status %d, got %d", http.StatusOK, rec.Code)
	}

	if err := state.RevokeToken(tokenString); err != nil {
		t.Fatalf("failed to revoke token: %v", err)
	}

	// Revoked token must not resurrect the victim on public-share routes.
	rec = makeRequest(tokenString)
	if rec.Code == http.StatusOK {
		t.Fatalf("revoked token: expected non-200 status, got %d (JWT resurrection bypass)", rec.Code)
	}
}

func TestExtractUserFromExpiredToken_RejectsRevokedJWT(t *testing.T) {
	_, tokenString := issueExtractUserTestToken(t, time.Hour*2)
	if err := state.RevokeToken(tokenString); err != nil {
		t.Fatalf("failed to revoke token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources", http.NoBody)
	req.AddCookie(&http.Cookie{
		Name:  "filebrowser_quantum_jwt",
		Value: tokenString,
	})

	data := &requestContext{}
	if got := extractUserFromExpiredToken(req, data); got != nil {
		t.Fatalf("extractUserFromExpiredToken() = user %q, want nil for revoked token", got.Username)
	}
}

func TestExtractUserFromExpiredToken_AcceptsExpiredNonRevoked(t *testing.T) {
	user, tokenString := issueExtractUserTestToken(t, -time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources", http.NoBody)
	req.AddCookie(&http.Cookie{
		Name:  "filebrowser_quantum_jwt",
		Value: tokenString,
	})

	data := &requestContext{}
	got := extractUserFromExpiredToken(req, data)
	if got == nil {
		t.Fatal("extractUserFromExpiredToken() = nil, want user for expired non-revoked token")
	}
	if got.Username != user.Username {
		t.Fatalf("extractUserFromExpiredToken() username = %q, want %q", got.Username, user.Username)
	}
}

func TestExtractUserFromExpiredToken_RejectsRevokedExpired(t *testing.T) {
	_, tokenString := issueExtractUserTestToken(t, -time.Hour)
	if err := state.RevokeToken(tokenString); err != nil {
		t.Fatalf("failed to revoke token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources", http.NoBody)
	req.AddCookie(&http.Cookie{
		Name:  "filebrowser_quantum_jwt",
		Value: tokenString,
	})

	data := &requestContext{}
	if got := extractUserFromExpiredToken(req, data); got != nil {
		t.Fatalf("extractUserFromExpiredToken() = user %q, want nil for revoked expired token", got.Username)
	}
}

func TestExtractUserFromExpiredToken_RejectsPastGrace(t *testing.T) {
	_, tokenString := issueExtractUserTestToken(t, -(state.BearerTokenGrace + time.Minute))

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources", http.NoBody)
	req.AddCookie(&http.Cookie{
		Name:  "filebrowser_quantum_jwt",
		Value: tokenString,
	})

	data := &requestContext{}
	if got := extractUserFromExpiredToken(req, data); got != nil {
		t.Fatalf("extractUserFromExpiredToken() = user %q, want nil for token expired past grace", got.Username)
	}
}

func issueExtractUserTestToken(t *testing.T, duration time.Duration) (*users.User, string) {
	t.Helper()
	setupTestEnv(t)

	stored := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "victim",
			Permissions: users.Permissions{Api: true},
		},
	}
	if err := state.CreateUser(stored, ""); err != nil {
		t.Fatal("failed to create user:", err)
	}
	user, err := state.GetUserByUsername("victim")
	if err != nil {
		t.Fatal("failed to load user:", err)
	}
	user.Permissions = users.Permissions{Api: true}
	if err = state.UpdateUser(&user, "", "permissions"); err != nil {
		t.Fatal("failed to set user permissions:", err)
	}
	user, err = state.GetUserByUsername("victim")
	if err != nil {
		t.Fatal("failed to reload user:", err)
	}

	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })

	tokenString := testSessionToken(t, &user, duration)
	return &user, tokenString
}

func TestPublicShareHandlerAuthentication(t *testing.T) {
	setupTestEnv(t)

	const passwordBcrypt = "$2y$10$TFAmdCbyd/mEZDe5fUeZJu.MaJQXRTwdqb/IQV.eTn6dWrF58gCSe" // bcrypt hashed password
	const accentedPasswordBcrypt = "$2b$04$JaVUkztbmWKgV8GsSvRorettpNHrc0BvYV3/oARpepfoanKbqt5zi"

	// Create and save a dummy user (shares reference owner by UserID)
	dummyUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username:    "testuser",
			Permissions: users.Permissions{Admin: false},
		},
		BackendScopes: []users.BackendScope{
			{Path: "/srv", Scope: "/"}, // Must match SourceMap key (canonical path, no trailing slash)
		},
	}
	if err := state.CreateUser(dummyUser, ""); err != nil {
		t.Fatal("failed to create dummy user:", err)
	}
	dummyUser.Permissions = users.Permissions{Share: true}
	if err := state.UpdateUser(dummyUser, "", "permissions"); err != nil {
		t.Fatal("failed to set dummy user permissions:", err)
	}

	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })

	testCases := []struct {
		name               string
		share              *share.Share
		token              string
		password           string
		extraHeaders       map[string]string
		expectedStatusCode int
	}{
		{
			name: "Public share, no auth required",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "public_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
			},
			expectedStatusCode: http.StatusOK, // zero means 200 on helpers
		},
		{
			name: "Private share, valid password",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "pw_and_token_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
				PasswordHash: passwordBcrypt,
			},
			extraHeaders: map[string]string{
				"X-SHARE-PASSWORD": "password",
			},
			expectedStatusCode: http.StatusOK, // zero means 200 on helpers
		},
		{
			name: "Private share, no auth provided",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "private_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
				PasswordHash: passwordBcrypt,
			},
			expectedStatusCode: http.StatusUnauthorized,
		},
		{
			name: "Private share, download token rejected on listing route",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "token_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
				PasswordHash: passwordBcrypt,
			},
			token:              "download-token-placeholder",
			expectedStatusCode: http.StatusUnauthorized,
		},
		{
			name: "Private share, invalid password",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "pw_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
				PasswordHash: passwordBcrypt,
			},
			extraHeaders: map[string]string{
				"X-SHARE-PASSWORD": "wrong-password",
			},
			expectedStatusCode: http.StatusUnauthorized,
		},
		{
			name: "Private share, valid encoded non-ASCII password",
			share: &share.Share{
				ShareSettings: share.ShareSettings{
					ShareLimits: share.ShareLimits{SourceName: "srv"},
				},
				ShareColumns: share.ShareColumns{Hash: "accented_password_hash", Path: "/"},
				SourcePath:   "/srv",
				UserID:       1,
				PasswordHash: accentedPasswordBcrypt,
			},
			extraHeaders: map[string]string{
				"X-SHARE-PASSWORD": "pass%C3%A9",
			},
			expectedStatusCode: http.StatusOK,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := state.CreateShare(tc.share); err != nil {
				t.Fatal("failed to save share:", err)
			}

			recorder := httptest.NewRecorder()
			handler := withHashFile(publicGetResourceHandler)

			token := tc.token
			if tc.name == "Private share, download token rejected on listing route" {
				minted, _, err := mintShareDownloadAccessToken(tc.share.Hash, time.Hour, 0)
				if err != nil {
					t.Fatalf("mintShareDownloadAccessToken: %v", err)
				}
				token = minted
			}

			req := newTestRequest(t, tc.share.Hash, token, tc.password, tc.extraHeaders)

			// Serve the request
			handler(recorder, req)

			if recorder.Code != tc.expectedStatusCode {
				t.Errorf("expected status code %d, got %d", tc.expectedStatusCode, recorder.Code)
			}
		})
	}
}

// Helper function to create a new HTTP request with optional parameters
func newTestRequest(t *testing.T, hash, token, password string, headers map[string]string) *http.Request {
	req := newHTTPRequest(t, hash, func(r *http.Request) {
		// Set query parameters based on provided values
		q := r.URL.Query()
		q.Set("path", "/")
		q.Set("hash", hash)
		if token != "" {
			q.Set("token", token)
		}
		if password != "" {
			q.Set("password", password)
		}
		r.URL.RawQuery = q.Encode()

		// Set any extra headers if provided
		for key, value := range headers {
			r.Header.Set(key, value)
		}
	})
	return req
}

func mockHandler(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
	return http.StatusOK, nil // mock response
}

// Modify newHTTPRequest to accept the hash and use it in the URL path.
func newHTTPRequest(t *testing.T, hash string, requestModifiers ...func(*http.Request)) *http.Request {
	t.Helper()
	url := "/public/share/" + hash + "/" // Dynamically include the hash in the URL path
	r, err := http.NewRequest(http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	for _, modify := range requestModifiers {
		modify(r)
	}
	return r
}

func TestPublicGetResourceChecksum(t *testing.T) {
	setupTestEnv(t)

	filePath := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(filePath, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalFileInfoFaster := FileInfoFasterFunc
	t.Cleanup(func() { FileInfoFasterFunc = originalFileInfoFaster })
	FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
		return &iteminfo.ExtendedFileInfo{
			FileInfo: iteminfo.FileInfo{
				Path: opts.Path,
				ItemInfo: iteminfo.ItemInfo{
					Name: "a.txt",
					Type: "text/plain",
				},
			},
			RealPath: filePath,
		}, nil
	}

	newOwner := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "checksum_owner",
			Permissions: users.Permissions{Admin: false},
		},
		BackendScopes: []users.BackendScope{{Path: "/srv", Scope: "/"}},
	}
	if err := state.CreateUser(newOwner, ""); err != nil {
		t.Fatal("failed to save user:", err)
	}
	ownerValue, err := state.GetUserByUsername("checksum_owner")
	if err != nil {
		t.Fatal(err)
	}
	owner := &ownerValue
	owner.Permissions = users.Permissions{Share: true}
	if err := state.UpdateUser(owner, "", "permissions"); err != nil {
		t.Fatal("failed to set checksum owner permissions:", err)
	}

	if err := state.CreateShare(&share.Share{
		ShareSettings: share.ShareSettings{ShareLimits: share.ShareLimits{SourceName: "srv"}},
		ShareColumns:  share.ShareColumns{Hash: "checksum_hash", Path: "/"},
		SourcePath:    "/srv",
		UserID:        owner.ID,
	}); err != nil {
		t.Fatal("failed to create share:", err)
	}

	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })

	t.Run("anonymous", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		req := newTestRequest(t, "checksum_hash", "", "", nil)
		q := req.URL.Query()
		q.Set("checksum", "md5")
		req.URL.RawQuery = q.Encode()
		withHashFile(publicGetResourceHandler)(recorder, req)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("expected status %d, got %d body=%s", http.StatusUnauthorized, recorder.Code, recorder.Body.String())
		}
	})

	t.Run("authenticated", func(t *testing.T) {
		token := testSessionToken(t, owner, time.Hour)
		recorder := httptest.NewRecorder()
		req := newTestRequest(t, "checksum_hash", "", "", map[string]string{
			"Authorization": "Bearer " + token,
		})
		q := req.URL.Query()
		q.Set("checksum", "md5")
		req.URL.RawQuery = q.Encode()
		withHashFile(publicGetResourceHandler)(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, recorder.Code, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), "b1946ac92492d2347c6235b4d2611184") {
			t.Fatalf("checksum missing from response: %s", recorder.Body.String())
		}
	})
}

func TestWithTimeoutReturnsJSONTimeoutReason(t *testing.T) {
	t.Parallel()
	timeout := 50 * time.Millisecond
	handler := withTimeout(timeout, func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		<-r.Context().Done()
		return http.StatusOK, nil
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusRequestTimeout {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestTimeout)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q", ct)
	}

	var body HttpResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.Status != http.StatusRequestTimeout {
		t.Fatalf("body.status = %d", body.Status)
	}
	if body.Message != "request timed out after "+timeout.String() {
		t.Fatalf("body.message = %q, want request timed out after %q", body.Message, timeout.String())
	}
}

func TestWithTimeoutHandlerErrorBeforeDeadline(t *testing.T) {
	t.Parallel()
	handler := withTimeout(time.Second, func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		return http.StatusBadRequest, context.Canceled
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	var body HttpResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.Message != context.Canceled.Error() {
		t.Fatalf("body.message = %q", body.Message)
	}
}

// TestPublicUploadShareReadRoutesDoNotRevealMissingPaths checks that an upload share answers the
// same 404 for a path that exists and for one that does not, so neither the status nor the body
// shows what is in the share.
func TestPublicUploadShareReadRoutesDoNotRevealMissingPaths(t *testing.T) {
	setupTestEnv(t)

	originalFileInfoFaster := FileInfoFasterFunc
	t.Cleanup(func() { FileInfoFasterFunc = originalFileInfoFaster })
	// existingPathErr is what the lookup returns for the path that exists; a missing path is
	// always os.ErrNotExist. uploadLookups counts lookups made for the upload share.
	var existingPathErr error
	uploadLookups := 0
	FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
		if opts.ShareHash == "upload_lookup_hash" {
			uploadLookups++
		}
		if strings.HasSuffix(strings.TrimSuffix(opts.Path, "/"), "missing.txt") {
			return nil, os.ErrNotExist
		}
		if existingPathErr != nil {
			return nil, existingPathErr
		}
		return &iteminfo.ExtendedFileInfo{
			FileInfo: iteminfo.FileInfo{
				Path: opts.Path,
				ItemInfo: iteminfo.ItemInfo{
					Name: "private.txt",
					Type: "text/plain",
				},
			},
		}, nil
	}

	newOwner := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "upload_lookup_owner",
			Permissions: users.Permissions{Admin: false},
		},
		BackendScopes: []users.BackendScope{{Path: "/srv", Scope: "/"}},
	}
	if err := state.CreateUser(newOwner, ""); err != nil {
		t.Fatal("failed to save user:", err)
	}
	owner, err := state.GetUserByUsername("upload_lookup_owner")
	if err != nil {
		t.Fatal(err)
	}
	owner.Permissions = users.Permissions{Share: true}
	if err := state.UpdateUser(&owner, "", "permissions"); err != nil {
		t.Fatal("failed to set upload lookup owner permissions:", err)
	}

	for hash, shareType := range map[string]string{"upload_lookup_hash": "upload", "normal_lookup_hash": ""} {
		if err := state.CreateShare(&share.Share{
			ShareSettings: share.ShareSettings{
				ShareLimits:       share.ShareLimits{SourceName: "srv"},
				FrontendShareInfo: share.FrontendShareInfo{ShareType: shareType},
			},
			ShareColumns: share.ShareColumns{Hash: hash, Path: "/"},
			SourcePath:   "/srv",
			UserID:       owner.ID,
		}); err != nil {
			t.Fatal("failed to create share:", err)
		}
	}

	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })

	routes := []struct {
		route   string
		handler handleFunc
	}{
		{"/public/api/resources", publicGetResourceHandler},
		{"/public/api/resources/items", publicItemsGetHandler},
		{"/public/api/resources/preview", publicPreviewHandler},
		{"/public/api/resources/preview/text", publicTextPreviewHandler},
		{"/public/api/raw", publicDownloadHandler},
		{"/public/api/media/lyrics", publicLyricsHandler},
	}
	// answer drives the handler through withHashFile. Wrapping in the global
	// HEAD guard mirrors production: even if a HEAD reached the handler, it
	// must answer identically (404, no body) for existing and missing paths.
	answer := func(method, hash, route, path, extraQuery string, handler handleFunc) (int, string, string) {
		req := httptest.NewRequest(method, route+"?hash="+hash+"&path="+path+extraQuery, nil)
		recorder := httptest.NewRecorder()
		headGuardMiddleware(withHashFile(handler)).ServeHTTP(recorder, req)
		return recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.String()
	}
	originalDisablePreviews := settings.Config.Server.DisablePreviews
	t.Cleanup(func() { settings.Config.Server.DisablePreviews = originalDisablePreviews })
	lookupResults := []struct {
		name string
		err  error
	}{
		{"lookup ok", nil},
		{"access denied", libErrors.ErrAccessDenied},
		{"path escapes scope", libErrors.ErrPathEscapesScope},
		{"permission denied", os.ErrPermission},
		{"index error", errors.New("index error")},
	}
	for _, previewsDisabled := range []bool{false, true} {
		settings.Config.Server.DisablePreviews = previewsDisabled
		for _, lookup := range lookupResults {
			existingPathErr = lookup.err
			for _, rt := range routes {
				for _, method := range []string{http.MethodGet, http.MethodHead} {
					for _, extraQuery := range []string{"", "&content=true"} {
						name := fmt.Sprintf("%s %s previews disabled=%v lookup=%s query=%q", method, rt.route, previewsDisabled, lookup.name, extraQuery)
						existingStatus, existingType, existingBody := answer(method, "upload_lookup_hash", rt.route, "/private.txt", extraQuery, rt.handler)
						missingStatus, missingType, missingBody := answer(method, "upload_lookup_hash", rt.route, "/missing.txt", extraQuery, rt.handler)
						// HEAD is stopped by the global guard (405) before any
						// lookup; GET is concealed with 404 by the share gate.
						// Either way existing and missing paths must be
						// indistinguishable.
						wantMissing := http.StatusNotFound
						if method == http.MethodHead {
							wantMissing = http.StatusMethodNotAllowed
						}
						if missingStatus != wantMissing {
							t.Errorf("upload share %s missing path: expected %d, got %d", name, wantMissing, missingStatus)
						}
						if existingStatus != missingStatus || existingType != missingType || existingBody != missingBody {
							t.Errorf("upload share %s: existing and missing paths differ: existing=%d %q %q, missing=%d %q %q",
								name, existingStatus, existingType, existingBody, missingStatus, missingType, missingBody)
						}
						if strings.Contains(strings.ToLower(existingBody), "upload") {
							t.Errorf("upload share %s: body mentions upload shares: %q", name, existingBody)
						}
					}
				}
			}
		}
	}
	if uploadLookups != 0 {
		t.Errorf("upload share read routes looked the path up %d times; expected none", uploadLookups)
	}
	// Normal shares still serve an existing path and answer 404 for a missing one.
	existingPathErr = nil
	settings.Config.Server.DisablePreviews = originalDisablePreviews
	if got, _, body := answer(http.MethodGet, "normal_lookup_hash", "/public/api/resources", "/private.txt", "", publicGetResourceHandler); got != http.StatusOK {
		t.Errorf("normal share existing path: expected 200, got %d %q", got, body)
	}
	if got, _, _ := answer(http.MethodGet, "normal_lookup_hash", "/public/api/resources", "/missing.txt", "", publicGetResourceHandler); got != http.StatusNotFound {
		t.Errorf("normal share missing path: expected 404, got %d", got)
	}
	for _, itemPath := range []string{"/", "/subdir"} {
		if got, _, body := answer(http.MethodGet, "upload_lookup_hash", "/public/api/resources/items", itemPath, "", publicItemsGetHandler); got != http.StatusNotFound {
			t.Errorf("upload share items %q: expected 404, got %d %q", itemPath, got, body)
		}
	}
	srvRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(srvRoot, "visible.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	itemsOwner := owner
	itemsOwner.BackendScopes = []users.BackendScope{{Path: srvRoot, Scope: "/"}}
	if err := state.EnsurePolicyFromUserScopes(&itemsOwner); err != nil {
		t.Fatal(err)
	}
	indexing.SetTestIndex("srv", srvRoot)
	t.Cleanup(indexing.ClearTestIndices)
	idx := indexing.GetIndex("srv")
	if idx == nil {
		t.Fatal("expected test index for srv")
	}
	idx.Config.ResolvedRules.IndexingDisabled = true
	shareRootIndex := idx.MakeIndexPath(srvRoot, true)
	if err := state.AllowUser(srvRoot, shareRootIndex, itemsOwner.Username); err != nil {
		t.Fatal(err)
	}
	itemsCtx := &Context{
		ShareUser: &itemsOwner,
		IndexPath: shareRootIndex.String(),
		Share: share.Share{
			SourcePath: "/srv",
			ShareSettings: share.ShareSettings{
				ShareLimits:       share.ShareLimits{SourceName: "srv"},
				FrontendShareInfo: share.FrontendShareInfo{},
			},
		},
	}
	itemsRec := httptest.NewRecorder()
	itemsReq := httptest.NewRequest(http.MethodGet, "/public/api/resources/items?hash=normal_lookup_hash&path=/", nil)
	if status, err := publicItemsGetHandler(itemsRec, itemsReq, itemsCtx); status != http.StatusOK || err != nil {
		t.Errorf("normal share items root: expected 200, got %d %v %q", status, err, itemsRec.Body.String())
	} else if ct := itemsRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") || !strings.Contains(itemsRec.Body.String(), "visible.txt") {
		t.Errorf("normal share items root: expected JSON listing with visible.txt, got %q %q", ct, itemsRec.Body.String())
	}
}

// TestHeadGuardRejectsNonAllowListedRoutes pins the global HEAD gate (M4):
// stdlib ServeMux answers HEAD for every "GET ..." pattern, so without the
// guard a HEAD reaches handlers that never opted into HEAD semantics —
// leaking existence oracles on public shares. Only the download and stream
// routes (whose handlers intentionally implement HEAD) may pass.
func TestHeadGuardRejectsNonAllowListedRoutes(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	guarded := headGuardMiddleware(inner)

	for _, path := range []string{
		"/api/resources",
		"/api/resources/items",
		"/api/raw",
		"/public/api/resources",
		"/public/api/resources/items",
		"/public/api/raw",
		"/public/api/media/lyrics",
		"/api/media/metadata",
		"/api/users",
		"/static/app.js",
		"/swagger/",
		"/",
	} {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("HEAD %s: expected 405, got %d", path, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "GET" {
			t.Errorf("HEAD %s: expected Allow: GET, got %q", path, allow)
		}
	}

	// Allow-listed routes still reach their handlers.
	for _, path := range []string{
		"/api/resources/download",
		"/public/api/resources/download",
		"/api/media/stream",
		"/public/api/media/stream",
	} {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("HEAD %s (allow-listed): expected 200 from inner handler, got %d", path, rec.Code)
		}
	}

	// Non-HEAD methods are never affected, including on guarded routes.
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(method, "/api/resources", nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s /api/resources: expected 200 from inner handler, got %d", method, rec.Code)
		}
	}
}

// TestHeadGuardAppliesThroughServeMux exercises the guard composed with a
// real ServeMux using stdlib "GET ..." method patterns — including the
// StripPrefix-mounted public API and a WebDAV-style method-less mount, whose
// HEAD must pass through to the WebDAV permission check, not stop at 405.
func TestHeadGuardAppliesThroughServeMux(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mux := http.NewServeMux()
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /resources", ok)
	apiMux.HandleFunc("GET /resources/download", ok)
	mux.Handle("/api/", http.StripPrefix("/api", apiMux))

	publicApiMux := http.NewServeMux()
	publicApiMux.HandleFunc("GET /resources", ok)
	publicApiMux.HandleFunc("GET /resources/items", ok)
	publicApiMux.HandleFunc("GET /media/stream", ok)
	publicRoutes := http.NewServeMux()
	publicRoutes.Handle("/api/", http.StripPrefix("/api", publicApiMux))
	mux.Handle("/public/", http.StripPrefix("/public", publicRoutes))

	// WebDAV mount: method-less pattern, exactly like the real registration.
	mux.Handle("/dav/{source}/{path...}", ok)

	guarded := muxWithMiddleware(mux)

	cases := []struct {
		path string
		want int
	}{
		{"/api/resources", http.StatusMethodNotAllowed},
		{"/api/resources/download", http.StatusOK},
		{"/public/api/resources", http.StatusMethodNotAllowed},
		{"/public/api/resources/items", http.StatusMethodNotAllowed},
		{"/public/api/media/stream", http.StatusOK},
		{"/dav/srv/file.txt", http.StatusOK},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("HEAD %s through mux: expected %d, got %d", tc.path, tc.want, rec.Code)
		}
	}

	// GET still flows on every guarded route.
	for _, path := range []string{"/api/resources", "/public/api/resources/items"} {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s through mux: expected 200, got %d", path, rec.Code)
		}
	}
}

// TestPublicUploadShareReadHandlersAnswerNotFound calls the five handlers directly, as the second
// line behind the middleware, with previews enabled and disabled. Each must answer the same 404
// as a missing path whatever the preview settings are.
func TestPublicUploadShareReadHandlersAnswerNotFound(t *testing.T) {
	lockWebGlobals(t)
	originalDisablePreviews := settings.Config.Server.DisablePreviews
	t.Cleanup(func() { settings.Config.Server.DisablePreviews = originalDisablePreviews })

	handlers := map[string]handleFunc{
		"resources":    publicGetResourceHandler,
		"items":        publicItemsGetHandler,
		"preview":      publicPreviewHandler,
		"preview text": publicTextPreviewHandler,
		"raw":          publicDownloadHandler,
		"lyrics":       publicLyricsHandler,
	}
	for _, previewsDisabled := range []bool{false, true} {
		for _, thumbnailsDisabled := range []bool{false, true} {
			settings.Config.Server.DisablePreviews = previewsDisabled
			for name, handler := range handlers {
				d := &Context{Share: share.Share{ShareSettings: share.ShareSettings{
					FrontendShareInfo: share.FrontendShareInfo{ShareType: "upload"},
				}}}
				d.Share.DisableThumbnails = thumbnailsDisabled
				req := httptest.NewRequest(http.MethodGet, "/public/api/x?hash=h&path=/private.txt", nil)
				status, err := handler(httptest.NewRecorder(), req, d)
				if status != http.StatusNotFound || err == nil || !errors.Is(err, libErrors.ErrShareNotFound) {
					t.Errorf("%s (previews disabled=%v, thumbnails disabled=%v): expected 404 %v, got %d %v",
						name, previewsDisabled, thumbnailsDisabled, libErrors.ErrShareNotFound, status, err)
				}
			}
		}
	}
}
