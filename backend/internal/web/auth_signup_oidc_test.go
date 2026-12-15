package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestValidateOidcCallbackState(t *testing.T) {
	origKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "oidc-callback-state-test-key"
	t.Cleanup(func() { settings.Config.Auth.Key = origKey })

	settings.Config.Http.BaseURL = "/"
	t.Cleanup(func() { settings.Config.Http.BaseURL = "/" })

	t.Run("accepts matching legacy state and redirect cookies", func(t *testing.T) {
		const state = "0123456789abcdef0123456789abcdef"
		req := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state+"&code=x", nil)
		req.AddCookie(&http.Cookie{Name: oidcStateCookieName, Value: state})
		req.AddCookie(&http.Cookie{Name: oidcRedirectCookieName, Value: "/files/"})
		rec := httptest.NewRecorder()

		redirect, verifier, status, err := validateOidcCallbackState(req, rec)
		if err != nil || status != 0 {
			t.Fatalf("validateOidcCallbackState: status=%d err=%v", status, err)
		}
		if redirect != "/files/" || verifier != "" {
			t.Fatalf("got redirect=%q verifier=%q, want /files/ and empty", redirect, verifier)
		}
		setCookie := rec.Header().Get("Set-Cookie")
		if !strings.Contains(setCookie, oidcStateCookieName+"=;") {
			t.Fatalf("expected state cookie cleared, got %q", setCookie)
		}
	})

	t.Run("rejects tampered legacy state", func(t *testing.T) {
		const state = "fedcba9876543210fedcba9876543210"
		req := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state+"&code=x", nil)
		req.AddCookie(&http.Cookie{Name: oidcStateCookieName, Value: "0123456789abcdef0123456789abcdef"})
		rec := httptest.NewRecorder()

		_, _, status, err := validateOidcCallbackState(req, rec)
		if err == nil || status != http.StatusBadRequest {
			t.Fatalf("expected 400, got status=%d err=%v", status, err)
		}
		if cookies := rec.Result().Cookies(); len(cookies) != 0 {
			t.Fatal("rejected legacy callback should not clear unrelated cookies")
		}
	})

	t.Run("rejects pending cookie state mismatch and clears it", func(t *testing.T) {
		const state = "0123456789abcdef0123456789abcdef"
		loginRec := httptest.NewRecorder()
		setOidcPendingLogin(loginRec, httptest.NewRequest("GET", "/", nil), state, "/", "")
		pending := findPendingCookie(loginRec.Result().Cookies())
		req := httptest.NewRequest("GET", "/api/auth/oidc/callback?state=fedcba9876543210fedcba9876543210&code=x", nil)
		req.AddCookie(pending)
		rec := httptest.NewRecorder()
		_, _, status, err := validateOidcCallbackState(req, rec)
		if err == nil || status != http.StatusBadRequest {
			t.Fatalf("expected 400, got status=%d err=%v", status, err)
		}
		if c := findPendingCookie(rec.Result().Cookies()); c == nil || c.MaxAge >= 0 {
			t.Fatal("expected pending cookie cleared after mismatch")
		}
	})
}

func TestParseSignupCredentialsJSON(t *testing.T) {
	body := `{"username":"alice","password":"s3cret"}`
	req := httptest.NewRequest("POST", "/api/auth/signup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	user, pass, err := parseSignupCredentials(req)
	if err != nil {
		t.Fatal(err)
	}
	if user != "alice" || pass != "s3cret" {
		t.Fatalf("got user=%q pass=%q", user, pass)
	}
}

func TestParseSignupCredentialsQueryFallback(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/auth/signup?username=bob&password=oldway", nil)
	user, pass, err := parseSignupCredentials(req)
	if err != nil {
		t.Fatal(err)
	}
	if user != "bob" || pass != "oldway" {
		t.Fatalf("got user=%q pass=%q", user, pass)
	}
}

func TestParseSignupCredentialsJSONMixedCaseContentType(t *testing.T) {
	body := `{"username":"carol","password":"p4ss"}`
	req := httptest.NewRequest("POST", "/api/auth/signup", strings.NewReader(body))
	req.Header.Set("Content-Type", "Application/JSON; charset=utf-8")

	user, pass, err := parseSignupCredentials(req)
	if err != nil {
		t.Fatal(err)
	}
	if user != "carol" || pass != "p4ss" {
		t.Fatalf("got user=%q pass=%q", user, pass)
	}
}
