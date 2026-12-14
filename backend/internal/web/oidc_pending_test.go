package web

import (
	"context"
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

func withOidcTestAuthKey(t *testing.T) {
	t.Helper()
	orig := settings.Config.Auth.Key
	settings.Config.Auth.Key = "oidc-pending-test-signing-key"
	t.Cleanup(func() { settings.Config.Auth.Key = orig })
}

func findPendingCookie(cookies []*http.Cookie) *http.Cookie {
	for _, c := range cookies {
		if c.Name == oidcPendingCookieName {
			return c
		}
	}
	return nil
}

func TestOidcSinglePendingLoginNormalCallback(t *testing.T) {
	withOidcTestAuthKey(t)
	settings.Config.Http.BaseURL = "/"
	t.Cleanup(func() { settings.Config.Http.BaseURL = "/" })

	const state = "0123456789abcdef0123456789abcdef"
	verifier := oauth2.GenerateVerifier()
	loginRec := httptest.NewRecorder()
	setOidcPendingLogin(loginRec, httptest.NewRequest("GET", "https://files.example/api/auth/oidc/login", nil), state, "/home/", verifier)
	pending := findPendingCookie(loginRec.Result().Cookies())
	if pending == nil {
		t.Fatal("missing pending cookie")
	}
	if !pending.HttpOnly || !pending.Secure || pending.SameSite != http.SameSiteLaxMode || pending.Path != "/" {
		t.Fatalf("pending cookie attrs: %+v", pending)
	}

	cbReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state, nil)
	cbReq.AddCookie(pending)
	cbRec := httptest.NewRecorder()
	redirect, gotVerifier, status, err := validateOidcCallbackState(cbReq, cbRec)
	if err != nil || status != 0 {
		t.Fatalf("callback: status=%d err=%v", status, err)
	}
	if redirect != "/home/" || gotVerifier != verifier {
		t.Fatalf("got redirect=%q verifier=%q, want /home/ and %q", redirect, gotVerifier, verifier)
	}
	if cleared := findPendingCookie(cbRec.Result().Cookies()); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected pending cookie cleared on success, got %+v", cbRec.Result().Cookies())
	}
}

func TestOidcNewestLoginWinsStaleStateRejected(t *testing.T) {
	withOidcTestAuthKey(t)
	settings.Config.Http.BaseURL = "/"
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse("https://files.example")

	discovery := &http.Client{Transport: oidcDiscoveryTransport{}}
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), discovery), "https://identity.example.test")
	if err != nil {
		t.Fatal(err)
	}
	oldAuth := settings.Config.Auth.Methods.OidcAuth
	t.Cleanup(func() { settings.Config.Auth.Methods.OidcAuth = oldAuth })
	settings.Config.Auth.Methods.OidcAuth.Enabled = true
	settings.Config.Auth.Methods.OidcAuth.Provider = provider
	settings.Config.Auth.Methods.OidcAuth.ClientID = "newest-wins-test"
	settings.Config.Auth.Methods.OidcAuth.Scopes = "openid"

	startLogin := func(redirect string) string {
		req := httptest.NewRequest(http.MethodGet, origin.String()+"/api/auth/oidc/login?redirect="+url.QueryEscape(redirect), nil)
		for _, c := range jar.Cookies(origin) {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		if _, loginErr := oidcLoginHandler(rec, req, nil); loginErr != nil {
			t.Fatal(loginErr)
		}
		jar.SetCookies(origin, rec.Result().Cookies())
		loc, _ := url.Parse(rec.Header().Get("Location"))
		return loc.Query().Get("state")
	}

	stale := startLogin("/stale/")
	current := startLogin("/current/")
	if stale == "" || current == "" || stale == current {
		t.Fatalf("states stale=%q current=%q", stale, current)
	}

	cbCurrent := httptest.NewRequest(http.MethodGet, origin.String()+"/api/auth/oidc/callback?state="+url.QueryEscape(current), nil)
	for _, c := range jar.Cookies(cbCurrent.URL) {
		cbCurrent.AddCookie(c)
	}
	cbRec := httptest.NewRecorder()
	redirect, _, status, err := validateOidcCallbackState(cbCurrent, cbRec)
	if err != nil || status != 0 || redirect != "/current/" {
		t.Fatalf("current callback: redirect=%q status=%d err=%v", redirect, status, err)
	}
	jar.SetCookies(cbCurrent.URL, cbRec.Result().Cookies())

	staleReq := httptest.NewRequest(http.MethodGet, origin.String()+"/api/auth/oidc/callback?state="+url.QueryEscape(stale), nil)
	for _, c := range jar.Cookies(staleReq.URL) {
		staleReq.AddCookie(c)
	}
	_, _, status, err = validateOidcCallbackState(staleReq, httptest.NewRecorder())
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("stale state should be rejected: status=%d err=%v", status, err)
	}
}

