package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"golang.org/x/oauth2"
)

func TestUserInfoUnmarshaller(t *testing.T) {
	tests := []struct {
		name        string
		jsonData    string
		groupsClaim string
		expected    userInfo
	}{
		{
			name:        "standard groups array",
			jsonData:    `{"name":"John","email":"john@example.com","groups":["admin","users"]}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":   "John",
					"email":  "john@example.com",
					"groups": []interface{}{"admin", "users"},
				},
				Groups: []string{"admin", "users"},
			},
		},
		{
			name:        "custom groups claim name",
			jsonData:    `{"name":"Jane","email":"jane@example.com","roles":["admin","users"]}`,
			groupsClaim: "roles",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":  "Jane",
					"email": "jane@example.com",
					"roles": []interface{}{"admin", "users"},
				},
				Groups: []string{"admin", "users"},
			},
		},
		{
			name:        "groups as comma-separated string",
			jsonData:    `{"name":"Bob","email":"bob@example.com","groups":"admin, users, guests"}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":   "Bob",
					"email":  "bob@example.com",
					"groups": "admin, users, guests",
				},
				Groups: []string{"admin", "users", "guests"},
			},
		},
		{
			name:        "no groups field",
			jsonData:    `{"name":"Alice","email":"alice@example.com"}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":  "Alice",
					"email": "alice@example.com",
				},
				Groups: nil,
			},
		},
		{
			name:        "empty groups array",
			jsonData:    `{"name":"Charlie","email":"charlie@example.com","groups":[]}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":   "Charlie",
					"email":  "charlie@example.com",
					"groups": []interface{}{},
				},
				Groups: []string{},
			},
		},
		{
			name:        "preferred_username and sub",
			jsonData:    `{"sub":"auth0|123","preferred_username":"jdoe","email":"jdoe@example.com"}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"sub":                "auth0|123",
					"preferred_username": "jdoe",
					"email":              "jdoe@example.com",
				},
				Groups: nil,
			},
		},
		{
			name:        "empty groups string",
			jsonData:    `{"name":"Dana","groups":""}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"name":   "Dana",
					"groups": "",
				},
				Groups: nil,
			},
		},
		{
			name:        "single group in array",
			jsonData:    `{"preferred_username":"single","groups":["admins"]}`,
			groupsClaim: "groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"preferred_username": "single",
					"groups":             []interface{}{"admins"},
				},
				Groups: []string{"admins"},
			},
		},
		{
			name:        "nested single-level claim",
			jsonData:    `{"username":"john","custom":{"groups":["admin","users"]}}`,
			groupsClaim: "custom.groups",
			expected: userInfo{
				Claims: map[string]interface{}{
					"username": "john",
					"custom": map[string]interface{}{
						"groups": []interface{}{"admin", "users"},
					},
				},
				Groups: []string{"admin", "users"},
			},
		},
		{
			name:        "keycloak resource_access nested structure",
			jsonData:    `{"sub":"user123","resource_access":{"filebrowser-client":{"roles":["admin","editor","viewer"]}}}`,
			groupsClaim: "resource_access.filebrowser-client.roles",
			expected: userInfo{
				Claims: map[string]interface{}{
					"sub": "user123",
					"resource_access": map[string]interface{}{
						"filebrowser-client": map[string]interface{}{
							"roles": []interface{}{"admin", "editor", "viewer"},
						},
					},
				},
				Groups: []string{"admin", "editor", "viewer"},
			},
		},
		{
			name:        "nested claim with single string value",
			jsonData:    `{"username":"bob","auth":{"group":"admin"}}`,
			groupsClaim: "auth.group",
			expected: userInfo{
				Claims: map[string]interface{}{
					"username": "bob",
					"auth": map[string]interface{}{
						"group": "admin",
					},
				},
				Groups: []string{"admin"},
			},
		},
		{
			name:        "invalid nested path returns empty groups",
			jsonData:    `{"username":"alice","custom":{"roles":["user"]}}`,
			groupsClaim: "custom.nonexistent.roles",
			expected: userInfo{
				Claims: map[string]interface{}{
					"username": "alice",
					"custom": map[string]interface{}{
						"roles": []interface{}{"user"},
					},
				},
				Groups: nil,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var userdata userInfo
			unmarshaller := &userInfoUnmarshaller{
				userInfo:    &userdata,
				groupsClaim: tt.groupsClaim,
			}

			err := json.Unmarshal([]byte(tt.jsonData), unmarshaller)
			if err != nil {
				t.Fatalf("Failed to unmarshal: %v", err)
			}

			if !reflect.DeepEqual(userdata, tt.expected) {
				t.Errorf("Expected %+v, got %+v", tt.expected, userdata)
			}
		})
	}
}

