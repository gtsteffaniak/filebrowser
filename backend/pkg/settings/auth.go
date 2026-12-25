package settings

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	ldap "github.com/go-ldap/ldap/v3"
	"github.com/gtsteffaniak/filebrowser/backend/internal/version"
	"github.com/gtsteffaniak/go-logger/logger"
)

// userAgentTransport wraps an http.RoundTripper to add a User-Agent header
type userAgentTransport struct {
	base      http.RoundTripper
	userAgent string
}

// RoundTrip implements the http.RoundTripper interface
func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone the request to avoid modifying the original
	reqCopy := req.Clone(req.Context())
	// Set User-Agent header if not already set
	if reqCopy.Header.Get("User-Agent") == "" {
		reqCopy.Header.Set("User-Agent", t.userAgent)
	}
	return t.base.RoundTrip(reqCopy)
}

// AuthCommon contains fields shared across multiple authentication methods
type AuthCommon struct {
	Enabled           bool     `json:"enabled"`           // whether to enable this authentication method.
	AdminGroup        string   `json:"adminGroup"`        // if set, users in this group will be granted admin privileges
	UserGroups        []string `json:"userGroups"`        // if set, only users in these groups are allowed to log in. Blocks all other users even with valid credentials.
	GroupsClaim       string   `json:"groupsClaim"`       // the JSON field name to read groups from. Default is "groups"
	UserIdentifier    string   `json:"userIdentifier"`    // the field value to use as the username. Default is "preferred_username" in oidc, "sub" in jwt. Other common values are "email" or "username", or "phone"
	DisableVerifyTLS  bool     `json:"disableVerifyTLS"`  // disable TLS verification (insecure, for testing only)
	LogoutRedirectUrl string   `json:"logoutRedirectUrl"` // if provider logout url is provided, filebrowser will also redirect to logout url. Custom logout query params are respected.
	CreateUser        bool     `json:"createUser"`        // deprecated: always true for supported authentication methods
}

type Auth struct {
	TokenExpirationHours int          `json:"tokenExpirationHours"` // time in hours each web UI session token is valid for. Default is 2 hours.
	Methods              LoginMethods `json:"methods"`
	Key                  string       `json:"key"`           // secret: HMAC key for JWT tokens. If unset in config/env, one is generated and stored in the application database.
	TotpSecret           string       `json:"totpSecret"`    // secret: secret used to encrypt TOTP secrets
	AdminUsername        string       `json:"adminUsername"` // deprecated: use auth.methods.password.adminUsername. secret: password-auth admin username.
	AdminPassword        string       `json:"adminPassword"` // deprecated: use auth.methods.password.adminPassword. secret: password-auth admin password.
	AuthMethods          []string     `json:"-"`
}

// ConfigTriggersAdminPasswordReset reports whether startup should sync auth.adminPassword from config into the admin user record.
// Blank or "admin" leaves the stored password unchanged across restarts.
func ConfigTriggersAdminPasswordReset() bool {
	p := PasswordAdminPassword()
	return p != "" && p != "admin"
}

type LoginMethods struct {
	ProxyAuth    ProxyAuthConfig    `json:"proxy" validate:"omitempty"`
	NoAuth       bool               `json:"noauth"` // if set to true, overrides all other auth methods and disables authentication
	PasswordAuth PasswordAuthConfig `json:"password" validate:"omitempty"`
	OidcAuth     OidcConfig         `json:"oidc" validate:"omitempty"`
	LdapAuth     LdapConfig         `json:"ldap" validate:"omitempty"`
	JwtAuth      JwtAuthConfig      `json:"jwt" validate:"omitempty"`
	PasskeyAuth  PasskeyAuthConfig  `json:"passkey" validate:"omitempty"`
}

type PasswordAuthConfig struct {
	Enabled       bool      `json:"enabled"`
	AdminUsername string    `json:"adminUsername"`                  // secret: admin username auto-assigned. If not set, the default is "admin".
	AdminPassword string    `json:"adminPassword"`                  // secret: password for admin auto-assigned admin account. If set, reset on startup.
	MinLength     int       `json:"minLength" validate:"omitempty"` // minimum pasword length required, default is 5.
	Signup        bool      `json:"signup" validate:"omitempty"`    // allow signups on login page if enabled -- not secure.
	Recaptcha     Recaptcha `json:"recaptcha" validate:"omitempty"` // recaptcha config. If configured will show up the checkbox verification in the login page
	EnforcedOtp   bool      `json:"enforcedOtp"`                    // if set to true, TOTP is enforced for all password users users. Otherwise, users can choose to enable TOTP.
}

