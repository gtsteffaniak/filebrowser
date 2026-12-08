package share

import (
	"fmt"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

func TestShareIsDisabledWhenExpired(t *testing.T) {
	SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		return &users.User{
			ID: userID,
			FrontendUser: users.FrontendUser{
				Permissions: users.Permissions{Share: true},
			},
		}, nil
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	past := time.Now().Add(-time.Hour).Unix()
	future := time.Now().Add(time.Hour).Unix()
	const ownerID uint64 = 7

	kept := &Share{
		ShareSettings: ShareSettings{
			FrontendShareInfo: FrontendShareInfo{KeepAfterExpiration: true},
		},
		ShareColumns: ShareColumns{Expire: past, Hash: "h1"},
		UserID:       ownerID,
	}
	if !kept.IsDisabled() {
		t.Fatal("expired share must be disabled even when kept after expiration")
	}

	active := &Share{ShareColumns: ShareColumns{Expire: future, Hash: "h2"}, UserID: ownerID}
	if active.IsDisabled() {
		t.Fatal("non-expired share must not be disabled")
	}

	permanent := &Share{ShareColumns: ShareColumns{Expire: 0, Hash: "h3"}, UserID: ownerID}
	if permanent.IsDisabled() {
		t.Fatal("permanent share must not be disabled")
	}
}

func TestShareIsDisabledWhenOwnerLacksSharePermission(t *testing.T) {
	SetOwnerUserResolver(func(userID uint64) (*users.User, error) {
		return &users.User{
			ID: userID,
			FrontendUser: users.FrontendUser{
				Permissions: users.Permissions{Share: false},
			},
		}, nil
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{ShareColumns: ShareColumns{Expire: 0}, UserID: 42}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner lacks Share permission")
	}
}

func TestShareIsDisabledWhenOwnerMissing(t *testing.T) {
	SetOwnerUserResolver(func(uint64) (*users.User, error) {
		return nil, fmt.Errorf("user not found")
	})
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{ShareColumns: ShareColumns{Expire: 0, Hash: "h"}, UserID: 42}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner cannot be resolved")
	}
}

func TestShareIsDisabledWhenOwnerResolverUnset(t *testing.T) {
	SetOwnerUserResolver(nil)
	t.Cleanup(func() { SetOwnerUserResolver(nil) })

	s := &Share{ShareColumns: ShareColumns{Expire: 0, Hash: "h"}, UserID: 1}
	if !s.IsDisabled() {
		t.Fatal("share must be disabled when owner resolver is not configured")
	}
}
