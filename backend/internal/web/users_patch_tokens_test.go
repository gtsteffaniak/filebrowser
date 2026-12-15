package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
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

func TestUserPatchRemovingApiPermissionKeepsRevokedTokensListed(t *testing.T) {
	setupTestEnv(t)
	originalAuthKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "test-signing-key"
	t.Cleanup(func() { settings.Config.Auth.Key = originalAuthKey })
	admin := createPatchAdmin(t)

	user := createTokenAuthUser(t, "api-user", users.Permissions{Api: true, Share: true})
	tokenString := registerApiToken(t, user, "sync", users.Permissions{}, true, nil)

	patchUserPermissions(t, admin, "api-user", `{"api":false,"share":true}`)

	if !state.IsTokenRevoked(tokenString) {
		t.Fatal("token was not revoked when the api permission was removed")
	}
	stored, err := state.GetUserByUsername("api-user")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Permissions.Api || !stored.Permissions.Share {
		t.Fatalf("permissions after removing api: %+v, want api off and share on", stored.Permissions)
	}

	patchUserPermissions(t, admin, "api-user", `{"api":true,"share":true}`)
	registerApiToken(t, user, "new-sync", users.Permissions{}, true, nil)

	if err = state.RetireSessionToken(testSessionToken(t, user, 0)); err != nil {
		t.Fatal(err)
	}
	if err = state.BackfillHashedTokensFromUserRecords(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := state.HashedTokenOwner(tokenString); ok {
		t.Fatal("revoked token regained an owner mapping")
	}
	if status := cookieRequest(t, withUser(mockHandler), tokenString).Code; status != http.StatusUnauthorized {
		t.Fatalf("revoked token request: status=%d, want %d", status, http.StatusUnauthorized)
	}

	stored, err = state.GetUserByUsername("api-user")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/token/list", http.NoBody)
	if status, err := listApiTokensHandler(rec, req, &Context{User: &stored}); status != http.StatusOK || err != nil {
		t.Fatalf("token list after the api permission was granted again: status=%d err=%v", status, err)
	}
	var tokens []AuthTokenFrontend
	if err := json.Unmarshal(rec.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	if len(tokens) != 2 || tokens[0].Name != "new-sync" || tokens[0].Revoked || tokens[1].Name != "sync" || !tokens[1].Revoked {
		t.Fatal("expected an active new token and the original token marked revoked")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/auth/token?name=sync", http.NoBody)
	if status, err := getApiTokenHandler(rec, req, &Context{User: &stored}); status != http.StatusOK || err != nil {
		t.Fatalf("get revoked token: status=%d err=%v", status, err)
	}
	var token AuthTokenFrontend
	if err := json.Unmarshal(rec.Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	if token.Name != "sync" || !token.Revoked {
		t.Fatal("expected token details to mark the original token revoked")
	}
}

func TestPreviouslyRevokedApiTokenStaysRevokedAfterBackfill(t *testing.T) {
	setupTestEnv(t)

	user := createTokenAuthUser(t, "legacy-revoked-user", users.Permissions{Api: true})
	token := registerApiToken(t, user, "sync", users.Permissions{}, true, nil)
	if err := state.RevokeToken(token); err != nil {
		t.Fatal(err)
	}
	if err := state.BackfillHashedTokensFromUserRecords(); err != nil {
		t.Fatal(err)
	}
	if err := state.RetireSessionToken(testSessionToken(t, user, 0)); err != nil {
		t.Fatal(err)
	}
	if !state.IsTokenRevoked(token) {
		t.Fatal("previously revoked API token lost its revoked status")
	}
}