// PasswordAdminUsername returns the password-auth admin username.
// auth.methods.password.adminUsername takes priority; otherwise auth.adminUsername;
// otherwise "admin".
func PasswordAdminUsername() string {
	if u := strings.TrimSpace(Config.Auth.Methods.PasswordAuth.AdminUsername); u != "" {
		return u
	}
	if u := strings.TrimSpace(Config.Auth.AdminUsername); u != "" {
		return u
	}
	return "admin"
}

// PasswordAdminPassword returns the password-auth admin password override.
// auth.methods.password.adminPassword takes priority; otherwise auth.adminPassword.
func PasswordAdminPassword() string {
	if p := Config.Auth.Methods.PasswordAuth.AdminPassword; p != "" {
		return p
	}
	return Config.Auth.AdminPassword
}

// MigrateLegacyPasswordAdminFromAuth copies deprecated top-level auth.adminUsername and
// auth.adminPassword into auth.methods.password in memory when the nested keys are
// unset (or still the generated "admin" placeholder). It does not rewrite the config file.
func MigrateLegacyPasswordAdminFromAuth() {
	pwd := &Config.Auth.Methods.PasswordAuth
	legacyUser := strings.TrimSpace(Config.Auth.AdminUsername)
	if legacyUser != "" {
		nestedUser := strings.TrimSpace(pwd.AdminUsername)
		if nestedUser == "" || (nestedUser == "admin" && legacyUser != "admin") {
			pwd.AdminUsername = legacyUser
			logger.Warning("auth.adminUsername is deprecated; use auth.methods.password.adminUsername")
		}
	}
	legacyPass := Config.Auth.AdminPassword
	if legacyPass != "" {
		nestedPass := pwd.AdminPassword
		if nestedPass == "" || (nestedPass == "admin" && legacyPass != "admin") {
			pwd.AdminPassword = legacyPass
			logger.Warning("auth.adminPassword is deprecated; use auth.methods.password.adminPassword")
		}
	}
}

type ProxyAuthConfig struct {
	AuthCommon `json:",inline"`
	Header     string `json:"header"` // required header to use for authentication. Security Warning: FileBrowser blindly accepts the header value as username.
}

type Recaptcha struct {
	Host   string `json:"host" validate:"required"`   // google recaptcha host, for example: https://www.google.com/recaptcha/api.js
	Key    string `json:"key" validate:"required"`    // v2 site key
	Secret string `json:"secret" validate:"required"` // secret: v2 secret key
}

// ValidateRecaptcha disables recaptcha at startup if the configured host isn't a valid https URL
func ValidateRecaptcha() {
	r := &Config.Auth.Methods.PasswordAuth.Recaptcha
	if r.Host == "" || r.Key == "" {
		return
	}
	parsed, err := url.Parse(r.Host)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "" {
		logger.Warning(fmt.Sprintf("configured recaptcha host %q is not a valid https URL - disabling recaptcha", r.Host))
		r.Host = ""
		r.Key = ""
	}
}

// OpenID OAuth2.0
type OidcConfig struct {
	AuthCommon   `json:",inline"`
	ClientID     string `json:"clientId"`     // secret: client id of the OIDC application
	ClientSecret string `json:"clientSecret"` // secret: client secret of the OIDC application (optional for public PKCE clients)
	IssuerUrl    string `json:"issuerUrl"`    // authorization URL of the OIDC provider
	Scopes       string `json:"scopes"`       // scopes to request from the OIDC provider
}

// OidcProvider is the issuer discovered from issuerUrl, with the ID token verifier built on it.
type OidcProvider struct {
	*oidc.Provider
	Verifier *oidc.IDTokenVerifier
}

// NewOidcProvider pairs a discovered provider with the ID token verifier for clientID.
func NewOidcProvider(provider *oidc.Provider, clientID string) *OidcProvider {
	return &OidcProvider{
		Provider: provider,
		Verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
	}
}

// Timing of OIDC discovery: each attempt gets a deadline, and the background retry
// after an unreachable issuer at startup doubles its wait up to the cap.
const (
	oidcDiscoveryTimeout  = 30 * time.Second
	oidcRetryInitialDelay = 30 * time.Second
	oidcRetryMaxDelay     = 5 * time.Minute
)

// oidcProvider stays nil until discovery succeeds, at startup or in retryOidcDiscovery.
var oidcProvider atomic.Pointer[OidcProvider]

