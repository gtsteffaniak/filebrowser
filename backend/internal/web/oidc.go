package web

import (
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
	"golang.org/x/oauth2"
)

const (
	oidcStateCookieName       = "filebrowser_oidc_state"
	oidcRedirectCookieName    = "filebrowser_oidc_redirect"
	oidcPendingCookieName     = "filebrowser_oidc_pending"
	oidcPendingAttemptPrefix  = oidcPendingCookieName + "_"
	oidcPendingPayloadVer     = 1
	oidcFlowCookieMaxAge      = 600 // seconds
	oidcStateBytes            = 16
	oidcStateHexLength        = oidcStateBytes * 2
	maxOidcPendingCookieBytes = 4096
	oidcLegacyFlowCookiePath  = "/"
)

type oidcPendingFlow struct {
	V        int    `json:"v"`
	State    string `json:"s"`
	Redirect string `json:"r,omitempty"`
	Verifier string `json:"cv,omitempty"`
}

func oidcFlowCookiePath() string {
	return shareUISessionCookiePath()
}

func oidcFlowCookie(r *http.Request, name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     oidcFlowCookiePath(),
		Domain:   sessionCookieDomain(r),
		HttpOnly: true,
		Secure:   requestScheme(r) == "https",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}
}

func oidcLegacyFlowCookie(r *http.Request, name, value string, maxAge int) *http.Cookie {
	c := oidcFlowCookie(r, name, value, maxAge)
	c.Path = oidcLegacyFlowCookiePath
	return c
}

func attemptCookieName(base, state string) string {
	return base + "_" + state
}

func oidcPendingSigningKey() []byte {
	return []byte(settings.Config.Auth.Key)
}

// oidcPendingAttemptCookieName returns the per-attempt pending-login cookie name for state.
// Each login attempt gets its own cookie name, so a callback response can only ever delete
// the cookie of the attempt it belongs to, even if responses reach the browser out of order.
func oidcPendingAttemptCookieName(state string) string {
	return oidcPendingAttemptPrefix + state
}

func parseOidcPendingCookieValue(c *http.Cookie) (state, redirect, verifier string, ok bool) {
	if settings.Config.Auth.Key == "" {
		return "", "", "", false
	}
	payload, verified := utils.VerifyHMACSHA256Base64URL(oidcPendingSigningKey(), c.Value)
	if !verified {
		return "", "", "", false
	}
	var flow oidcPendingFlow
	if err := json.Unmarshal(payload, &flow); err != nil || flow.V != oidcPendingPayloadVer || len(flow.State) != oidcStateHexLength {
		return "", "", "", false
	}
	return flow.State, flow.Redirect, flow.Verifier, true
}

func oidcPendingCookieTooLarge(name, signed string) bool {
	// RFC 6265 requires clients to store at least 4096 bytes per cookie (name + value).
	return len(name)+len(signed) > maxOidcPendingCookieBytes
}

func signOidcPendingFlow(name, state, redirect, verifier string) (string, bool) {
	if settings.Config.Auth.Key == "" {
		return "", false
	}
	flow := oidcPendingFlow{V: oidcPendingPayloadVer, State: state, Redirect: redirect, Verifier: verifier}
	raw, err := json.Marshal(flow)
	if err != nil {
		return "", false
	}
	signed := utils.SignHMACSHA256Base64URL(oidcPendingSigningKey(), raw)
	return signed, !oidcPendingCookieTooLarge(name, signed)
}

func oidcPendingRedirectForCookie(name, state, redirect, verifier string) string {
	if _, ok := signOidcPendingFlow(name, state, redirect, verifier); ok {
		return redirect
	}
	base := settings.Config.Http.BaseURL
	if redirect != base {
		if _, ok := signOidcPendingFlow(name, state, base, verifier); ok {
			logger.Warningf("OIDC post-login redirect trimmed to fit pending cookie size limit")
			return base
		}
	}
	if redirect != "" {
		if _, ok := signOidcPendingFlow(name, state, "", verifier); ok {
			logger.Warningf("OIDC post-login redirect dropped to fit pending cookie size limit")
			return ""
		}
	}
	logger.Errorf("OIDC pending login cookie exceeds browser size limit even without redirect")
	return ""
}