func TestUserInfoUnmarshaller_InvalidJSON(t *testing.T) {
	var userdata userInfo
	u := &userInfoUnmarshaller{userInfo: &userdata, groupsClaim: "groups"}
	err := json.Unmarshal([]byte(`{invalid json}`), u)
	if err == nil {
		t.Fatal("Unmarshal expected to fail on invalid JSON")
	}
}

func TestMergeMissingOidcClaims_PreservesIDTokenIdentifier(t *testing.T) {
	userdata := userInfo{
		Claims: map[string]any{"groups": []any{"admins"}},
		Groups: []string{"admins"},
	}
	idTokenClaims := map[string]any{
		"preferred_username": "alice",
		"sub":                "user-123",
	}

	mergeMissingOidcClaims(&userdata, idTokenClaims)

	if userdata.Claims["preferred_username"] != "alice" {
		t.Fatalf("preferred_username = %v, want alice", userdata.Claims["preferred_username"])
	}
	if userdata.Claims["sub"] != "user-123" {
		t.Fatalf("sub = %v, want user-123", userdata.Claims["sub"])
	}
	if _, ok := userdata.Claims["groups"]; !ok {
		t.Fatal("UserInfo groups claim should be preserved")
	}
}

func TestMergeMissingOidcClaims_UserInfoWinsOnConflict(t *testing.T) {
	userdata := userInfo{
		Claims: map[string]any{"email": "from-userinfo@example.com"},
	}
	idTokenClaims := map[string]any{"email": "from-idtoken@example.com"}

	mergeMissingOidcClaims(&userdata, idTokenClaims)

	if userdata.Claims["email"] != "from-userinfo@example.com" {
		t.Fatalf("email = %v, want UserInfo value preserved", userdata.Claims["email"])
	}
}

func TestOidcRedirectURLTrustProxyHeaders(t *testing.T) {
	settings.Config.Http.BaseURL = "/"
	settings.Config.Http.TrustProxyHeaders = true
	t.Cleanup(func() {
		settings.Config.Http.BaseURL = "/"
		settings.Config.Http.TrustProxyHeaders = false
	})

	req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/auth/oidc/login", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "filebrowser.example.com")

	got := OidcRedirectURL(req)
	want := "https://filebrowser.example.com/api/auth/oidc/callback"
	if got != want {
		t.Fatalf("OidcRedirectURL = %q, want %q", got, want)
	}
}

func TestOidcRedirectURLWithoutTrustProxyHeaders(t *testing.T) {
	settings.Config.Http.BaseURL = "/files/"
	settings.Config.Http.TrustProxyHeaders = false
	t.Cleanup(func() {
		settings.Config.Http.BaseURL = "/"
		settings.Config.Http.TrustProxyHeaders = false
	})

	req := httptest.NewRequest("GET", "http://filebrowser.example.com/files/api/auth/oidc/login", nil)
	req.Host = "filebrowser.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "spoofed.example.com")

	got := OidcRedirectURL(req)
	want := "http://filebrowser.example.com/files/api/auth/oidc/callback"
	if got != want {
		t.Fatalf("OidcRedirectURL = %q, want %q", got, want)
	}
}

// useOidcProvider publishes provider, with a verifier for clientID, to the handlers for the test's lifetime.
func useOidcProvider(t *testing.T, provider *oidc.Provider, clientID string) {
	t.Helper()
	old := settings.GetOidcProvider()
	t.Cleanup(func() { settings.SetOidcProvider(old) })
	settings.SetOidcProvider(settings.NewOidcProvider(provider, clientID))
}