// GetOidcProvider returns the discovered OIDC provider, or nil while the issuer is still unreachable.
func GetOidcProvider() *OidcProvider {
	return oidcProvider.Load()
}

// SetOidcProvider publishes a discovered provider to the handlers, or clears it with nil.
func SetOidcProvider(provider *OidcProvider) {
	oidcProvider.Store(provider)
}

type LdapConfig struct {
	AuthCommon   `json:",inline"`
	Server       string `json:"server"`       // scheme://host:port of the LDAP server (e.g. ldap://localhost:389)
	BaseDN       string `json:"baseDN"`       // LDAP search base DN (e.g. dc=ldap,dc=goauthentik,dc=io)
	UserDN       string `json:"userDN"`       // Bind DN for service account (e.g. cn=admin,ou=users,dc=ldap,dc=goauthentik,dc=io)
	UserPassword string `json:"userPassword"` // secret: bind password for the LDAP service account
	UserFilter   string `json:"userFilter"`   // Search filter for finding user by username. Default (&(cn=%s)(objectClass=user)); override e.g. (email=%s) or (sAMAccountName=%s) for other directories.
	Port         int    `json:"-"`            // derived from server
	Scheme       string `json:"-"`            // derived from server
	Host         string `json:"-"`            // derived from server
}

// JwtAuthConfig configures external JWT token authentication
// Similar to Grafana's JWT auth: verifies HS* tokens with a shared secret, or RS*/ES* with a PEM public key (or certificate)
// The query parameter is hardcoded to "jwt" (e.g. ?jwt=<token>)
type JwtAuthConfig struct {
	AuthCommon `json:",inline"`
	Header     string `json:"header"`    // HTTP header to look for JWT token (e.g. X-JWT-Assertion). Default is "X-JWT-Assertion"
	Secret     string `json:"secret"`    // secret: Shared secret key/bytes for verifying JWT token signatures (required, eg PUBLIC KEY, RSA PUBLIC KEY, EC PUBLIC KEY, or CERTIFICATE)
	Algorithm  string `json:"algorithm"` // JWT signing algorithm (HS256, HS384, HS512, RS256, ES256). Default is "HS256"
}

// PasskeyAuthConfig configures WebAuthn / Passkey authentication as a second factor.
type PasskeyAuthConfig struct {
	Enabled         bool     `json:"enabled"`         // whether to enable passkey MFA
	RPDisplayName   string   `json:"rpDisplayName"`   // the Relying Party display name (defaults to frontend name)
	RPID            string   `json:"rpId"`            // the Relying Party ID; if empty, auto-derived from base URL host
	RPOrigins       []string `json:"rpOrigins"`       // allowed origins; if empty, auto-derived from base URL
	LoginButtonText string   `json:"loginButtonText"` // custom text for the passkey login button
}

// ValidateLdapAuth checks LDAP config and sets defaults. Call when LDAP is enabled.
func ValidateLdapAuth() error {
	ldapCfg := &Config.Auth.Methods.LdapAuth
	if ldapCfg.Server == "" {
		return fmt.Errorf("LDAP server is required when LDAP is enabled")
	}
	scheme, host, port, err := parseLdapServer(ldapCfg.Server)
	if err != nil {
		return fmt.Errorf("LDAP server is invalid: %w", err)
	}
	ldapCfg.Server = fmt.Sprintf("%s://%s:%d", scheme, host, port)
	ldapCfg.Scheme = scheme
	ldapCfg.Host = host
	ldapCfg.Port = port

	if ldapCfg.BaseDN == "" {
		return fmt.Errorf("LDAP baseDN is required when LDAP is enabled")
	}
	if ldapCfg.UserDN == "" {
		return fmt.Errorf("LDAP userDN (bind DN) is required when LDAP is enabled")
	}
	if ldapCfg.UserFilter == "" {
		ldapCfg.UserFilter = "(&(cn=%s)(objectClass=user))"
	}
	if ldapCfg.GroupsClaim == "" {
		ldapCfg.GroupsClaim = defaultLdapGroupsClaim
	}
	applyAuthCommonDefaults(&ldapCfg.AuthCommon)
	if err := verifyLdapConnection(); err != nil {
		logger.Fatalf("LDAP connection check failed: %v", err)
	}
	return nil
}