// setOidcPendingLogin stores state, redirect, and PKCE verifier for a new login attempt in a
// cookie named after that attempt's state. It expires older pending-login cookies (including
// the previous fixed-name cookie) so that only the newest attempt stays pending: a newer
// login wins.
func setOidcPendingLogin(w http.ResponseWriter, r *http.Request, state, redirect, verifier string) {
	expireLegacyPerAttemptOidcCookies(w, r)
	name := oidcPendingAttemptCookieName(state)
	redirect = oidcPendingRedirectForCookie(name, state, redirect, verifier)
	signed, ok := signOidcPendingFlow(name, state, redirect, verifier)
	if !ok {
		return
	}
	expireOtherOidcPendingCookies(w, r, name)
	http.SetCookie(w, oidcFlowCookie(r, name, signed, oidcFlowCookieMaxAge))
}

// expireOtherOidcPendingCookies expires every pending-login cookie on the request except keep:
// earlier per-attempt cookies and the fixed-name cookie written by older versions.
func expireOtherOidcPendingCookies(w http.ResponseWriter, r *http.Request, keep string) {
	for _, c := range r.Cookies() {
		if c.Name == keep {
			continue
		}
		if c.Name == oidcPendingCookieName || strings.HasPrefix(c.Name, oidcPendingAttemptPrefix) {
			http.SetCookie(w, oidcFlowCookie(r, c.Name, "", -1))
		}
	}
}

func clearOidcPendingCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, oidcFlowCookie(r, name, "", -1))
}

func expireLegacyPerAttemptOidcCookies(w http.ResponseWriter, r *http.Request) {
	statePrefix := oidcStateCookieName + "_"
	redirectPrefix := oidcRedirectCookieName + "_"
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, statePrefix) || strings.HasPrefix(c.Name, redirectPrefix) {
			http.SetCookie(w, oidcLegacyFlowCookie(r, c.Name, "", -1))
		}
	}
}