// The OIDC routes stay registered while discovery retries, so a click on the login button must get
// a 503 that says so, and the login must work as soon as the provider is published, with no restart.
func TestOidcHandlersAnswer503UntilProviderDiscovered(t *testing.T) {
	withOidcTestAuthKey(t)
	cfg := &settings.Config.Auth.Methods.OidcAuth
	oldCfg, oldBase := *cfg, settings.Config.Http.BaseURL
	t.Cleanup(func() { *cfg, settings.Config.Http.BaseURL = oldCfg, oldBase })
	*cfg = settings.OidcConfig{AuthCommon: settings.AuthCommon{Enabled: true}, ClientID: "fb-client", Scopes: "openid"}
	settings.Config.Http.BaseURL = "/"
	oldProvider := settings.GetOidcProvider()
	t.Cleanup(func() { settings.SetOidcProvider(oldProvider) })
	settings.SetOidcProvider(nil)

	routes := []struct {
		name    string
		handler handleFunc
		url     string
	}{
		{"login", oidcLoginHandler, "https://files.example/api/auth/oidc/login"},
		{"callback", oidcCallbackHandler, "https://files.example/api/auth/oidc/callback?code=c1&state=s1"},
	}
	for _, route := range routes {
		status, err := route.handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, route.url, nil), nil)
		if status != http.StatusServiceUnavailable || err == nil || err.Error() != "OIDC provider unavailable, retrying" {
			t.Fatalf("%s without a provider: got (%d, %v), want 503 OIDC provider unavailable, retrying", route.name, status, err)
		}
	}

	provider := (&oidc.ProviderConfig{IssuerURL: "https://id.example", AuthURL: "https://id.example/auth"}).NewProvider(context.Background())
	useOidcProvider(t, provider, "fb-client")
	rec := httptest.NewRecorder()
	status, err := oidcLoginHandler(rec, httptest.NewRequest(http.MethodGet, "https://files.example/api/auth/oidc/login", nil), nil)
	if err != nil || status != 0 || rec.Code != http.StatusFound {
		t.Fatalf("login after discovery: status=%d err=%v code=%d, want a 302 to the issuer", status, err, rec.Code)
	}
}

func TestOidcCallbackHandlerProviderError(t *testing.T) {
	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenCalls.Add(1)
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	provider := (&oidc.ProviderConfig{IssuerURL: srv.URL, TokenURL: srv.URL}).NewProvider(context.Background())
	cfg := &settings.Config.Auth.Methods.OidcAuth
	oldCfg, oldBase := *cfg, settings.Config.Http.BaseURL
	t.Cleanup(func() { *cfg, settings.Config.Http.BaseURL = oldCfg, oldBase })
	cfg.Enabled = true
	useOidcProvider(t, provider, "x")
	settings.Config.Http.BaseURL = "/"

	state := strings.Repeat("a", oidcStateHexLength)
	otherState := strings.Repeat("b", oidcStateHexLength)
	tests := []struct {
		name       string
		query      string
		cookieName string
		cookie     string
		wantStatus int
		wantErr    string
	}{
		{"provider error", "state=" + state + "&error=access_denied&error_description=nope", attemptCookieName(oidcStateCookieName, state), state, http.StatusForbidden, "identity provider returned error: access_denied"},
		{"missing code", "state=" + state, attemptCookieName(oidcStateCookieName, state), state, http.StatusBadRequest, "missing OIDC authorization code"},
		{"bad state wins over provider error", "state=" + state + "&error=access_denied", attemptCookieName(oidcStateCookieName, state), otherState, http.StatusBadRequest, "invalid OIDC state"},
		{"provider error with legacy state cookie", "state=" + state + "&error=access_denied", oidcStateCookieName, state, http.StatusForbidden, "identity provider returned error: access_denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tokenCalls.Store(0)
			req := httptest.NewRequest("GET", "/api/auth/oidc/callback?"+tt.query, nil)
			req.AddCookie(&http.Cookie{Name: tt.cookieName, Value: tt.cookie})
			status, err := oidcCallbackHandler(httptest.NewRecorder(), req, nil)
			if status != tt.wantStatus || err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got (%d, %v), want status %d with error containing %q", status, err, tt.wantStatus, tt.wantErr)
			}
			if n := tokenCalls.Load(); n != 0 {
				t.Fatalf("token endpoint called %d times", n)
			}
		})
	}
}

