package state

import (
	stderrors "errors"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestDeleteUserTokenReportsAMissingTokenAsNotExist(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	const username = "token-owner"
	if err := CreateUser(&users.User{FrontendUser: users.FrontendUser{Username: username}}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUserToken(username, "ci-key"); !stderrors.Is(err, errors.ErrNotExist) {
		t.Fatalf("delete before any key exists: err = %v, want ErrNotExist", err)
	}

	if err := AddUserToken(username, users.AuthToken{Name: "ci-key", Token: "raw-jwt-token"}); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUserToken(username, "ci-key"); err != nil {
		t.Fatalf("delete of a stored key: %v", err)
	}
	// A second delete of the same key, as when two saves race, finds nothing to delete.
	if err := DeleteUserToken(username, "ci-key"); !stderrors.Is(err, errors.ErrNotExist) {
		t.Fatalf("delete of an already deleted key: err = %v, want ErrNotExist", err)
	}
}
