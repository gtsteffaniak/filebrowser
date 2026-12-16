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

// oidcTwoTabLogin is a browser cookie jar after two overlapping OIDC logins ("first" then "second").
type oidcTwoTabLogin struct {
	origin     string
	jar        *cookiejar.Jar
	states     map[string]string
	challenges map[string]string
}

// startOidcTwoTabLogin runs two login attempts against one cookie jar and asserts the cookie
// attributes and that the second login gets a distinct state.
func startOidcTwoTabLogin(t *testing.T) *oidcTwoTabLogin {
	t.Helper()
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
			if !isOidcPendingCookieName(cookie.Name) || cookie.MaxAge < 0 {
				continue // deletions of earlier attempts are checked separately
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
	if states["first"] == states["second"] {
		t.Fatalf("both logins share state %q", states["first"])
	}
	return &oidcTwoTabLogin{origin: origin, jar: jar, states: states, challenges: challenges}
}

// callback replays a callback with the given tab's state using the jar's current cookies and
// applies the response cookies back to the jar, like a browser would.
func (l *oidcTwoTabLogin) callback(tab string) (redirect, verifier string, status int, res *httptest.ResponseRecorder, err error) {
	req := httptest.NewRequest(http.MethodGet, l.origin+"/api/auth/oidc/callback?state="+url.QueryEscape(l.states[tab]), nil)
	for _, cookie := range l.jar.Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	res = httptest.NewRecorder()
	redirect, verifier, status, err = validateOidcCallbackState(req, res)
	l.jar.SetCookies(req.URL, res.Result().Cookies())
	return redirect, verifier, status, res, err
}

// TestOidcNewestLoginWinsInSharedCookieJar covers the normal ordering: the newest login completes
// and consumes the pending cookie, so the older tab's callback is then rejected.
func TestOidcNewestLoginWinsInSharedCookieJar(t *testing.T) {
	l := startOidcTwoTabLogin(t)

	target, verifier, status, res, err := l.callback("second")
	if err != nil || target != "/second/" {
		t.Fatalf("second tab callback status %d, target %q, error %v", status, target, err)
	}
	if got := oauth2.S256ChallengeFromVerifier(verifier); got != l.challenges["second"] {
		t.Fatalf("second tab PKCE challenge = %q, want %q", got, l.challenges["second"])
	}
	if c := findClearedPendingCookie(res.Result().Cookies()); c == nil {
		t.Fatalf("expected pending cookie consumed by matching callback, cookies=%+v", res.Result().Cookies())
	}

	_, _, status, _, err = l.callback("first")
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("first tab stale callback should fail: status=%d err=%v", status, err)
	}
}

// TestOidcStaleCallbackFirstKeepsNewestLogin is the regression for a stale callback arriving
// before the newest one: it must be rejected with 400 without clearing the pending cookie, so
// the newest login's callback still succeeds and then consumes the cookie.
func TestOidcStaleCallbackFirstKeepsNewestLogin(t *testing.T) {
	l := startOidcTwoTabLogin(t)

	_, _, status, res, err := l.callback("first")
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("stale callback should fail: status=%d err=%v", status, err)
	}
	for _, c := range res.Result().Cookies() {
		if isOidcPendingCookieName(c.Name) {
			t.Fatalf("stale callback must not clear or replace the pending cookie, got %+v", c)
		}
	}
	// A repeated stale callback is equally harmless.
	if _, _, status, _, err = l.callback("first"); err == nil || status != http.StatusBadRequest {
		t.Fatalf("repeated stale callback should fail: status=%d err=%v", status, err)
	}

	target, _, status, res, err := l.callback("second")
	if err != nil || status != 0 || target != "/second/" {
		t.Fatalf("newest callback after stale one: status=%d target=%q err=%v", status, target, err)
	}
	if c := findClearedPendingCookie(res.Result().Cookies()); c == nil {
		t.Fatalf("expected pending cookie consumed by matching callback, cookies=%+v", res.Result().Cookies())
	}

	// The cookie is single-use: replaying the newest callback now fails.
	if _, _, status, _, err = l.callback("second"); err == nil || status != http.StatusBadRequest {
		t.Fatalf("replayed newest callback should fail: status=%d err=%v", status, err)
	}
}