func TestOidcPKCEAndClientAuth(t *testing.T) {
	tests := []struct {
		name         string
		clientSecret string
	}{
		{"confidential client sends PKCE and Basic auth", "top-secret"},
		{"public client omits client_secret and sends client_id in form", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withOidcTestAuthKey(t)
			var gotAuth string
			var gotForm url.Values
			var tokenCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/token" {
					http.Error(w, "unexpected path", http.StatusNotFound)
					return
				}
				tokenCalls.Add(1)
				_ = r.ParseForm()
				gotAuth = r.Header.Get("Authorization")
				gotForm = r.Form
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer"}`))
			}))
			defer srv.Close()

			provider := (&oidc.ProviderConfig{
				IssuerURL:   srv.URL,
				AuthURL:     srv.URL + "/authorize",
				TokenURL:    srv.URL + "/token",
				UserInfoURL: srv.URL + "/userinfo",
			}).NewProvider(context.Background())

			cfg := &settings.Config.Auth.Methods.OidcAuth
			oldCfg, oldHTTP := *cfg, settings.Config.Http
			t.Cleanup(func() { *cfg, settings.Config.Http = oldCfg, oldHTTP })
			*cfg = settings.OidcConfig{
				AuthCommon:   settings.AuthCommon{Enabled: true},
				ClientID:     "fb-client",
				ClientSecret: tt.clientSecret,
				Scopes:       "openid",
			}
			useOidcProvider(t, provider, "fb-client")
			settings.Config.Http.BaseURL = "/"
			settings.Config.Http.TrustProxyHeaders = false

			// 1. Login emits S256 challenge and stores verifier inside signed pending cookie.
			loginRec := httptest.NewRecorder()
			if status, err := oidcLoginHandler(loginRec, httptest.NewRequest(http.MethodGet, "https://files.example/api/auth/oidc/login", nil), nil); err != nil || status != 0 {
				t.Fatalf("oidcLoginHandler: status=%d err=%v", status, err)
			}
			authURL, err := url.Parse(loginRec.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			state := authURL.Query().Get("state")
			challenge := authURL.Query().Get("code_challenge")
			if authURL.Query().Get("code_challenge_method") != "S256" || challenge == "" {
				t.Fatalf("missing S256 challenge in %q", authURL.String())
			}
			pending := findPendingCookie(loginRec.Result().Cookies())
			if pending == nil {
				t.Fatal("missing signed pending cookie")
			}
			_, _, storedVerifier, ok := parseOidcPendingCookieValue(pending)
			if !ok || storedVerifier == "" || oauth2.S256ChallengeFromVerifier(storedVerifier) != challenge {
				t.Fatalf("pending cookie verifier mismatch: ok=%v verifier=%q", ok, storedVerifier)
			}
			if strings.Contains(loginRec.Header().Get("Location"), storedVerifier) {
				t.Fatal("code_verifier leaked in authorize redirect URL")
			}

			// 2. Callback exchanges code with matching code_verifier and proper client auth.
			cbReq := httptest.NewRequest(http.MethodGet, "https://files.example/api/auth/oidc/callback?code=c1&state="+url.QueryEscape(state), nil)
			cbReq.AddCookie(pending)
			cbRec := httptest.NewRecorder()
			_, _ = oidcCallbackHandler(cbRec, cbReq, nil) // stops at /userinfo 404 after token exchange
			if tokenCalls.Load() != 1 {
				t.Fatalf("token endpoint calls = %d, want 1", tokenCalls.Load())
			}
			if gotForm.Get("code_verifier") != storedVerifier {
				t.Fatalf("code_verifier = %q, want %q", gotForm.Get("code_verifier"), storedVerifier)
			}
			if tt.clientSecret == "" {
				if gotAuth != "" {
					t.Fatalf("public client sent Authorization header %q", gotAuth)
				}
				if gotForm.Get("client_id") != "fb-client" {
					t.Fatalf("public client client_id = %q, want fb-client", gotForm.Get("client_id"))
				}
				if _, hasSecret := gotForm["client_secret"]; hasSecret {
					t.Fatal("public client must not send client_secret")
				}
			} else if !strings.HasPrefix(gotAuth, "Basic ") {
				t.Fatalf("confidential client Authorization = %q, want Basic ...", gotAuth)
			}
			if cleared := findClearedPendingCookie(cbRec.Result().Cookies()); cleared == nil {
				t.Fatal("expected pending cookie cleared on callback")
			}
		})
	}
}