func TestOidcPendingRejectsMismatchAndClearsCookie(t *testing.T) {
	withOidcTestAuthKey(t)
	const state = "abcdef0123456789abcdef0123456789"
	loginRec := httptest.NewRecorder()
	setOidcPendingLogin(loginRec, httptest.NewRequest("GET", "/", nil), state, "/", "")
	pending := findPendingCookie(loginRec.Result().Cookies())

	tampered := "fedcba9876543210fedcba9876543210"
	badReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+tampered, nil)
	badReq.AddCookie(pending)
	badRec := httptest.NewRecorder()
	_, _, status, err := validateOidcCallbackState(badReq, badRec)
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("tampered state: status=%d err=%v", status, err)
	}
	if c := findPendingCookie(badRec.Result().Cookies()); c == nil || c.MaxAge >= 0 {
		t.Fatalf("expected pending cleared on mismatch, cookies=%+v", badRec.Result().Cookies())
	}

	missingReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state, nil)
	_, _, status, err = validateOidcCallbackState(missingReq, httptest.NewRecorder())
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("missing pending cookie: status=%d err=%v", status, err)
	}
}

func TestOidcRepeatedLoginsKeepSinglePendingCookie(t *testing.T) {
	withOidcTestAuthKey(t)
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
	settings.Config.Auth.Methods.OidcAuth.ClientID = "single-pending-test"
	settings.Config.Auth.Methods.OidcAuth.Scopes = "openid"
	settings.Config.Http.BaseURL = "/files/"
	settings.Config.Http.TrustProxyHeaders = false

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	originURL, _ := url.Parse(origin + "/files/")

	var lastPending *http.Cookie
	for i := range 12 {
		req := httptest.NewRequest(http.MethodGet, origin+"/files/api/auth/oidc/login", nil)
		for _, c := range jar.Cookies(originURL) {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		if _, loginErr := oidcLoginHandler(rec, req, nil); loginErr != nil {
			t.Fatal(loginErr)
		}
		jar.SetCookies(originURL, rec.Result().Cookies())
		pendingCount := 0
		for _, c := range rec.Result().Cookies() {
			if c.Name == oidcPendingCookieName {
				pendingCount++
				lastPending = c
			}
			if strings.HasPrefix(c.Name, oidcStateCookieName+"_") {
				t.Fatalf("login %d left legacy cookie %q", i, c.Name)
			}
		}
		if pendingCount != 1 {
			t.Fatalf("login %d: pending set-cookie count = %d", i, pendingCount)
		}
	}
	if lastPending == nil || lastPending.Path != "/files/" {
		t.Fatalf("pending cookie path = %q, want /files/", lastPending.Path)
	}
	if stored := jar.Cookies(originURL); len(stored) == 0 || findPendingCookie(stored) == nil {
		t.Fatal("cookie jar should hold exactly one pending cookie")
	}
}

func TestOidcPendingCookieClearedOnInvalidStateQuery(t *testing.T) {
	withOidcTestAuthKey(t)
	const state = "0123456789abcdef0123456789abcdef"
	loginRec := httptest.NewRecorder()
	setOidcPendingLogin(loginRec, httptest.NewRequest("GET", "/", nil), state, "/", "")
	pending := findPendingCookie(loginRec.Result().Cookies())

	req := httptest.NewRequest("GET", "/api/auth/oidc/callback?state=tooshort", nil)
	req.AddCookie(pending)
	rec := httptest.NewRecorder()
	_, _, status, err := validateOidcCallbackState(req, rec)
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("expected 400, got status=%d err=%v", status, err)
	}
	if c := findPendingCookie(rec.Result().Cookies()); c == nil || c.MaxAge >= 0 {
		t.Fatalf("expected pending cleared on invalid state query, cookies=%+v", rec.Result().Cookies())
	}
}

