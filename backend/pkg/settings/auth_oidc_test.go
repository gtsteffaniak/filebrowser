package settings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// discoveryError runs OIDC discovery against issuerURL under timeout and returns the error the
// real client stack produces.
func discoveryError(t *testing.T, issuerURL string, timeout time.Duration) error {
	t.Helper()
	_, err := discoverOidcProvider(OidcConfig{IssuerUrl: issuerURL}, timeout)
	if err == nil {
		t.Fatalf("discovery against %s succeeded", issuerURL)
	}
	return err
}

// closedServerURL returns the URL of a server that no longer listens, so a dial to it is refused.
func closedServerURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

// A network failure on the way to the issuer must start the server and retry, while an answer from
// the issuer (a status, a bad document, a mismatch, an untrusted certificate) must stay a fatal wrong config.
// A peer that accepts and then closes or stays silent has not answered, so it counts as a failure to reach.
func TestOidcIssuerUnreachable(t *testing.T) {
	closesWithoutResponse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer cannot hijack")
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	t.Cleanup(closesWithoutResponse.Close)
	neverAnswers := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // holds the connection open until the client gives up
	}))
	t.Cleanup(neverAnswers.Close)
	notFound := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(notFound.Close)
	notJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>maintenance</html>"))
	}))
	t.Cleanup(notJSON.Close)
	otherIssuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"https://other.example"}`))
	}))
	t.Cleanup(otherIssuer.Close)
	untrustedTLS := httptest.NewUnstartedServer(http.NotFoundHandler())
	untrustedTLS.Config.ErrorLog = log.New(io.Discard, "", 0) // the rejected handshake is the point, not noise
	untrustedTLS.StartTLS()
	t.Cleanup(untrustedTLS.Close)

	const wellKnown = "https://issuer.example.invalid/.well-known/openid-configuration"
	dnsFailure := &url.Error{Op: "Get", URL: wellKnown, Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
		Err: "no such host", Name: "issuer.example.invalid", IsNotFound: true,
	}}}
	timeout := &url.Error{Op: "Get", URL: wellKnown, Err: context.DeadlineExceeded}
	// crypto/tls reports a fatal alert sent by the peer as an OpError with Op "remote error".
	tlsAlert := &url.Error{Op: "Get", URL: wellKnown, Err: &net.OpError{Op: "remote error", Err: errors.New("tls: bad certificate")}}

	tests := []struct {
		name        string
		err         error
		unreachable bool
	}{
		{"dns lookup failure", dnsFailure, true},
		{"connection refused", discoveryError(t, closedServerURL(t), oidcDiscoveryTimeout), true},
		{"connection closed before any response", discoveryError(t, closesWithoutResponse.URL, oidcDiscoveryTimeout), true},
		{"issuer accepts but never answers within the deadline", discoveryError(t, neverAnswers.URL, 50*time.Millisecond), true},
		{"timeout", timeout, true},
		{"404 from the issuer", discoveryError(t, notFound.URL, oidcDiscoveryTimeout), false},
		{"non-JSON discovery document", discoveryError(t, notJSON.URL, oidcDiscoveryTimeout), false},
		{"issuer mismatch", discoveryError(t, otherIssuer.URL, oidcDiscoveryTimeout), false},
		{"untrusted TLS certificate", discoveryError(t, untrustedTLS.URL, oidcDiscoveryTimeout), false},
		{"TLS alert sent by the issuer", tlsAlert, false},
		{"port out of range in issuerUrl", discoveryError(t, "https://127.0.0.1:65536", oidcDiscoveryTimeout), false},
		{"plain error", errors.New("boom"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := oidcIssuerUnreachable(tt.err); got != tt.unreachable {
				t.Fatalf("oidcIssuerUnreachable(%v) = %v, want %v", tt.err, got, tt.unreachable)
			}
		})
	}
}

// Passkeys are a second factor on password accounts (BeginMFALogin checks the password first),
// so a passkey-only config beside OIDC has no login to fall back to and must stay fatal.
func TestOtherLoginMethodEnabled(t *testing.T) {
	oldMethods := Config.Auth.Methods
	t.Cleanup(func() { Config.Auth.Methods = oldMethods })

	oidcOnly := LoginMethods{OidcAuth: OidcConfig{AuthCommon: AuthCommon{Enabled: true}}}
	enabled := AuthCommon{Enabled: true}
	tests := []struct {
		name    string
		methods LoginMethods
		want    bool
	}{
		{"oidc only", oidcOnly, false},
		{"oidc and passkey", LoginMethods{OidcAuth: oidcOnly.OidcAuth, PasskeyAuth: PasskeyAuthConfig{Enabled: true}}, false},
		{"oidc and password", LoginMethods{OidcAuth: oidcOnly.OidcAuth, PasswordAuth: PasswordAuthConfig{Enabled: true}}, true},
		{"oidc and proxy", LoginMethods{OidcAuth: oidcOnly.OidcAuth, ProxyAuth: ProxyAuthConfig{AuthCommon: enabled}}, true},
		{"oidc and ldap", LoginMethods{OidcAuth: oidcOnly.OidcAuth, LdapAuth: LdapConfig{AuthCommon: enabled}}, true},
		{"oidc and jwt", LoginMethods{OidcAuth: oidcOnly.OidcAuth, JwtAuth: JwtAuthConfig{AuthCommon: enabled}}, true},
		{"oidc and noauth", LoginMethods{OidcAuth: oidcOnly.OidcAuth, NoAuth: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Config.Auth.Methods = tt.methods
			if got := otherLoginMethodEnabled(); got != tt.want {
				t.Fatalf("otherLoginMethodEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

// The retry is what turns an outage into a working OIDC login without a restart: it must keep
// going past failed attempts, including an answer that would be fatal at startup, and publish
// the provider as soon as discovery succeeds.
func TestRetryOidcDiscoveryPublishesProviderOnceDiscoverySucceeds(t *testing.T) {
	const failedAttempts = 2
	var attempts atomic.Int32
	var issuer *httptest.Server
	issuer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) <= failedAttempts {
			http.Error(w, "warming up", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"issuer":%q}`, issuer.URL)
	}))
	t.Cleanup(issuer.Close)
	t.Cleanup(func() { SetOidcProvider(nil) })
	SetOidcProvider(nil)

	retryOidcDiscovery(OidcConfig{ClientID: "example-client", IssuerUrl: issuer.URL}, time.Millisecond)

	if got := attempts.Load(); got != failedAttempts+1 {
		t.Fatalf("discovery attempts = %d, want %d", got, failedAttempts+1)
	}
	if provider := GetOidcProvider(); provider == nil || provider.Verifier == nil {
		t.Fatalf("GetOidcProvider() = %+v, want the discovered provider with its verifier", provider)
	}
}

