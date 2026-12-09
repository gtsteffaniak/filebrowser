package state

import (
	"errors"
	"testing"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

func wireShareOwnerResolverForTest(t *testing.T) {
	t.Helper()
	share.SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		u, err := GetUserByID(userID)
		if err != nil {
			return nil, err
		}
		return &u, nil
	})
	t.Cleanup(func() { share.SetOwnerUserResolver(nil) })
}

func createShareOwner(t *testing.T, username string, perms users.Permissions) users.User {
	t.Helper()
	u := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    username,
			Permissions: perms,
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	if err := CreateUser(u, ""); err != nil {
		t.Fatalf("CreateUser(%s): %v", username, err)
	}
	got, err := GetUserByUsername(username)
	if err != nil {
		t.Fatalf("GetUserByUsername(%s): %v", username, err)
	}
	return got
}

func createOwnerShare(t *testing.T, hash string, ownerID uint64) {
	t.Helper()
	link := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
		},
		ShareColumns: share.ShareColumns{
			Hash: hash,
			Path: "/",
		},
		SourcePath: "/src",
		UserID:     ownerID,
		Version:    1,
	}
	if err := CreateShare(link); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
}

func TestGetShareRejectsWhenOwnerLacksSharePermission(t *testing.T) {
	newAuthSigningKeyTestStore(t)
	resetShareCacheForAliasTest(t)
	wireShareOwnerResolverForTest(t)

	owner := createShareOwner(t, "owner_no_share_access", users.Permissions{Share: true})
	const hash = "owner-revoked-share-01"
	createOwnerShare(t, hash, owner.ID)

	owner.Permissions.Share = false
	if err := UpdateUser(&owner, "", "permissions"); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	if _, err := GetShare(hash); !errors.Is(err, liberrors.ErrShareDisabled) {
		t.Fatalf("GetShare must return ErrShareDisabled when owner lost Share permission, got %v", err)
	}
	got, err := GetShareForManagement(hash)
	if err != nil {
		t.Fatalf("GetShareForManagement: %v", err)
	}
	if got.Hash != hash {
		t.Fatalf("hash=%q", got.Hash)
	}
}

func TestGetShareRejectsWhenOwnerDeleted(t *testing.T) {
	newAuthSigningKeyTestStore(t)
	resetShareCacheForAliasTest(t)
	wireShareOwnerResolverForTest(t)

	owner := createShareOwner(t, "owner_deleted_share", users.Permissions{Share: true})
	const hash = "deleted-owner-share-01"
	createOwnerShare(t, hash, owner.ID)

	if err := DeleteUser(owner.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	if _, err := GetShare(hash); !errors.Is(err, liberrors.ErrShareDisabled) {
		t.Fatalf("GetShare must return ErrShareDisabled when owner was deleted, got %v", err)
	}
}