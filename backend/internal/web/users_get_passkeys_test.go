package web

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

func TestUserGetListsPasskeys(t *testing.T) {
	setupTestEnv(t)

	user := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "alice",
			LoginMethod: users.LoginMethodPassword,
		},
	}
	if err := state.CreateUser(user, "password"); err != nil {
		t.Fatal(err)
	}
	user.PasskeyCredentials = []users.WebAuthnCredential{
		{ID: "cred-1", Name: "Laptop", CreatedAt: 1700000000, PublicKey: "public-key", AttestationObj: "attestation", SignCount: 7},
	}
	if err := state.UpdateUser(user, "", "PasskeyCredentials"); err != nil {
		t.Fatal(err)
	}

	decodeUser := func(t *testing.T, body []byte) users.FrontendUser {
		t.Helper()
		var got users.FrontendUser
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, tc := range []struct {
		name   string
		target string
		decode func(*testing.T, []byte) users.FrontendUser
	}{
		{"self", "/api/users?username=self", decodeUser},
		{"by username", "/api/users?username=alice", decodeUser},
		{"list", "/api/users", func(t *testing.T, body []byte) users.FrontendUser {
			t.Helper()
			var list []users.FrontendUser
			if err := json.Unmarshal(body, &list); err != nil {
				t.Fatal(err)
			}
			for _, u := range list {
				if u.Username == "alice" {
					return u
				}
			}
			t.Fatal("alice missing from user list")
			return users.FrontendUser{}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if _, err := userGetHandler(rec, httptest.NewRequest("GET", tc.target, nil), &Context{User: user}); err != nil {
				t.Fatal(err)
			}
			creds := tc.decode(t, rec.Body.Bytes()).PasskeyCredentials
			if len(creds) != 1 {
				t.Fatalf("passkeyCredentials has %d entries, want 1", len(creds))
			}
			if creds[0].ID != "cred-1" || creds[0].Name != "Laptop" || creds[0].CreatedAt != 1700000000 {
				t.Fatalf("unexpected passkey: %+v", creds[0])
			}
			if creds[0].PublicKey != "" || creds[0].AttestationObj != "" || creds[0].SignCount != 0 {
				t.Fatalf("passkey key material exposed: %+v", creds[0])
			}
		})
	}

	stored, err := getUser(t, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.PasskeyCredentials) != 1 || stored.PasskeyCredentials[0].PublicKey != "public-key" {
		t.Fatalf("stored passkey changed: %+v", stored.PasskeyCredentials)
	}
}