// A box that boots before its uplink must still serve the password login when the OIDC issuer
// does not answer: setupAuth warns and returns instead of exiting the process.
func TestSetupAuthStartsWithPasswordWhenOidcIssuerUnreachable(t *testing.T) {
	oldAuth, oldLoginMethod := Config.Auth, Config.UserDefaults.Account.LoginMethod
	t.Cleanup(func() {
		Config.Auth, Config.UserDefaults.Account.LoginMethod = oldAuth, oldLoginMethod
		SetOidcProvider(nil)
	})
	Config.Auth.AuthMethods = nil
	Config.Auth.Methods = LoginMethods{
		PasswordAuth: PasswordAuthConfig{Enabled: true},
		OidcAuth: OidcConfig{
			AuthCommon: AuthCommon{Enabled: true},
			ClientID:   "example-client",
			IssuerUrl:  closedServerURL(t),
		},
	}

	// The fatal path would exit the test binary here. The retry goroutine this leaves
	// behind holds its own copy of the config and dials a closed port, so it cannot
	// touch Config or publish a provider.
	setupAuth(false)

	if got := GetOidcProvider(); got != nil {
		t.Fatalf("GetOidcProvider() = %v, want nil until discovery succeeds", got)
	}
	if want := []string{"password", "oidc"}; !slices.Equal(Config.Auth.AuthMethods, want) {
		t.Fatalf("AuthMethods = %v, want %v", Config.Auth.AuthMethods, want)
	}
}
