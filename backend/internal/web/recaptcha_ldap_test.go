package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// LDAP credentials must not be evaluated when the reCAPTCHA token is missing or rejected.
func TestLoginHelperLDAPRequiresRecaptcha(t *testing.T) {
	prevMethods := settings.Config.Auth.Methods
	t.Cleanup(func() { settings.Config.Auth.Methods = prevMethods })
	settings.Config.Auth.Methods.ProxyAuth.Enabled = false
	settings.Config.Auth.Methods.LdapAuth.Enabled = true
	settings.Config.Auth.Methods.PasswordAuth.Enabled = false
	settings.Config.Auth.Methods.PasswordAuth.Recaptcha = settings.Recaptcha{
		Host: "https://www.google.com/recaptcha/api.js", Key: "test-key", Secret: "test-secret",
	}

	ldapCalls := 0
	prevLDAP := ldapAuthenticate
	ldapAuthenticate = func(username, password string) (*users.User, error) {
		ldapCalls++
		return &users.User{}, nil // would accept any credentials
	}
	t.Cleanup(func() { ldapAuthenticate = prevLDAP })

	called := false
	h := LoginHelper(false, func(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
		called = true
		return 0, nil
	})
	r := httptest.NewRequest(http.MethodPost, "/api/auth/login?username=alice", nil)
	r.Header.Set("X-Password", "secret")
	status, err := h(httptest.NewRecorder(), r, &requestContext{})
	if status != http.StatusUnauthorized || err == nil {
		t.Fatalf("expected 401 without a reCAPTCHA token, got %d %v", status, err)
	}
	if called {
		t.Fatal("handler must not run without a reCAPTCHA token")
	}
	if ldapCalls != 0 {
		t.Fatalf("LDAP must not be evaluated without a reCAPTCHA token, got %d calls", ldapCalls)
	}
}