func TestOidcCallbackUpgradeCompatAndMismatchedState(t *testing.T) {
	withOidcTestAuthKey(t)
	var gotForm url.Values
	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		tokenCalls.Add(1)
		_ = r.ParseForm()
		gotForm = r.Form
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer"}`))
	}))
	defer srv.Close()

	provider := (&oidc.ProviderConfig{
		IssuerURL:   srv.URL,
		AuthURL:     srv.URL + "/authorize",
		TokenURL:    srv.URL + "/token",
		UserInfoURL: srv.URL + "/userinfo",
	}).NewProvider(context.Background())

	cfg := &settings.Config.Auth.Methods.OidcAuth
	oldCfg, oldBase := *cfg, settings.Config.Http.BaseURL
	t.Cleanup(func() { *cfg, settings.Config.Http.BaseURL = oldCfg, oldBase })
	*cfg = settings.OidcConfig{
		AuthCommon: settings.AuthCommon{Enabled: true},
		ClientID:   "fb-client",
		Scopes:     "openid",
	}
	useOidcProvider(t, provider, "fb-client")
	settings.Config.Http.BaseURL = "/"

	state := strings.Repeat("d", oidcStateHexLength)

	t.Run("legacy pending flow without verifier exchanges without PKCE", func(t *testing.T) {
		tokenCalls.Store(0)
		loginRec := httptest.NewRecorder()
		setOidcPendingLogin(loginRec, httptest.NewRequest(http.MethodGet, "/", nil), state, "/", "")
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?code=c1&state="+state, nil)
		req.AddCookie(findPendingCookie(loginRec.Result().Cookies()))
		_, _ = oidcCallbackHandler(httptest.NewRecorder(), req, nil)
		if tokenCalls.Load() != 1 {
			t.Fatalf("token endpoint calls = %d, want 1", tokenCalls.Load())
		}
		if _, hasVerifier := gotForm["code_verifier"]; hasVerifier {
			t.Fatalf("legacy flow should not send code_verifier, got %q", gotForm.Get("code_verifier"))
		}
	})

	t.Run("legacy state cookie without verifier exchanges without PKCE", func(t *testing.T) {
		tokenCalls.Store(0)
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?code=c1&state="+state, nil)
		req.AddCookie(&http.Cookie{Name: oidcStateCookieName, Value: state})
		_, _ = oidcCallbackHandler(httptest.NewRecorder(), req, nil)
		if tokenCalls.Load() != 1 {
			t.Fatalf("token endpoint calls = %d, want 1", tokenCalls.Load())
		}
		if _, hasVerifier := gotForm["code_verifier"]; hasVerifier {
			t.Fatalf("legacy state flow should not send code_verifier, got %q", gotForm.Get("code_verifier"))
		}
	})

	t.Run("mismatched state rejected before token exchange", func(t *testing.T) {
		tokenCalls.Store(0)
		loginRec := httptest.NewRecorder()
		setOidcPendingLogin(loginRec, httptest.NewRequest(http.MethodGet, "/", nil), state, "/", oauth2.GenerateVerifier())
		otherState := strings.Repeat("e", oidcStateHexLength)
		req := httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?code=c1&state="+otherState, nil)
		req.AddCookie(findPendingCookie(loginRec.Result().Cookies()))
		status, err := oidcCallbackHandler(httptest.NewRecorder(), req, nil)
		if status != http.StatusBadRequest || err == nil {
			t.Fatalf("got (%d, %v), want 400 invalid OIDC state", status, err)
		}
		if tokenCalls.Load() != 0 {
			t.Fatalf("token endpoint called %d times on mismatched state", tokenCalls.Load())
		}
	})
}