func TestOidcPendingLoginFallsBackWhenRedirectTooLarge(t *testing.T) {
	withOidcTestAuthKey(t)
	settings.Config.Http.BaseURL = "/"
	t.Cleanup(func() { settings.Config.Http.BaseURL = "/" })

	const state = "0123456789abcdef0123456789abcdef"
	hugeRedirect := "/" + strings.Repeat("a", 3500) + "/"
	if _, ok := SafeRelativeRedirectPath(hugeRedirect); !ok {
		t.Fatal("expected huge path to pass SafeRelativeRedirectPath for this test")
	}

	verifier := oauth2.GenerateVerifier()
	rec := httptest.NewRecorder()
	setOidcPendingLogin(rec, httptest.NewRequest("GET", "https://files.example/api/auth/oidc/login", nil), state, hugeRedirect, verifier)
	pending := findPendingCookie(rec.Result().Cookies())
	if pending == nil {
		t.Fatal("expected pending cookie to be set with fallback redirect")
	}
	gotState, gotRedirect, gotVerifier, ok := parseOidcPendingLogin(func() *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(pending)
		return r
	}())
	if !ok || gotState != state || gotRedirect != "/" || gotVerifier != verifier {
		t.Fatalf("parsed pending = state %q redirect %q verifier %q ok=%v", gotState, gotRedirect, gotVerifier, ok)
	}
}

func TestOidcLoginClearsLegacyPerAttemptCookies(t *testing.T) {
	withOidcTestAuthKey(t)
	const staleState = "11111111111111111111111111111111"
	req := httptest.NewRequest("GET", "https://files.example/api/auth/oidc/login", nil)
	req.AddCookie(&http.Cookie{Name: attemptCookieName(oidcStateCookieName, staleState), Value: staleState})
	req.AddCookie(&http.Cookie{Name: attemptCookieName(oidcRedirectCookieName, staleState), Value: "/old/"})

	provider := (&oidc.ProviderConfig{IssuerURL: "https://id.example", AuthURL: "https://id.example/auth"}).NewProvider(context.Background())
	old := settings.Config.Auth.Methods.OidcAuth
	t.Cleanup(func() { settings.Config.Auth.Methods.OidcAuth = old })
	settings.Config.Auth.Methods.OidcAuth.Enabled = true
	settings.Config.Auth.Methods.OidcAuth.Provider = provider
	settings.Config.Auth.Methods.OidcAuth.ClientID = "test"
	settings.Config.Auth.Methods.OidcAuth.Scopes = "openid"

	rec := httptest.NewRecorder()
	if _, err := oidcLoginHandler(rec, req, nil); err != nil {
		t.Fatal(err)
	}
	cleared := 0
	for _, c := range rec.Result().Cookies() {
		if strings.HasPrefix(c.Name, oidcStateCookieName+"_") && c.MaxAge < 0 {
			cleared++
			if c.Path != "/" {
				t.Fatalf("legacy expiry cookie path = %q, want /", c.Path)
			}
		}
	}
	if cleared < 1 {
		t.Fatalf("expected legacy state cookie cleared, got cookies %+v", rec.Result().Cookies())
	}
}