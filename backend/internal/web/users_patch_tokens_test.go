package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

func createPatchAdmin(t *testing.T) *users.User {
	t.Helper()
	admin := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "admin",
			LoginMethod: users.LoginMethodOidc,
		},
	}
	if err := state.CreateUser(admin, ""); err != nil {
		t.Fatal(err)
	}
	admin.Permissions = users.Permissions{Admin: true}
	if err := state.UpdateUser(admin, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	return admin
}

func patchUserPermissions(t *testing.T, admin *users.User, username, permissions string) {
	t.Helper()
	body := []byte(`{"which":["permissions"],"data":{"permissions":` + permissions + `}}`)
	req := httptest.NewRequest(http.MethodPatch, "/api/users?username="+username, bytes.NewReader(body))
	if status, err := userPatchHandler(httptest.NewRecorder(), req, &Context{User: admin}); status != http.StatusNoContent {
		t.Fatalf("patch permissions %s: status=%d err=%v, want %d", permissions, status, err, http.StatusNoContent)
	}
}

func assertNoStoredTokens(t *testing.T, username string) users.User {
	t.Helper()
	stored, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	users.EachNamedToken(stored.Tokens, func(name string, _ users.AuthToken) {
		t.Errorf("revoked token %q is still stored on the user", name)
	})
	return stored
}

// Removing the api permission revokes the user's API tokens. They must also leave the user's
// token list: a revoked token that is still listed can be copied but never works (#3588).
func TestUserPatchRemovingApiPermissionDeletesTokens(t *testing.T) {
	setupTestEnv(t)
	admin := createPatchAdmin(t)

	user := createTokenAuthUser(t, "api-user", users.Permissions{Api: true, Share: true})
	tokenString := registerApiToken(t, user, "sync", users.Permissions{}, true, nil)

	patchUserPermissions(t, admin, "api-user", `{"api":false,"share":true}`)

	if !state.IsTokenRevoked(tokenString) {
		t.Fatal("token was not revoked when the api permission was removed")
	}
	stored := assertNoStoredTokens(t, "api-user")
	if stored.Permissions.Api || !stored.Permissions.Share {
		t.Fatalf("permissions after removing api: %+v, want api off and share on", stored.Permissions)
	}

	patchUserPermissions(t, admin, "api-user", `{"api":true,"share":true}`)

	stored, err := state.GetUserByUsername("api-user")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/tokens", http.NoBody)
	if status, _ := listApiTokensHandler(rec, req, &Context{User: &stored}); status != http.StatusNotFound {
		t.Fatalf("token list after the api permission was granted again: status=%d body=%s, want %d (no tokens)", status, rec.Body.String(), http.StatusNotFound)
	}
}

// A user without the api permission can still hold revoked API tokens: ones a failed delete
// left behind, or ones revoked before #3588 was fixed. Saving that user's permissions again
// deletes them, so a failed delete can be retried.
func TestUserPatchPermissionsDeletesLeftoverApiTokens(t *testing.T) {
	setupTestEnv(t)
	admin := createPatchAdmin(t)

	user := createTokenAuthUser(t, "leftover-user", users.Permissions{Share: true})
	tokenString := registerApiToken(t, user, "old-sync", users.Permissions{}, true, nil)
	if err := state.RevokeToken(tokenString); err != nil {
		t.Fatal(err)
	}

	patchUserPermissions(t, admin, "leftover-user", `{"api":false,"share":true}`)

	assertNoStoredTokens(t, "leftover-user")
	if !state.IsTokenRevoked(tokenString) {
		t.Fatal("leftover token is no longer revoked")
	}
}
