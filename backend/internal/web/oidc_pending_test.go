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
)

func withOidcTestAuthKey(t *testing.T) {
	t.Helper()
	orig := settings.Config.Auth.Key
	settings.Config.Auth.Key = "oidc-pending-test-signing-key"
	t.Cleanup(func() { settings.Config.Auth.Key = orig })
}

func countOidcFlowCookies(cookies []*http.Cookie) (pending int, legacyState int) {
	for _, c := range cookies {
		switch {
		case c.Name == oidcPendingCookieName:
			pending++
		case strings.HasPrefix(c.Name, oidcStateCookieName+"_"):
			legacyState++
		}
	}
	return pending, legacyState
}

func TestOidcLoginPendingJarNormalCallback(t *testing.T) {
	withOidcTestAuthKey(t)
	settings.Config.Http.BaseURL = "/"
	t.Cleanup(func() { settings.Config.Http.BaseURL = "/" })

	const state = "0123456789abcdef0123456789abcdef"
	loginReq := httptest.NewRequest("GET", "https://files.example/api/auth/oidc/login", nil)
	loginRec := httptest.NewRecorder()
	appendOidcPendingAttempt(loginRec, loginReq, state, "/home/")
	loginCookies := loginRec.Result().Cookies()
	if pending, legacy := countOidcFlowCookies(loginCookies); pending != 1 || legacy != 0 {
		t.Fatalf("login cookies pending=%d legacy=%d, want 1 pending", pending, legacy)
	}
	for _, c := range loginCookies {
		if c.Name == oidcPendingCookieName {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
				t.Fatalf("pending cookie flags/path: %+v", c)
			}
		}
	}

	cbReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state, nil)
	cbReq.AddCookie(loginCookies[0])
	cbRec := httptest.NewRecorder()
	redirect, status, err := validateOidcCallbackState(cbReq, cbRec)
	if err != nil || status != 0 {
		t.Fatalf("callback: status=%d err=%v", status, err)
	}
	if redirect != "/home/" {
		t.Fatalf("redirect = %q, want /home/", redirect)
	}
}

func TestOidcAbandonedAttemptThenNewLogin(t *testing.T) {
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
	settings.Config.Auth.Methods.OidcAuth.ClientID = "abandoned-test"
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

	first := startLogin("/abandoned/")
	if first == "" {
		t.Fatal("missing state from first login")
	}
	second := startLogin("/active/")
	if second == "" || second == first {
		t.Fatal("expected distinct state from second login")
	}

	cbReq := httptest.NewRequest(http.MethodGet, origin.String()+"/api/auth/oidc/callback?state="+url.QueryEscape(second), nil)
	for _, c := range jar.Cookies(cbReq.URL) {
		cbReq.AddCookie(c)
	}
	cbRec := httptest.NewRecorder()
	redirect, status, err := validateOidcCallbackState(cbReq, cbRec)
	if err != nil || status != 0 || redirect != "/active/" {
		t.Fatalf("second callback: redirect=%q status=%d err=%v", redirect, status, err)
	}
	jar.SetCookies(cbReq.URL, cbRec.Result().Cookies())

	staleReq := httptest.NewRequest(http.MethodGet, origin.String()+"/api/auth/oidc/callback?state="+url.QueryEscape(first), nil)
	for _, c := range jar.Cookies(staleReq.URL) {
		staleReq.AddCookie(c)
	}
	redirect, status, err = validateOidcCallbackState(staleReq, httptest.NewRecorder())
	if err != nil || status != 0 || redirect != "/abandoned/" {
		t.Fatalf("abandoned attempt still valid: redirect=%q status=%d err=%v", redirect, status, err)
	}
}

func TestOidcManyLoginsDoNotGrowCookiesWithoutBound(t *testing.T) {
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
	settings.Config.Auth.Methods.OidcAuth.ClientID = "bounded-test"
	settings.Config.Auth.Methods.OidcAuth.Scopes = "openid"
	settings.Config.Http.BaseURL = "/files/"
	settings.Config.Http.TrustProxyHeaders = false

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	originURL, _ := url.Parse(origin + "/files/")

	const attempts = maxOidcPendingAttempts + 5
	var lastPending *http.Cookie
	for i := range attempts {
		req := httptest.NewRequest(http.MethodGet, origin+"/files/api/auth/oidc/login", nil)
		for _, c := range jar.Cookies(originURL) {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		if _, err := oidcLoginHandler(rec, req, nil); err != nil {
			t.Fatal(err)
		}
		jar.SetCookies(originURL, rec.Result().Cookies())
		flowCookies := rec.Result().Cookies()
		pending, legacy := countOidcFlowCookies(flowCookies)
		if pending > 1 || legacy > 0 {
			t.Fatalf("login %d: pending set-cookies=%d legacy=%d", i, pending, legacy)
		}
		for _, c := range flowCookies {
			if c.Name == oidcPendingCookieName {
				lastPending = c
			}
		}
	}
	if lastPending == nil || lastPending.Path != "/files/" {
		t.Fatalf("pending cookie path = %q, want /files/", lastPending.Path)
	}

	stored := jar.Cookies(originURL)
	var pendingStored int
	for _, c := range stored {
		if c.Name == oidcPendingCookieName {
			pendingStored++
			attemptsInJar, ok := parseOidcPendingCookie(func() *http.Request {
				r := httptest.NewRequest("GET", "/", nil)
				r.AddCookie(c)
				return r
			}())
			if !ok {
				t.Fatal("invalid pending jar in cookie jar")
			}
			if len(attemptsInJar) != maxOidcPendingAttempts {
				t.Fatalf("jar size = %d, want %d", len(attemptsInJar), maxOidcPendingAttempts)
			}
		}
		if strings.HasPrefix(c.Name, oidcStateCookieName+"_") {
			t.Fatalf("legacy per-attempt cookie still present: %q", c.Name)
		}
	}
	if pendingStored != 1 {
		t.Fatalf("cookie jar has %d pending cookies, want 1", pendingStored)
	}
}

func TestOidcPendingJarRejectsTamperedState(t *testing.T) {
	withOidcTestAuthKey(t)
	const state = "abcdef0123456789abcdef0123456789"
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	appendOidcPendingAttempt(w, r, state, "/")
	r.AddCookie(w.Result().Cookies()[0])

	pendingCookie := w.Result().Cookies()[0]
	badReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state, nil)
	badReq.AddCookie(pendingCookie)
	tampered := "fedcba9876543210fedcba9876543210"
	badReq.URL.RawQuery = "state=" + tampered
	_, status, err := validateOidcCallbackState(badReq, httptest.NewRecorder())
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("tampered state: status=%d err=%v", status, err)
	}

	missingReq := httptest.NewRequest("GET", "/api/auth/oidc/callback?state="+state, nil)
	_, status, err = validateOidcCallbackState(missingReq, httptest.NewRecorder())
	if err == nil || status != http.StatusBadRequest {
		t.Fatalf("missing pending cookie: status=%d err=%v", status, err)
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
		}
	}
	if cleared < 1 {
		t.Fatalf("expected legacy state cookie cleared, got cookies %+v", rec.Result().Cookies())
	}
}
