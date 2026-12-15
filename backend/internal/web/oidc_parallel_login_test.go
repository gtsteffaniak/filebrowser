package web

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"golang.org/x/oauth2"
)

type oidcDiscoveryTransport struct{}

func (oidcDiscoveryTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	const metadata = `{
		"issuer": "https://identity.example.test",
		"authorization_endpoint": "https://identity.example.test/authorize",
		"token_endpoint": "https://identity.example.test/token",
		"jwks_uri": "https://identity.example.test/jwks"
	}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(metadata)),
	}, nil
}

func TestOidcNewestLoginWinsInSharedCookieJar(t *testing.T) {
	origKey := settings.Config.Auth.Key
	settings.Config.Auth.Key = "oidc-parallel-login-test-key"
	t.Cleanup(func() { settings.Config.Auth.Key = origKey })

	const origin = "https://files.example.test"
	discovery := &http.Client{Transport: oidcDiscoveryTransport{}}
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), discovery), "https://identity.example.test")
	if err != nil {
		t.Fatal(err)
	}
	oldAuth := settings.Config.Auth.Methods.OidcAuth
	oldHTTP := settings.Config.Http
	t.Cleanup(func() {
		settings.Config.Auth.Methods.OidcAuth = oldAuth
		settings.Config.Http = oldHTTP
	})
	settings.Config.Auth.Methods.OidcAuth.Enabled = true
	settings.Config.Auth.Methods.OidcAuth.Provider = provider
	settings.Config.Auth.Methods.OidcAuth.ClientID = "isolated-test"
	settings.Config.Auth.Methods.OidcAuth.Scopes = "openid"
	settings.Config.Http.BaseURL = "/"
	settings.Config.Http.TrustProxyHeaders = false

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	originURL, _ := url.Parse(origin)

	states := make(map[string]string)
	challenges := make(map[string]string)
	for _, tab := range []string{"first", "second"} {
		query := url.Values{"redirect": {"/" + tab + "/"}}
		req := httptest.NewRequest(http.MethodGet, origin+"/api/auth/oidc/login?"+query.Encode(), nil)
		for _, cookie := range jar.Cookies(originURL) {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		if _, loginErr := oidcLoginHandler(res, req, nil); loginErr != nil {
			t.Fatal(loginErr)
		}
		if res.Code != http.StatusFound {
			t.Fatalf("login response = %d", res.Code)
		}
		for _, cookie := range res.Result().Cookies() {
			if cookie.Name != oidcPendingCookieName {
				continue
			}
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 {
				t.Fatalf("unexpected sign-in cookie flags for %s", tab)
			}
		}
		jar.SetCookies(req.URL, res.Result().Cookies())
		location, locErr := url.Parse(res.Header().Get("Location"))
		if locErr != nil || location.Query().Get("state") == "" {
			t.Fatal("missing provider state")
		}
		if got := location.Query().Get("code_challenge_method"); got != "S256" {
			t.Fatalf("code_challenge_method = %q, want S256", got)
		}
		states[tab] = location.Query().Get("state")
		challenges[tab] = location.Query().Get("code_challenge")
	}

	// Only the latest login's state should match the single pending cookie.
	cbSecond := httptest.NewRequest(http.MethodGet, origin+"/api/auth/oidc/callback?state="+url.QueryEscape(states["second"]), nil)
	for _, cookie := range jar.Cookies(cbSecond.URL) {
		cbSecond.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	target, verifier, status, err := validateOidcCallbackState(cbSecond, res)
	if err != nil || target != "/second/" {
		t.Fatalf("second tab callback status %d, target %q, error %v", status, target, err)
	}
	if got := oauth2.S256ChallengeFromVerifier(verifier); got != challenges["second"] {
		t.Fatalf("second tab PKCE challenge = %q, want %q", got, challenges["second"])
	}
	jar.SetCookies(cbSecond.URL, res.Result().Cookies())

	cbFirst := httptest.NewRequest(http.MethodGet, origin+"/api/auth/oidc/callback?state="+url.QueryEscape(states["first"]), nil)
	for _, cookie := range jar.Cookies(cbFirst.URL) {
		cbFirst.AddCookie(cookie)
	}
	_, _, status, err = validateOidcCallbackState(cbFirst, httptest.NewRecorder())
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("first tab stale callback should fail: status=%d err=%v", status, err)
	}
}