// TestOidcLateCallbackResponseKeepsNewerLogin is the regression for reordered responses: callback
// A validates and queues deletion of its pending cookie, but its response reaches the browser only
// after login B has stored a new pending cookie. A's late deletion must not remove B's cookie, so
// B's callback still succeeds.
func TestOidcLateCallbackResponseKeepsNewerLogin(t *testing.T) {
	l := startOidcTwoTabLogin(t)
	// startOidcTwoTabLogin leaves "second" pending; use "first" as the older attempt A by
	// replaying from a jar that holds A's cookie, then starting B afterwards.
	originURL, _ := url.Parse(l.origin)

	// Browser holds only A's pending cookie.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	login := func(redirect string) (string, []*http.Cookie) {
		req := httptest.NewRequest(http.MethodGet, l.origin+"/api/auth/oidc/login?redirect="+url.QueryEscape(redirect), nil)
		for _, c := range jar.Cookies(originURL) {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		if _, loginErr := oidcLoginHandler(rec, req, nil); loginErr != nil {
			t.Fatal(loginErr)
		}
		jar.SetCookies(originURL, rec.Result().Cookies())
		loc, _ := url.Parse(rec.Header().Get("Location"))
		return loc.Query().Get("state"), rec.Result().Cookies()
	}
	stateA, _ := login("/a/")

	// Callback A succeeds and its response deletes A's cookie, but the response is delayed.
	cbA := httptest.NewRequest(http.MethodGet, l.origin+"/api/auth/oidc/callback?state="+url.QueryEscape(stateA), nil)
	for _, c := range jar.Cookies(cbA.URL) {
		cbA.AddCookie(c)
	}
	recA := httptest.NewRecorder()
	if _, _, status, cbErr := validateOidcCallbackState(cbA, recA); cbErr != nil || status != 0 {
		t.Fatalf("callback A: status=%d err=%v", status, cbErr)
	}
	delayedA := recA.Result().Cookies()

	// Meanwhile login B starts and stores its own pending cookie.
	stateB, _ := login("/b/")
	if stateA == stateB {
		t.Fatal("states must differ")
	}

	// A's delayed response now reaches the browser.
	jar.SetCookies(cbA.URL, delayedA)

	cbB := httptest.NewRequest(http.MethodGet, l.origin+"/api/auth/oidc/callback?state="+url.QueryEscape(stateB), nil)
	for _, c := range jar.Cookies(cbB.URL) {
		cbB.AddCookie(c)
	}
	recB := httptest.NewRecorder()
	target, _, status, err := validateOidcCallbackState(cbB, recB)
	if err != nil || status != 0 || target != "/b/" {
		t.Fatalf("callback B after A's late response: status=%d target=%q err=%v", status, target, err)
	}
}

// TestOidcLegacyFixedNamePendingCookieStillAccepted lets a login started before the upgrade,
// which stored the fixed-name pending cookie, finish.
func TestOidcLegacyFixedNamePendingCookieStillAccepted(t *testing.T) {
	withOidcTestAuthKey(t)
	settings.Config.Http.BaseURL = "/"
	const state = "0123456789abcdef0123456789abcdef"
	signed, ok := signOidcPendingFlow(oidcPendingCookieName, state, "/legacy/", "")
	if !ok {
		t.Fatal("sign")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?state="+state, nil)
	req.AddCookie(&http.Cookie{Name: oidcPendingCookieName, Value: signed})
	rec := httptest.NewRecorder()
	redirect, _, status, err := validateOidcCallbackState(req, rec)
	if err != nil || status != 0 || redirect != "/legacy/" {
		t.Fatalf("legacy pending cookie: status=%d redirect=%q err=%v", status, redirect, err)
	}
	if c := findClearedPendingCookie(rec.Result().Cookies()); c == nil || c.Name != oidcPendingCookieName {
		t.Fatalf("expected legacy pending cookie consumed, cookies=%+v", rec.Result().Cookies())
	}
}