// validateOidcCallbackState checks the returned state against the cookie for that attempt.
//
// Each pending login lives in its own cookie named after its state
// (filebrowser_oidc_pending_<state>), and a callback only ever reads or clears the cookie
// named after the state it carries. A callback never touches another attempt's cookie, so a
// stale tab, a forged callback, or a slow callback response that reaches the browser after a
// newer login started cannot invalidate the newer login. The attempt's cookie is cleared
// only when a matching callback consumes it (single use) or when that cookie is invalid.
// The PKCE code verifier stored in that cookie is returned for the token exchange; flows
// started before PKCE (or via the legacy state/redirect cookies) have no verifier.
//
// The fixed-name cookie written by older versions is still accepted so a login started
// before an upgrade can finish.
func validateOidcCallbackState(r *http.Request, w http.ResponseWriter) (postLoginRedirect, codeVerifier string, status int, err error) {
	stateParam := r.URL.Query().Get("state")
	if len(stateParam) != oidcStateHexLength {
		return "", "", http.StatusBadRequest, fmt.Errorf("invalid OIDC state")
	}
	if _, err := hex.DecodeString(stateParam); err != nil {
		return "", "", http.StatusBadRequest, fmt.Errorf("invalid OIDC state")
	}

	postLoginRedirect = settings.Config.Http.BaseURL
	pendingName := oidcPendingAttemptCookieName(stateParam)
	pendingCookie, cookieErr := r.Cookie(pendingName)
	if cookieErr != nil && cookieErr != http.ErrNoCookie {
		return "", "", http.StatusBadRequest, fmt.Errorf("invalid OIDC state")
	}
	if cookieErr == http.ErrNoCookie {
		// Upgrade fallback: fixed-name pending cookie.
		if legacy, legacyErr := r.Cookie(oidcPendingCookieName); legacyErr == nil {
			pendingName, pendingCookie = oidcPendingCookieName, legacy
		}
	}
	if pendingCookie != nil {
		storedState, redirect, verifier, ok := parseOidcPendingCookieValue(pendingCookie)
		if !ok || subtle.ConstantTimeCompare([]byte(stateParam), []byte(storedState)) != 1 {
			if !ok {
				// Unusable cookie (tampered, wrong version, or no signing key): clean it up.
				clearOidcPendingCookie(w, r, pendingName)
			}
			return "", "", http.StatusBadRequest, fmt.Errorf("invalid OIDC state")
		}
		clearOidcPendingCookie(w, r, pendingName)
		expireLegacyPerAttemptOidcCookies(w, r)
		if redirect != "" {
			if path, ok := SafeRelativeRedirectPath(redirect); ok {
				postLoginRedirect = path
			} else {
				logger.Warningf("Blocked OIDC post-login redirect cookie value: %s", redirect)
			}
		}
		return postLoginRedirect, verifier, 0, nil
	}

	stateName := attemptCookieName(oidcStateCookieName, stateParam)
	redirectName := attemptCookieName(oidcRedirectCookieName, stateParam)
	stateCookie, stateErr := r.Cookie(stateName)
	if stateErr == http.ErrNoCookie {
		// Allow an already-started sign-in to finish after upgrading.
		stateName = oidcStateCookieName
		redirectName = oidcRedirectCookieName
		stateCookie, stateErr = r.Cookie(stateName)
	}
	if stateErr != nil || subtle.ConstantTimeCompare([]byte(stateParam), []byte(stateCookie.Value)) != 1 {
		return "", "", http.StatusBadRequest, fmt.Errorf("invalid OIDC state")
	}

	redirectCookie, _ := r.Cookie(redirectName)
	http.SetCookie(w, oidcLegacyFlowCookie(r, stateName, "", -1))
	http.SetCookie(w, oidcLegacyFlowCookie(r, redirectName, "", -1))
	expireLegacyPerAttemptOidcCookies(w, r)

	if redirectCookie != nil && redirectCookie.Value != "" {
		if path, ok := SafeRelativeRedirectPath(redirectCookie.Value); ok {
			postLoginRedirect = path
		} else {
			logger.Warningf("Blocked OIDC post-login redirect cookie value: %s", redirectCookie.Value)
		}
	}
	return postLoginRedirect, "", 0, nil
}

// userInfo holds all claims dynamically, plus pre-parsed Groups.
type userInfo struct {
	Claims map[string]interface{}
	Groups []string
}

// userInfoUnmarshaller handles unmarshalling all claims dynamically,
// while optionally parsing a configurable groups claim.
type userInfoUnmarshaller struct {
	userInfo    *userInfo
	groupsClaim string
}

// UnmarshalJSON implements the json.Unmarshaler interface
func (u *userInfoUnmarshaller) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	// Extract groups if configured (supports nested claims like "resource_access.filebrowser-client.roles")
	if u.groupsClaim != "" {
		u.userInfo.Groups = extractGroupsFromOIDCClaims(raw, u.groupsClaim)
	}

	u.userInfo.Claims = raw
	return nil
}

// extractGroupsFromOIDCClaims extracts groups from OIDC claims supporting nested paths.
// Supports both direct claims (e.g., "groups") and nested claims using '.' separator (e.g., "resource_access.filebrowser-client.roles")
func extractGroupsFromOIDCClaims(claims map[string]interface{}, groupsClaimField string) []string {
	var groups []string

	if groupsClaimField == "" {
		return groups
	}

	// Try to resolve nested path first (e.g., "custom.groups")
	groupsVal := resolveOIDCNestedClaim(claims, groupsClaimField)

	if groupsVal == nil {
		// If nested path didn't work, try direct lookup
		if val, ok := claims[groupsClaimField]; ok {
			groupsVal = val
		}
	}

	if groupsVal != nil {
		groups = parseOIDCGroupsValue(groupsVal)
	}

	return groups
}

