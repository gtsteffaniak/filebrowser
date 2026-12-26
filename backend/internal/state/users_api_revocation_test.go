package state

import (
	"errors"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

func TestUpdateUserRetainsPermissionsWhenAPIKeyRevocationFails(t *testing.T) {
	initSidebarLinkTestDB(t)

	user := &users.User{FrontendUser: users.FrontendUser{Username: "api-key-owner"}}
	if err := CreateUser(user, "password"); err != nil {
		t.Fatal(err)
	}
	user.Permissions.Api = true
	if err := UpdateUser(user, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	token := users.AuthToken{Name: "sync", Token: "test-token"}
	if err := AddUserToken(user.Username, token); err != nil {
		t.Fatal(err)
	}
	if err := AddApiToken(token.Token, user.ID); err != nil {
		t.Fatal(err)
	}

	_, err := sqlDb.DB().Exec(`CREATE TRIGGER block_revocation BEFORE INSERT ON revoked_tokens
		BEGIN SELECT RAISE(ABORT, 'test revocation failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	user.Permissions.Api = false
	var revocationErr ErrUserAPIKeyRevocation
	if err = UpdateUser(user, "", "permissions"); !errors.As(err, &revocationErr) {
		t.Fatalf("expected retryable revocation error, got %v", err)
	}
	stored, err := sqlDb.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Permissions.Api {
		t.Fatal("saved permissions despite failed revocation")
	}
	if _, err = sqlDb.DB().Exec("DROP TRIGGER block_revocation"); err != nil {
		t.Fatal(err)
	}
	if err = UpdateUser(user, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	stored, err = sqlDb.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Permissions.Api || stored.Tokens[token.Name].Token != token.Token {
		t.Fatal("retry should remove API permission without deleting the token")
	}
	if err = BackfillHashedTokensFromUserRecords(); err != nil {
		t.Fatal(err)
	}
	if !IsTokenRevoked(token.Token) {
		t.Fatal("retry did not preserve the revocation")
	}
	if _, _, ok := HashedTokenOwner(token.Token); ok {
		t.Fatal("revoked token regained its owner mapping")
	}
}