// validateOidcAuth applies the OIDC defaults, discovers the issuer and publishes the provider.
func validateOidcAuth() error {
	oidcCfg := &Config.Auth.Methods.OidcAuth // Use a pointer to modify the original config
	applyAuthCommonDefaults(&oidcCfg.AuthCommon)
	if oidcCfg.UserIdentifier == "" {
		oidcCfg.UserIdentifier = "preferred_username"
	}
	if oidcCfg.Scopes == "" {
		oidcCfg.Scopes = "openid email profile"
	}

	if !oidcCfg.Enabled {
		return errors.New("OIDC is not enabled")
	}
	if oidcCfg.DisableVerifyTLS {
		logger.Warning("OIDC TLS verification is disabled.")
	}

	provider, err := discoverOidcProvider(*oidcCfg, oidcDiscoveryTimeout)
	if err != nil {
		return err
	}
	oidcProvider.Store(provider)

	return nil
}

// discoverOidcProvider fetches the issuer's discovery document within timeout and builds the
// ID token verifier on it. The provider keeps only the HTTP client, so the deadline does not
// outlive discovery.
func discoverOidcProvider(oidcCfg OidcConfig, timeout time.Duration) (*OidcProvider, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Create a custom HTTP client with proper User-Agent to avoid being blocked by bot protection
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment, // Respect HTTP_PROXY, HTTPS_PROXY, and NO_PROXY environment variables
	}

	// If disableVerifyTLS is true, disable TLS verification
	if oidcCfg.DisableVerifyTLS {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	// Create custom client with User-Agent header to bypass bot protection (like Cloudflare Bot Fight Mode)
	customClient := &http.Client{
		Transport: &userAgentTransport{
			base:      transport,
			userAgent: fmt.Sprintf("FileBrowser Quantum - %s (OIDC Client)", version.Version),
		},
	}

	// Use oidc.ClientContext to pass the custom client to the OIDC library
	ctx = oidc.ClientContext(ctx, customClient)

	provider, err := oidc.NewProvider(ctx, oidcCfg.IssuerUrl)
	if err != nil {
		transport.CloseIdleConnections() // a failed attempt's transport is dropped, so its keep-alive connection must not linger
		return nil, fmt.Errorf("url '%v' failed to create OIDC provider: %w", oidcCfg.IssuerUrl, err)
	}

	return NewOidcProvider(provider, oidcCfg.ClientID), nil
}