// resolveOIDCNestedClaim resolves nested OIDC claims using '.' as a separator
func resolveOIDCNestedClaim(claims map[string]interface{}, path string) interface{} {
	parts := strings.Split(path, ".")
	current := interface{}(claims)

	for _, part := range parts {
		switch v := current.(type) {
		case map[string]interface{}:
			if val, ok := v[part]; ok {
				current = val
			} else {
				return nil
			}
		default:
			return nil
		}
	}

	return current
}

// parseOIDCGroupsValue parses OIDC claim values into a string slice of groups
// Returns nil for missing/empty non-array values, []string{} for empty arrays
func parseOIDCGroupsValue(groupsVal interface{}) []string {
	var groups []string

	switch val := groupsVal.(type) {
	case map[string]interface{}:
		// Groups as map keys - return empty slice for empty map
		groups = slices.Collect(maps.Keys(val))
	case []interface{}:
		// Groups as array of interfaces - always initialize as empty slice for arrays
		groups = []string{}
		for _, g := range val {
			if groupStr, ok := g.(string); ok {
				groups = append(groups, strings.TrimSpace(groupStr))
			}
		}
	case []string:
		// Groups as array of strings - always initialize as empty slice for arrays
		groups = val
		if groups == nil {
			groups = []string{}
		}
	case string:
		// Single group as string or comma-separated groups
		// Return nil for empty strings, parsed array otherwise
		if val != "" {
			parts := strings.Split(val, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			groups = parts
		}
		// else: groups stays nil for empty string
	default:
		// Try to unmarshal as JSON array
		if jsonBytes, err := json.Marshal(val); err == nil {
			var groupsArray []string
			if err := json.Unmarshal(jsonBytes, &groupsArray); err == nil {
				// Initialize as empty slice if array was parsed
				if groupsArray == nil {
					groups = []string{}
				} else {
					groups = groupsArray
				}
			}
		}
	}

	return groups
}

// OidcRedirectURL builds the OAuth redirect_uri from trusted forwarded headers and the request host.
func OidcRedirectURL(r *http.Request) string {
	host, scheme := shareURLParams(r)
	return fmt.Sprintf("%s://%s%sapi/auth/oidc/callback", scheme, host, settings.Config.Http.BaseURL)
}

func oidcOAuth2Config(r *http.Request, oidcCfg settings.OidcConfig) *oauth2.Config {
	endpoint := oidcCfg.Provider.Endpoint()
	if oidcCfg.ClientSecret == "" {
		// Public clients authenticate via client_id in the form body rather than
		// HTTP Basic auth with an empty secret (RFC 6749 section 2.3.1).
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	return &oauth2.Config{
		ClientID:     oidcCfg.ClientID,
		ClientSecret: oidcCfg.ClientSecret,
		Endpoint:     endpoint,
		RedirectURL:  OidcRedirectURL(r),
		Scopes:       strings.Fields(oidcCfg.Scopes),
	}
}

// oidcLoginHandler initiates OIDC login.
// @Summary OIDC login
// @Description Initiates OIDC login flow.
// @Tags Auth
// @Accept json
// @Produce json
// @Success 302 {string} string "Redirect to OIDC provider"
// @Router /api/auth/oidc/login [get]
func oidcLoginHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	oidcCfg := settings.Config.Auth.Methods.OidcAuth
	if !oidcCfg.Enabled {
		return http.StatusForbidden, fmt.Errorf("oidc authentication is not enabled")
	}

	oauth2Config := oidcOAuth2Config(r, oidcCfg)

	state, err := utils.RandomHex(oidcStateBytes)
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("generate OIDC state: %w", err)
	}
	codeVerifier := oauth2.GenerateVerifier()

	postLogin := settings.Config.Http.BaseURL
	if rawRedirect := r.URL.Query().Get("redirect"); rawRedirect != "" {
		if path, ok := SafeRelativeRedirectPath(rawRedirect); ok {
			postLogin = path
		} else {
			logger.Warningf("Blocked OIDC post-login redirect: %s", rawRedirect)
		}
	}

	setOidcPendingLogin(w, r, state, postLogin, codeVerifier)

	authURL := oauth2Config.AuthCodeURL(state, oauth2.S256ChallengeOption(codeVerifier))
	http.Redirect(w, r, authURL, http.StatusFound)
	return 0, nil
}

// oidcCallbackHandler handles OIDC callback.
// @Summary OIDC callback
// @Description Handles OIDC login callback.
// @Tags Auth
// @Accept json
// @Produce json
// @Param code query string false "OIDC code"
// @Param state query string false "OIDC state"
// @Success 200 {object} map[string]string "OIDC callback result"
// @Failure 400 {object} map[string]string "Bad request"
// @Router /api/auth/oidc/callback [get]
func oidcCallbackHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	ctx := r.Context()
	oidcCfg := settings.Config.Auth.Methods.OidcAuth
	if oidcCfg.Provider == nil || oidcCfg.Verifier == nil {
		// Ensure Provider and Verifier are initialized on application startup
		// This check is good, keep it.
		logger.Error("OIDC provider or verifier not initialized.")
		return http.StatusInternalServerError, fmt.Errorf("OIDC provider or verifier not initialized")
	}
	// If disableVerifyTLS is true, create a custom HTTP client
	// and set it in the context for the OIDC provider.
	if oidcCfg.DisableVerifyTLS {
		// Create a custom transport with InsecureSkipVerify set to true
		transport := &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		customClient := &http.Client{
			Transport: transport,
		}
		ctx = oidc.ClientContext(ctx, customClient)
	}
	code := r.URL.Query().Get("code")
	postLoginRedirect, codeVerifier, status, stateErr := validateOidcCallbackState(r, w)
	if stateErr != nil {
		return status, stateErr
	}
	// Providers report denials (RFC 6749 4.1.2.1) via error params and send no code.
	if e := r.URL.Query().Get("error"); e != "" {
		logger.Warningf("OIDC provider returned error %q: %q", e, r.URL.Query().Get("error_description"))
		return http.StatusForbidden, fmt.Errorf("identity provider returned error: %s", e)
	}
	if code == "" {
		return http.StatusBadRequest, fmt.Errorf("missing OIDC authorization code")
	}

	oauth2Config := oidcOAuth2Config(r, oidcCfg)

	// Exchange the authorization code for tokens. In-flight flows started before
	// upgrading to PKCE have no stored verifier and exchange without code_verifier.
	var exchangeOpts []oauth2.AuthCodeOption
	if codeVerifier != "" {
		exchangeOpts = append(exchangeOpts, oauth2.VerifierOption(codeVerifier))
	}
	token, err := oauth2Config.Exchange(ctx, code, exchangeOpts...)
	if err != nil {
		logger.Errorf("failed to exchange token: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("failed to exchange token: %v", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	// accessToken := token.AccessToken // Access token is needed for UserInfo, already in 'token'

	var userdata userInfo            // Declare userdata here to be populated by either source
	var idTokenClaims map[string]any // Verified ID-token claims preserved across UserInfo fallback
	claimsFromIDToken := false       // Flag to track if we successfully got claims from ID token
	loginUsername := ""              // Variable to hold the login username

	// Create custom unmarshaller for userInfo
	userInfoUnmarshaller := &userInfoUnmarshaller{
		userInfo:    &userdata,
		groupsClaim: oidcCfg.GroupsClaim,
	}

	// --- Attempt to process ID Token ---
	if ok && rawIDToken != "" {
		// Verify the ID token
		// This uses the verifier initialized with the provider's JWKS endpoint and client ID
		idToken, verify_err := oidcCfg.Verifier.Verify(ctx, rawIDToken)
		if verify_err != nil {
			// this might not be necessary for certain providers like authentik
			logger.Debugf("failed to verify ID token: %v. This might be expected, falling back to UserInfo endpoint.", verify_err)
			// Verification failed, claimsFromIDToken remains false
		} else {
			// Decode the ID token claims using custom unmarshaller
			// This is where the JWE unmarshalling error occurs if the token is encrypted
			if err := idToken.Claims(userInfoUnmarshaller); err != nil {
				logger.Warningf("failed to decode ID token claims: %v. Falling back to UserInfo endpoint.", err)
				// Claims decoding failed, claimsFromIDToken remains false
			} else {
				// Successfully verified and decoded ID token claims
				logger.Debugf("ID Token verified and claims decoded: %+v", userdata)
				if len(userdata.Claims) > 0 {
					idTokenClaims = maps.Clone(userdata.Claims)
				}

				// Decide if we rely on ID token claims or still need UserInfo
				// Even if parsing succeeded, if essential claims are missing, use UserInfo
				if _, ok := userdata.Claims[oidcCfg.UserIdentifier]; ok {
					claimsFromIDToken = true
					needsGroups := oidcCfg.AdminGroup != "" || len(oidcCfg.UserGroups) > 0 || state.ProviderNeedsGroups(access.OriginOIDC)
					if oidcShouldFetchUserInfoForGroups(needsGroups, userdata.Claims, oidcCfg.GroupsClaim) {
						logger.Debugf("OIDC: ID token missing groups claim (adminGroup/userGroups configured); fetching UserInfo")
						claimsFromIDToken = false
					}
				}
			}
		}

	} else {
		logger.Debug("No ID token found in token response or it was empty. Falling back to UserInfo endpoint.")
		// claimsFromIDToken remains false
	}

	// --- Fallback to UserInfo endpoint if ID token processing did not provide essential claims ---
	if !claimsFromIDToken {
		// Use the access token obtained from the initial exchange
		// oauth2Config.TokenSource creates a token source that uses the provided token.
		userInfoResp, err := oidcCfg.Provider.UserInfo(ctx, oauth2Config.TokenSource(ctx, token))
		if err != nil {
			logger.Errorf("failed to fetch user info from endpoint: %v", err)
			return http.StatusInternalServerError, fmt.Errorf("failed to fetch user info from endpoint: %v", err)
		}
		// Decode the UserInfo response using custom unmarshaller
		// The UserInfo endpoint is expected to return standard JSON
		if err := userInfoResp.Claims(userInfoUnmarshaller); err != nil {
			logger.Errorf("failed to decode user info from endpoint: %v", err)
			return http.StatusInternalServerError, fmt.Errorf("failed to decode user info from endpoint: %v", err)
		}
		if len(idTokenClaims) > 0 {
			mergeMissingOidcClaims(&userdata, idTokenClaims)
		}
	}

	// --- Determine login username dynamically ---
	if val, ok := userdata.Claims[oidcCfg.UserIdentifier]; ok {
		if v, ok := val.(string); ok {
			loginUsername = v
		}
	}
	if loginUsername == "" {
		logger.Errorf("No valid username found for identifier '%v' in claims.", oidcCfg.UserIdentifier)
		return http.StatusInternalServerError, fmt.Errorf("no valid username found for identifier '%v'", oidcCfg.UserIdentifier)
	}

	// Proceed to log the user in with the OIDC data
	// userdata struct now contains info from either verified ID token or UserInfo endpoint
	return loginWithOidcUser(w, r, loginUsername, userdata.Groups, oidcGroupsClaimPresent(userdata.Claims, oidcCfg.GroupsClaim), postLoginRedirect)
}

func oidcShouldFetchUserInfoForGroups(needsGroups bool, claims map[string]interface{}, groupsClaimField string) bool {
	return needsGroups && !oidcGroupsClaimPresent(claims, groupsClaimField)
}

func oidcGroupsClaimPresent(claims map[string]interface{}, groupsClaimField string) bool {
	if groupsClaimField == "" || claims == nil {
		return false
	}
	if v := resolveOIDCNestedClaim(claims, groupsClaimField); v != nil {
		return true
	}
	_, ok := claims[groupsClaimField]
	return ok
}

// mergeMissingOidcClaims copies claims from from into userdata when absent after UserInfo fallback.
func mergeMissingOidcClaims(userdata *userInfo, from map[string]any) {
	if userdata.Claims == nil {
		userdata.Claims = make(map[string]any)
	}
	for k, v := range from {
		if _, exists := userdata.Claims[k]; !exists {
			userdata.Claims[k] = v
		}
	}
}

// loginWithOidcUser extracts the username from the user claims (userInfo)
// based on the configured UserIdentifier and logs the user into the application.
// It creates a new user if one doesn't exist.
func loginWithOidcUser(w http.ResponseWriter, r *http.Request, username string, groups []string, groupsPresent bool, postLoginRedirect string) (int, error) {
	oidcCfg := settings.Config.Auth.Methods.OidcAuth

	// Check if user is in required groups (if userGroups is configured)
	if len(oidcCfg.UserGroups) > 0 {
		userInAllowedGroup := false
		for _, allowedGroup := range oidcCfg.UserGroups {
			if slices.Contains(groups, allowedGroup) {
				userInAllowedGroup = true
				break
			}
		}
		if !userInAllowedGroup {
			logger.Warningf("User %s is not in any of the required groups %v. Access denied.", username, oidcCfg.UserGroups)
			return http.StatusForbidden, fmt.Errorf("user %s is not authorized to access this application (not in required groups)", username)
		}
		logger.Debugf("User %s is in required group, allowing access.", username)
	}

	isAdmin := isAdminFromGroups(oidcCfg.AdminGroup, groups)
	if isAdmin {
		logger.Debugf("User %s is in admin group %s, granting admin privileges.", username, oidcCfg.AdminGroup)
	}

	logger.Debugf("Successfully authenticated OIDC username: %s isAdmin: %v", username, isAdmin)

	if !groupsPresent {
		isAdmin = false
	}
	user, err := getOrCreateAuthenticatedUser(username, users.LoginMethodOidc, isAdmin, groups, groupsPresent)
	if err != nil {
		if status, mapped := loginMethodHTTPStatus(err); status != 0 {
			return status, mapped
		}
		return http.StatusUnauthorized, err
	}

	expires := time.Hour * time.Duration(settings.Config.Auth.TokenExpirationHours)
	tokenString, err2 := mintAndRegisterSessionToken(user)
	if err2 != nil {
		// Handle potential errors during token generation
		if strings.Contains(err2.Error(), "key already exists with same name") {
			return http.StatusConflict, fmt.Errorf("token name conflict: %v", err2)
		}
		return http.StatusInternalServerError, fmt.Errorf("failed to generate authentication token for user %s: %v", username, err)
	}

	// Add 30 minutes buffer so expired token doesn't get automatically deleted by the browser
	// This allows backend to identify expired sessions and provide better user feedback
	expiresTime := time.Now().Add(expires).Add(time.Minute * 30)

	// Set the authentication token as an HTTP cookie (Lax for OIDC redirect return).
	http.SetCookie(w, sessionCookie(r, tokenString, expiresTime, 0, http.SameSiteLaxMode))

	// Set the authenticated user in the request context or response writer
	// This allows subsequent handlers to access the current user.
	SetUserInResponseWriter(w, user)

	activity.RecordLogin(r, user)

	fbRedirect := postLoginRedirect
	if fbRedirect == "" {
		fbRedirect = settings.Config.Http.BaseURL
	}
	if path, ok := SafeRelativeRedirectPath(fbRedirect); ok {
		fbRedirect = path
	} else if fbRedirect != settings.Config.Http.BaseURL {
		logger.Warningf("Blocked OIDC post-login redirect: %s", fbRedirect)
		fbRedirect = settings.Config.Http.BaseURL
	}

	http.Redirect(w, r, fbRedirect, http.StatusFound)

	// Return 0 to indicate that the response has been handled by the redirect
	return 0, nil
}