// oidcIssuerUnreachable reports whether err is a connectivity failure on the way to the issuer
// (a DNS lookup, a refused or unreachable dial, a reset, a connection closed before any
// response, a timeout) rather than an answer from it. An HTTP status, a bad discovery
// document, an issuer mismatch, a TLS failure and a malformed address are answers or typos,
// so they still mean a wrong config.
func oidcIssuerUnreachable(err error) bool {
	var dnsErr *net.DNSError
	var sysErr *os.SyscallError
	if errors.As(err, &dnsErr) || errors.As(err, &sysErr) || errors.Is(err, io.EOF) {
		return true
	}

	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// otherLoginMethodEnabled reports whether a login method besides OIDC is enabled, so the
// server stays usable while the issuer is unreachable. Passkeys are a second factor on
// password accounts, not a login of their own.
func otherLoginMethodEnabled() bool {
	m := Config.Auth.Methods
	return m.PasswordAuth.Enabled || m.ProxyAuth.Enabled || m.LdapAuth.Enabled || m.JwtAuth.Enabled || m.NoAuth
}

// retryOidcDiscovery repeats discovery, waiting delay and then doubling it up to
// oidcRetryMaxDelay between attempts, until one succeeds and the provider is published.
func retryOidcDiscovery(oidcCfg OidcConfig, delay time.Duration) {
	for {
		time.Sleep(delay)

		provider, err := discoverOidcProvider(oidcCfg, oidcDiscoveryTimeout)
		if err == nil {
			oidcProvider.Store(provider)
			logger.Info("OIDC Auth configured successfully")
			return
		}

		delay = min(delay*2, oidcRetryMaxDelay)
		logger.Warningf("OIDC provider setup failed, retrying in %s: %v", delay, err)
	}
}

func parseLdapServer(server string) (scheme, host string, port int, err error) {
	parts := strings.Split(server, "://")
	if len(parts) != 2 {
		return "", "", 0, fmt.Errorf("invalid LDAP server: %s", server)
	}
	scheme = strings.ToLower(parts[0])
	if scheme != "ldap" && scheme != "ldaps" {
		return "", "", 0, fmt.Errorf("invalid LDAP scheme: %s", scheme)
	}
	hostParts := strings.Split(parts[1], ":")
	host = strings.TrimSuffix(hostParts[0], "/")
	if len(hostParts) > 1 && hostParts[1] != "" {
		port, err = strconv.Atoi(strings.TrimSuffix(hostParts[1], "/"))
		if err != nil || port == 0 {
			return "", "", 0, fmt.Errorf("invalid LDAP port: %s", hostParts[1])
		}
	} else {
		if scheme == "ldaps" {
			port = 636
		} else {
			port = 389
		}
	}
	return scheme, host, port, nil
}

// VerifyLdapConnection tests that the LDAP server is reachable, can bind (if credentials set), and responds to a search.
func verifyLdapConnection() error {
	if Config.Auth.Methods.LdapAuth.Server == "" {
		return fmt.Errorf("LDAP server is required when LDAP is enabled")
	}
	if Config.Auth.Methods.LdapAuth.BaseDN == "" {
		return fmt.Errorf("LDAP baseDN is required for connection verification")
	}
	var opts []ldap.DialOpt
	scheme := Config.Auth.Methods.LdapAuth.Scheme
	host := Config.Auth.Methods.LdapAuth.Host
	port := Config.Auth.Methods.LdapAuth.Port
	if Config.Auth.Methods.LdapAuth.DisableVerifyTLS && scheme == "ldaps" {
		opts = append(opts, ldap.DialWithTLSConfig(&tls.Config{InsecureSkipVerify: true}))
	}
	fullURL := fmt.Sprintf("%s://%s:%d", scheme, host, port)
	conn, err := ldap.DialURL(fullURL, opts...)
	if err != nil {
		return fmt.Errorf("LDAP connection failed (is the LDAP outpost running at %s? use port 389 for LDAP, 636 for LDAPS; this is not the HTTP port): %w", fullURL, err)
	}
	defer conn.Close()
	if Config.Auth.Methods.LdapAuth.UserDN != "" && Config.Auth.Methods.LdapAuth.UserPassword != "" {
		if err = conn.Bind(Config.Auth.Methods.LdapAuth.UserDN, Config.Auth.Methods.LdapAuth.UserPassword); err != nil {
			return fmt.Errorf("LDAP bind failed (check userDN and userPassword): %w", err)
		}
		defer func() { _ = conn.Unbind() }()
	}
	// Dummy search to verify the server responds to LDAP search (same path that fails at login if misconfigured).
	searchRequest := ldap.NewSearchRequest(
		Config.Auth.Methods.LdapAuth.BaseDN,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0,
		0,
		false,
		"(objectClass=*)",
		[]string{"1.1"}, // no attributes
		nil,
	)
	_, err = conn.Search(searchRequest)
	if err != nil {
		return fmt.Errorf("LDAP search test failed (server may require StartTLS or bind before search): %w", err)
	}
	return nil
}

// ValidateProxyAuth checks proxy config. Call when proxy auth is enabled.
func ValidateProxyAuth() error {
	proxyCfg := &Config.Auth.Methods.ProxyAuth
	if proxyCfg.Header == "" {
		return fmt.Errorf("proxy header is required when proxy auth is enabled")
	}
	if (len(proxyCfg.UserGroups) > 0 || proxyCfg.AdminGroup != "") && proxyCfg.GroupsClaim == "" {
		return fmt.Errorf("groupsClaim is required when userGroups or adminGroup is set for proxy auth")
	}
	return nil
}

// ValidateJwtAuth checks JWT config and sets defaults. Call when JWT auth is enabled.
func ValidateJwtAuth() error {
	jwtCfg := &Config.Auth.Methods.JwtAuth
	if jwtCfg.Secret == "" {
		return fmt.Errorf("JWT secret is required when JWT auth is enabled")
	}
	if jwtCfg.Header == "" {
		jwtCfg.Header = "X-JWT-Assertion"
	}
	if jwtCfg.Algorithm == "" {
		jwtCfg.Algorithm = "HS256"
	}
	applyAuthCommonDefaults(&jwtCfg.AuthCommon)
	if jwtCfg.UserIdentifier == "" {
		jwtCfg.UserIdentifier = "sub"
	}
	// Validate algorithm
	validAlgos := map[string]bool{
		"HS256": true, "HS384": true, "HS512": true,
		"RS256": true, "RS384": true, "RS512": true,
		"ES256": true, "ES384": true, "ES512": true,
	}
	if !validAlgos[jwtCfg.Algorithm] {
		return fmt.Errorf("unsupported JWT algorithm: %s. Supported: HS256, HS384, HS512, RS256, RS384, RS512, ES256, ES384, ES512", jwtCfg.Algorithm)
	}
	return nil
}
