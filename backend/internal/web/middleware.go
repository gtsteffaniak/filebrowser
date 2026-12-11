package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/auth"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/toolaccess"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

type requestContext = Context

// requestTimeoutError is returned by withTimeout when the handler exceeds its budget.
type requestTimeoutError struct {
	timeout time.Duration
}

func newRequestTimeoutError(timeout time.Duration) error {
	return &requestTimeoutError{timeout: timeout}
}

func (e *requestTimeoutError) Error() string {
	return fmt.Sprintf("request timed out after %s", e.timeout)
}

var FileInfoFasterFunc = func(opts utils.FileOptions, user *users.User) (*iteminfo.ExtendedFileInfo, error) {
	if runtimeDeps.Files != nil {
		return runtimeDeps.Files.FileInfoFaster(opts, user)
	}
	return files.FileInfoFaster(opts, user)
}

type handleFunc = HandleFunc

// uploadShareReadNotFound is the answer for read routes on an upload share. It uses the status and
// message withHashFileHelper gives a path that does not exist, so a client cannot tell the two apart.
func uploadShareReadNotFound() (int, error) {
	return http.StatusNotFound, errors.ErrShareNotFound
}

// Middleware to handle file requests by hash and pass it to the handler
func withHashFileHelper(fn handleFunc) handleFunc {
	return withOrWithoutUserHelper(func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		hash := r.URL.Query().Get("hash")
		inputPath := r.URL.Query().Get("path")
		path, err := utils.SanitizePath(inputPath)
		if err != nil && inputPath != "" {
			return http.StatusBadRequest, err
		}

		link, err := state.GetShare(hash)
		if err != nil {
			data.Share = share.Share{}
			return http.StatusNotFound, state.PublicShareLookupErr(err)
		}
		// Defensive check: data.User should be set by withOrWithoutUserHelper
		if data.User == nil {
			return http.StatusInternalServerError, fmt.Errorf("internal error: user context not set")
		}
		if link.DisableAnonymous && data.User.Username == "anonymous" {
			return http.StatusForbidden, fmt.Errorf("share is not available to anonymous users")
		}
		// Block anonymous users from download routes when per-user download limits are enabled.
		// View/stream routes still need view grants so anonymous visitors can play media inline.
		if link.PerUserDownloadLimit && data.User.Username == "anonymous" && shareRequestAllowsDownload(r) {
			return http.StatusForbidden, fmt.Errorf("anonymous downloads are not allowed with per-user limits")
		}
		if len(link.AllowedUsernames) > 0 {
			if !slices.Contains(link.AllowedUsernames, data.User.Username) {
				return http.StatusForbidden, fmt.Errorf("share is not available to this user")
			}
		}
		data.Share = link
		// Authenticate the share request if needed
		var status int
		if link.Hash != "" {
			status, err = AuthenticateShareRequest(w, r, link)
			if err != nil || status != http.StatusOK {
				return status, fmt.Errorf("could not authenticate share request")
			}
		}
		source, ok := settings.Config.Server.SourceMap[link.SourcePath]
		if !ok {
			return http.StatusNotFound, fmt.Errorf("source not found")
		}
		if source.Config.Private {
			return http.StatusForbidden, fmt.Errorf("the target source is private")
		}
		userValue, err := state.UserForShareOwner(link)
		if err != nil {
			logger.Errorf("share owner lookup failed for public share hash=%s: %v", hash, err)
			return http.StatusNotFound, errors.ErrShareNotFound
		}
		data.ShareUser = &userValue
		// Re-check IsDisabled after owner resolution to catch TOCTOU scope/permission changes since GetShare.
		if data.Share.IsDisabled() {
			return http.StatusNotFound, state.PublicShareLookupErr(errors.ErrShareDisabled)
		}
		// Validate the owner snapshot used for path resolution (IsDisabled resolves the owner again).
		if !share.OwnerAllowsPublicShareAccess(&userValue, &data.Share, source.Name) {
			return http.StatusNotFound, state.PublicShareLookupErr(errors.ErrShareDisabled)
		}
		share.ClampShareInPlace(&userValue, &data.Share, source.Name)
		// Get file information with options (after clamp so permission flags are current).
		getContent := r.URL.Query().Get("content") == "true"
		getMetadata := r.URL.Query().Get("metadata") == "true"
		reachedDownloadsLimit := data.Share.Downloads >= data.Share.DownloadsLimit && data.Share.DownloadsLimit > 0
		if data.Share.DisableFileViewer || reachedDownloadsLimit {
			getContent = false
		}
		// get user scope path from share
		userScope, err := data.ShareUser.GetScopeForSourceName(source.Name)
		if err != nil {
			return http.StatusForbidden, err
		}
		// so trim user scope from link.Path
		pathWithoutUserScope := utils.JoinPathAsUnix("/", strings.TrimPrefix(data.Share.Path, userScope), path)
		if !strings.HasSuffix(pathWithoutUserScope, "/") {
			pathWithoutUserScope = pathWithoutUserScope + "/"
		}
		data.IndexPath = pathWithoutUserScope
		// Upload shares never show what is inside them. Answer these read routes here, after the
		// share password check and before the path lookup, so no lookup error (access rules,
		// symlinks, permissions, index errors) can tell an existing path from a missing one, and
		// content is never read.
		if data.Share.ShareType == "upload" && (isUploadShareReadRoute(r) || isUploadShareOfficeRoute(r)) {
			return uploadShareReadNotFound()
		}
		// Skip FileInfoFaster prefetch for performance; handlers must apply equivalent
		// checks (access rules + GetRealPathScoped with d.Share.Path where bytes are read).
		// TODO: align all skipped public-share routes on one bound (Share.Path) or stop
		// skipping FileInfoFaster here for media/metadata/items.
		if (data.Share.ShareType == "upload" && isUploadShareNoLookupRoute(r, &data.Share)) ||
			(r.Method == "POST" && strings.Contains(r.URL.Path, "/resources")) ||
			(r.Method == "POST" && strings.Contains(r.URL.Path, "/resources/view-token")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/resources/items")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/media/metadata")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/media/subtitles")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/resources/download")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/resources/view")) ||
			(r.Method == "GET" && strings.Contains(r.URL.Path, "/media/stream")) {
			return fn(w, r, data)
		}
		file, err := FileInfoFasterFunc(utils.FileOptions{
			Path:                     pathWithoutUserScope,
			Source:                   source.Name,
			Expand:                   true,
			Content:                  getContent,
			Metadata:                 getMetadata,
			AlbumArt:   strings.Contains(r.URL.Path, "/preview"),
			ShowHidden: data.Share.ShowHidden,
			HideFileExt:              data.Share.HideFileExt,
			FollowSymlinks:           true,
			ShowPinnedItems:          true,
			ShareHash:                hash,
		}, data.ShareUser)
		if err != nil {
			logger.Errorf("error fetching file info for share. hash=%v path=%v error=%v", hash, path, err)
			return ErrToStatus(err), errors.ErrShareNotFound
		}
		file.Source = data.Share.Hash
		file.Hash = data.Share.Hash
		if !data.Share.EnableOnlyOffice || data.Share.DisableFileViewer || reachedDownloadsLimit {
			file.OnlyOfficeId = ""
		}
		if file.Type != "directory" {
			AttachViewToken(data, source.Name, file)
		} else {
			AttachViewTokensForDirectory(data, source.Name, file)
		}
		file.Path = utils.AddTrailingSlashIfNotExists(path)
		// Set the file info in the `data` object
		data.FileInfo = *file
		// Call the next handler with the data
		return fn(w, r, data)
	})
}

// isUploadShareReadRoute reports whether the request is a public share read route that must
// answer 404 for upload shares: listing, items listing, preview, text preview, raw download and lyrics.
func isUploadShareReadRoute(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	p := strings.TrimSuffix(r.URL.Path, "/")
	for _, route := range []string{"/resources", "/resources/items", "/resources/preview", "/resources/preview/text", "/raw", "/media/lyrics"} {
		if strings.HasSuffix(p, route) {
			return true
		}
	}
	return false
}

// isUploadShareOfficeRoute reports whether the request is an OnlyOffice route. An upload share never
// opens documents, so these answer 404 for any method before a path lookup.
func isUploadShareOfficeRoute(r *http.Request) bool {
	p := strings.TrimSuffix(r.URL.Path, "/")
	return strings.HasSuffix(p, "/office/config") || strings.HasSuffix(p, "/office/callback")
}

// isUploadShareNoLookupRoute reports whether the request needs no path lookup: PUT or PATCH without
// the modify right, DELETE without the delete right (the handler refuses first), or the share image.
// A route the share may use keeps the lookup, because its handler acts on the path.
func isUploadShareNoLookupRoute(r *http.Request, s *share.Share) bool {
	p := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		return strings.HasSuffix(p, "/resources") && !s.AllowModify
	case http.MethodDelete:
		return (strings.HasSuffix(p, "/resources") || strings.HasSuffix(p, "/resources/bulk")) && !s.AllowDelete
	case http.MethodGet:
		return strings.HasSuffix(p, "/share/image")
	}
	return false
}

// Middleware to ensure the user is an admin
func withAdminHelper(fn handleFunc) handleFunc {
	return withUserHelper(func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		// Ensure the user has admin permissions
		if !data.User.Permissions.Admin {
			return http.StatusForbidden, nil
		}
		return fn(w, r, data)
	})
}

// withSearchToolAccess requires advancedSearch, or sizeViewer when largest=true.
func withSearchToolAccess(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		doc := state.EffectiveToolAccessDefaults()
		toolID := users.ToolAdvancedSearch
		if r.URL.Query().Get("largest") == "true" {
			toolID = users.ToolSizeViewer
		}
		if !toolaccess.HasToolAccess(data.User, toolID, doc) {
			return http.StatusForbidden, nil
		}
		return fn(w, r, data)
	}
}

// withToolAccess requires the user to have access to at least one of the given tools.
func withToolAccess(toolIDs ...users.ToolID) func(handleFunc) handleFunc {
	return func(fn handleFunc) handleFunc {
		return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
			doc := state.EffectiveToolAccessDefaults()
			if !toolaccess.HasAnyToolAccess(data.User, toolIDs, doc) {
				return http.StatusForbidden, nil
			}
			return fn(w, r, data)
		}
	}
}

// extractUserFromExpiredToken attempts to extract user information from an expired token
// This is used by withOrWithoutUserHelper to get user context even when tokens are expired
func extractUserFromExpiredToken(r *http.Request, data *requestContext) *users.User {
	if settings.Config.Auth.Methods.NoAuth {
		userValue, err := state.ResolveNoAuthUser()
		if err != nil {
			logger.Errorf("no auth: %v", err)
			return nil
		}
		return &userValue
	}

	keyFunc := auth.JWTSigningKeyFunc()

	tokenString, err := ExtractToken(r)
	if err != nil {
		return nil
	}

	data.Token = tokenString
	var tk users.AuthToken
	// Validate signature without enforcing exp/iat so expired session JWTs can still yield
	// user context on public-share routes; revocation is checked explicitly below.
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	token, err := parser.ParseWithClaims(tokenString, &tk, keyFunc)
	if err != nil {
		return nil
	}

	if !token.Valid {
		return nil
	}

	if tk.NotBefore != nil && !tk.VerifyNotBefore(time.Now(), false) {
		return nil
	}

	if state.IsTokenRevoked(tokenString) {
		return nil
	}

	// An expired token may only identify a user for a bounded window past its
	// expiry; older tokens resolve nothing even if their hash is still known.
	if tk.RegisteredClaims.ExpiresAt == nil ||
		time.Since(tk.RegisteredClaims.ExpiresAt.Time) >= state.BearerTokenGrace {
		return nil
	}

	user, err := resolveBearerTokenUser(tokenString)
	if err != nil {
		logger.Errorf("Failed to get user from token: %v", err)
		return nil
	}

	if user.Username == "" {
		return nil
	}

	return user
}

// resolveBearerTokenUser maps a validated bearer JWT to its owner via the
// hashed_tokens registry. Session tokens get full owner permissions; named API
// tokens must have stored metadata, otherwise the request is rejected rather
// than granted the owner's uncapped permissions.
func resolveBearerTokenUser(rawToken string) (*users.User, error) {
	ownerID, isSession, ok := state.HashedTokenOwner(rawToken)
	if !ok {
		logger.Debugf("auth rejected: no hashed token mapping (hash=%s)", utils.HashSHA256(rawToken)[:8])
		return nil, fmt.Errorf("token is invalid or revoked")
	}
	userValue, err := state.GetUserByID(ownerID)
	if err != nil {
		logger.Debugf("auth rejected: token owner %d not found (hash=%s)", ownerID, utils.HashSHA256(rawToken)[:8])
		return nil, err
	}
	if isSession {
		return &userValue, nil
	}
	tokenName, ok := state.TokenNameForRawToken(&userValue, rawToken)
	if !ok {
		logger.Debugf("auth rejected: token has no permission metadata for user %s (hash=%s)", userValue.Username, utils.HashSHA256(rawToken)[:8])
		return nil, fmt.Errorf("token has no permission metadata")
	}
	applyNamedApiTokenGlobalCaps(&userValue, tokenName)
	return &userValue, nil
}

// withOrWithoutUserHelper is a middleware that tries to authenticate a user.
// If authentication is successful, the user is added to the request context.
// If authentication fails, the request continues without a user.
func withOrWithoutUserHelper(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		var snap share.Share
		var haveSnap bool
		var isShareRequest bool
		var shareHash string

		hash := r.URL.Query().Get("hash")
		if hash != "" {
			isShareRequest = true
			shareHash = hash
			if l, err := state.GetShare(hash); err == nil {
				snap = l
				haveSnap = true
			}
		} else {
			prefix := settings.Config.Http.BaseURL + "public/share/"
			reconstructed := settings.Config.Http.BaseURL + "public" + r.URL.Path
			if strings.HasPrefix(reconstructed, prefix) {
				remaining := strings.TrimPrefix(reconstructed, prefix)
				if remaining != "" {
					if idx := strings.IndexByte(remaining, '/'); idx >= 0 {
						remaining = remaining[:idx]
					}
					if remaining != "" {
						isShareRequest = true
						shareHash = remaining
						if l, err := state.GetShare(remaining); err == nil {
							snap = l
							haveSnap = true
						} else {
							logger.Debugf("error getting share by hash: %v", err)
						}
					}
				}
			}
		}

		if isShareRequest {
			if haveSnap {
				data.Share = snap
				data.ShareValid = true
			} else {
				data.Share = share.Share{ShareColumns: share.ShareColumns{Hash: shareHash}}
				data.ShareValid = false
			}
		}

		// Try to authenticate user first
		status, err := withUserHelper(nil)(w, r, data)
		if err == nil && status < 400 {
			if data.ShareValid && data.Share.Hash != "" {
				if data.User != nil {
					data.User.CustomTheme = data.Share.ShareTheme
				}
			}
			return fn(w, r, data)
		}

		// Authentication failed, but try to extract user info from expired tokens
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			// Try to extract user info from potentially expired token
			userFromExpiredToken := extractUserFromExpiredToken(r, data)
			if userFromExpiredToken != nil {
				data.User = userFromExpiredToken
				if data.ShareValid && data.Share.Hash != "" {
					data.User.CustomTheme = data.Share.ShareTheme
				}
				SetUserInResponseWriter(w, data.User)
				return fn(w, r, data)
			}

			// No valid token or user found, fall back to anonymous
			data.User = &users.User{
				FrontendUser: users.FrontendUser{Username: "anonymous"},
			}
			state.ApplyUserDefaults(data.User)
			// Clear any user data that might have been partially set
			data.Token = ""
			if data.ShareValid && data.Share.Hash != "" {
				data.User.CustomTheme = data.Share.ShareTheme
			}
			// Call the handler function without user context
			return fn(w, r, data)
		}
		return status, fmt.Errorf("could not authenticate request")
	}
}

func withoutUserHelper(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		// This middleware is used when no user authentication is required
		// Call the actual handler function with the updated context
		return fn(w, r, data)
	}
}

// LoginHelper authenticates login/signup requests. When disableOtp is false, users with TOTPSecret must supply X-Secret.
func LoginHelper(disableOtp bool, fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
		if settings.Config.Auth.Methods.ProxyAuth.Enabled {
			proxyUser := r.Header.Get(settings.Config.Auth.Methods.ProxyAuth.Header)
			if proxyUser != "" {
				return getProxyUser(w, r, d, fn, proxyUser)
			}
		}
		// Check if request has a valid admin token first
		if tokenStr, err := ExtractToken(r); err == nil && tokenStr != "" {
			keyFunc := auth.JWTSigningKeyFunc()
			var tk users.AuthToken
			if token, err := jwt.ParseWithClaims(tokenStr, &tk, keyFunc); err == nil && token.Valid {
				if !state.IsTokenRevoked(tokenStr) {
					userValue, err := resolveBearerTokenUser(tokenStr)
					if err == nil && userValue.Permissions.Admin {
						d.User = userValue
						return fn(w, r, d)
					}
				}
			}
		}

		// Try LDAP first if enabled; on success set d.User and continue to handler
		if settings.Config.Auth.Methods.LdapAuth.Enabled {
			// No valid admin token - proceed with username/password authentication
			username := r.URL.Query().Get("username")
			password := r.Header.Get("X-Password")
			// URL-decode password to support special characters in headers
			password, err := url.QueryUnescape(password)
			if err != nil {
				return 401, fmt.Errorf("invalid password encoding")
			}
			logger.Debug("ldap auth, calling AuthenticateLDAPUser")
			ldapUser, err := AuthenticateLDAPUser(username, password)
			if err == nil {
				logger.Debugf("ldap auth successful, calling handler")
				d.User = ldapUser
				return fn(w, r, d)
			}
			logger.Debug("ldap auth failed, calling password auth", err)
		}
		if settings.Config.Auth.Methods.PasswordAuth.Enabled {
			user, err := auth.AuthenticatePassword(r, disableOtp, false)
			if err != nil {
				logger.Debug("password auth failed, calling handler:", err)
				if err == errors.ErrNoTotpProvided {
					return 403, err
				}
				if err == errors.ErrPasswordChangeRequired {
					return 403, err
				}
				if status, mapped := loginMethodHTTPStatus(err); status != 0 {
					return status, mapped
				}
				return 401, errors.ErrUnauthorized
			}
			d.User = user
			return fn(w, r, d)
		}
		return withUserHelper(fn)(w, r, d)
	}
}

// Middleware to retrieve and authenticate user
func withUserHelper(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		if settings.Config.Auth.Methods.NoAuth {
			userValue, err := state.ResolveNoAuthUser()
			if err == nil {
				data.User = &userValue
			}
			if err != nil {
				logger.Errorf("no auth: %v", err)
				return http.StatusInternalServerError, err
			}
			if fn == nil {
				return http.StatusOK, nil
			}
			return fn(w, r, data)
		}

		// Check for JWT external auth first (header or query param)
		if settings.Config.Auth.Methods.JwtAuth.Enabled {
			jwtToken := r.Header.Get(settings.Config.Auth.Methods.JwtAuth.Header)
			if jwtToken == "" {
				// Check query parameter (hardcoded to "jwt")
				jwtToken = r.URL.Query().Get("jwt")
			}

			if jwtToken != "" {
				return getJwtUser(w, r, data, fn, jwtToken)
			}
		}

		proxyUser := r.Header.Get(settings.Config.Auth.Methods.ProxyAuth.Header)
		isProxyUser := settings.Config.Auth.Methods.ProxyAuth.Enabled && proxyUser != ""
		keyFunc := auth.JWTSigningKeyFunc()
		if data.Token == "" {
			var err error
			data.Token, err = ExtractToken(r)
			if err != nil && !isProxyUser {
				return http.StatusUnauthorized, err
			}
		}

		var tk users.AuthToken
		token, err := jwt.ParseWithClaims(data.Token, &tk, keyFunc)
		if err != nil {
			if isProxyUser {
				return getProxyUser(w, r, data, fn, proxyUser)
			}
			// JWT library automatically validates expiration - if expired, it returns an error
			return http.StatusUnauthorized, fmt.Errorf("invalid token: %v", err)
		}
		if !token.Valid {
			return http.StatusUnauthorized, fmt.Errorf("invalid token")
		}
		if state.IsTokenRevoked(data.Token) {
			return http.StatusUnauthorized, fmt.Errorf("token is expired or revoked")
		}
		// ExpiresAt should always be set in valid tokens created by our system
		// JWT library populates RegisteredClaims.ExpiresAt
		if tk.RegisteredClaims.ExpiresAt == nil {
			return http.StatusUnauthorized, fmt.Errorf("token is invalid or revoked")
		}
		userValue, err := resolveBearerTokenUser(data.Token)
		if err != nil {
			logger.Errorf("Failed to get user from token: %v", err)
			return http.StatusUnauthorized, fmt.Errorf("token is invalid or revoked")
		}
		data.User = userValue

		// Plant the session cookie only when the request didn't already carry
		// one. Some clients like gvfs rely on it for concurrent uploads, but a
		// request that presented a stale cookie must not re-emit it or it could
		// revert the jar to a token retired by a concurrent renew.
		if tk.RegisteredClaims.ExpiresAt != nil {
			if c, err := r.Cookie(sessionCookieName); err != nil || c.Value == "" || c.Value != data.Token {
				SetSessionCookie(w, r, data.Token, tk.RegisteredClaims.ExpiresAt.Time)
			}
		}
		SetUserInResponseWriter(w, data.User)
		if data.User.Username == "" {
			return http.StatusForbidden, errors.ErrUnauthorized
		}
		// Call the handler function, passing in the context (or return OK if no handler)
		if fn == nil {
			return http.StatusOK, nil
		}
		return fn(w, r, data)
	}
}

func getJwtUser(w http.ResponseWriter, r *http.Request, data *requestContext, fn handleFunc, jwtToken string) (int, error) {
	// Verify the external JWT token
	username, claims, err := auth.VerifyExternalJWT(
		jwtToken,
		settings.Config.Auth.Methods.JwtAuth.Secret,
		settings.Config.Auth.Methods.JwtAuth.Algorithm,
		settings.Config.Auth.Methods.JwtAuth.UserIdentifier,
	)
	if err != nil {
		logger.Debugf("JWT verification failed: %v", err)
		return http.StatusForbidden, fmt.Errorf("JWT authentication failed: %w", err)
	}

	// Setup user based on JWT claims
	user, err := SetupJwtUser(r, data, username, claims)
	if err != nil {
		if status, mapped := loginMethodHTTPStatus(err); status != 0 {
			return status, mapped
		}
		return http.StatusForbidden, err
	}
	data.User = user
	SetUserInResponseWriter(w, data.User)
	if data.User.Username == "" {
		return http.StatusForbidden, errors.ErrUnauthorized
	}

	// Generate a FileBrowser session token for JWT users if they don't have one.
	// A valid session token already carried by the request (e.g. the session
	// cookie set on a previous JwtAuth request) is reused so every request does
	// not register a new session hash.
	if data.Token == "" {
		if existing, expiresAt := reusableSessionToken(r, user); existing != "" {
			data.Token = existing
			SetSessionCookie(w, r, existing, expiresAt)
		}
	}
	if data.Token == "" {
		tokenString, err := mintAndRegisterSessionToken(user)
		if err != nil {
			logger.Errorf("Failed to generate token for JWT user %s: %v", username, err)
			return http.StatusInternalServerError, fmt.Errorf("failed to generate token")
		}
		data.Token = tokenString
		expires := time.Hour * time.Duration(settings.Config.Auth.TokenExpirationHours)
		SetSessionCookie(w, r, tokenString, time.Now().Add(expires).Add(time.Minute*30))
	}

	// Call the handler function, passing in the context (or return OK if no handler)
	if fn == nil {
		return http.StatusOK, nil
	}
	return fn(w, r, data)
}

// reusableSessionToken returns the request's FileBrowser session token when it
// is valid, unexpired, and owned by the user — preferred over ExtractToken,
// which would select a non-session JwtAuth bearer instead.
func reusableSessionToken(r *http.Request, user *users.User) (string, time.Time) {
	var existing string
	var err error
	if cookie, cookieErr := r.Cookie("filebrowser_quantum_jwt"); cookieErr == nil && cookie.Value != "" {
		existing = cookie.Value
	} else {
		existing, err = ExtractToken(r)
	}
	if err != nil || existing == "" {
		return "", time.Time{}
	}
	var tk users.AuthToken
	token, err := jwt.ParseWithClaims(existing, &tk, auth.JWTSigningKeyFunc())
	if err != nil || !token.Valid || tk.RegisteredClaims.ExpiresAt == nil {
		return "", time.Time{}
	}
	if state.IsTokenRevoked(existing) {
		return "", time.Time{}
	}
	ownerID, isSession, ok := state.HashedTokenOwner(existing)
	if !ok || !isSession || ownerID != user.ID {
		return "", time.Time{}
	}
	return existing, tk.RegisteredClaims.ExpiresAt.Time
}

func getProxyUser(w http.ResponseWriter, r *http.Request, data *requestContext, fn handleFunc, proxyUser string) (int, error) {
	// proxy user logic
	user, err := SetupProxyUser(r, data, proxyUser)
	if err != nil {
		if status, mapped := loginMethodHTTPStatus(err); status != 0 {
			return status, mapped
		}
		return http.StatusForbidden, err
	}
	data.User = user
	SetUserInResponseWriter(w, data.User)
	if data.User.Username == "" {
		return http.StatusForbidden, errors.ErrUnauthorized
	}
	// Generate a token for proxy users if they don't have one
	if data.Token == "" {
		tokenString, err := mintAndRegisterSessionToken(user)
		if err != nil {
			logger.Errorf("Failed to generate token for proxy user %s: %v", proxyUser, err)
			return http.StatusInternalServerError, fmt.Errorf("failed to generate token")
		}
		data.Token = tokenString
		expires := time.Hour * time.Duration(settings.Config.Auth.TokenExpirationHours)
		SetSessionCookie(w, r, tokenString, time.Now().Add(expires).Add(time.Minute*30))
	}
	// Call the handler function, passing in the context (or return OK if no handler)
	if fn == nil {
		return http.StatusOK, nil
	}
	return fn(w, r, data)
}

// Middleware to ensure the user is either the requested user or an admin
func withSelfOrAdminHelper(fn handleFunc) handleFunc {
	return withUserHelper(func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		// Check if the current user is the same as the requested user or if they are an admin
		if !data.User.Permissions.Admin {
			return http.StatusForbidden, nil
		}
		// Call the actual handler function with the updated context
		return fn(w, r, data)
	})
}

func wrapHandler(fn handleFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data := &requestContext{
			Ctx: r.Context(),
		}

		// Call the actual handler function and get status code and error
		status, err := fn(w, r, data)
		// Handle the error case if there is one
		if err != nil {
			// Create an error response in JSON format
			response := &HttpResponse{
				Status:  status, // Use the status code from the middleware
				Message: err.Error(),
			}

			// Set the content type to JSON and status code
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)

			// Marshal the error response to JSON
			errorBytes, marshalErr := json.Marshal(response)
			if marshalErr != nil {
				logger.Errorf("Error marshalling error response: %v", marshalErr)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}

			// Write the JSON error response. A client that navigated away, seeked,
			// or closed the tab aborts the connection mid-write; that surfaces here
			// as a socket reset and is expected, so it is not logged.
			if _, writeErr := w.Write(errorBytes); writeErr != nil && !isClientDisconnect(r, writeErr) {
				logger.Debugf("Error writing error response: %v", writeErr)
			}
			return
		}

		// No error, proceed to write status if non-zero
		if status != 0 {
			w.WriteHeader(status)
		}
	}
}

// wrapHandlerBasicAuth wraps a handler and automatically sets WWW-Authenticate header
// for 401 Unauthorized responses, triggering Basic Auth challenge
func wrapHandlerBasicAuth(fn handleFunc) http.HandlerFunc {
	// Wrap the handler to set WWW-Authenticate header for 401 responses
	wrappedFn := func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		status, err := fn(w, r, data)
		// Set WWW-Authenticate header before returning 401
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="WebDAV"`)
		}
		return status, err
	}
	return wrapHandler(wrappedFn)
}

func withPermShareHelper(fn handleFunc) handleFunc {
	return withUserHelper(func(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
		if !d.User.Permissions.Share {
			return http.StatusForbidden, nil
		}
		return fn(w, r, d)
	})
}

func withBasicAuthHelper(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		_, password, ok := r.BasicAuth()
		if !ok || password == "" {
			// Return 401 - wrapHandlerBasicAuth will set WWW-Authenticate header
			return http.StatusUnauthorized, fmt.Errorf("basic authentication required")
		}
		data.Token = password
		return withUserHelper(fn)(w, r, data)
	}
}

// withBasicAuth returns an http.HandlerFunc for use with router.Handle.
// It extracts Basic Auth credentials and uses the password as a JWT token to authenticate the user.
func withBasicAuth(fn handleFunc) http.HandlerFunc {
	return wrapHandlerBasicAuth(withBasicAuthHelper(fn))
}

func withPermShare(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withPermShareHelper(fn))
}

func withHashFile(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withHashFileHelper(fn))
}

func withAdmin(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withAdminHelper(fn))
}

func withUser(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withUserHelper(fn))
}

func withOrWithoutUser(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withOrWithoutUserHelper(fn))
}

func withoutUser(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withoutUserHelper(fn))
}

func loginHelper(fn handleFunc) handleFunc {
	return LoginHelper(false, fn)
}

func withSelfOrAdmin(fn handleFunc) http.HandlerFunc {
	return wrapHandler(withSelfOrAdminHelper(fn))
}

// withTimeoutHelper adds a configurable timeout context to any operation.
func withTimeoutHelper(timeout time.Duration, fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, data *requestContext) (int, error) {
		// Create a context with the specified timeout
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		// Log timeout warning at 80% of timeout duration
		warningTime := time.Duration(float64(timeout) * 0.8)
		method, path := r.Method, r.URL.Path
		go func() {
			select {
			case <-time.After(warningTime):
				if ctx.Err() == nil {
					logger.Api(http.StatusRequestTimeout, fmt.Sprintf("Request approaching timeout (%.1fs/%.0fs): %s %s", warningTime.Seconds(), timeout.Seconds(), method, path))
				}
			case <-ctx.Done():
				// Context finished before warning time
				return
			}
		}()

		// Replace the request context with the timeout context
		r = r.WithContext(ctx)
		data.Ctx = ctx
		// Call the handler and check for timeout
		status, err := fn(w, r, data)

		if ctx.Err() == context.DeadlineExceeded {
			return http.StatusRequestTimeout, newRequestTimeoutError(timeout)
		}

		return status, err
	}
}

func withTimeout(timeout time.Duration, fn handleFunc) http.HandlerFunc {
	return wrapHandler(withTimeoutHelper(timeout, fn))
}

// headAllowedRouteSuffixes are the only routes whose handlers intentionally
// implement HEAD: the archive download probe (frontend checks MaxArchiveSize
// before spooling) and the media stream header branch. stdlib ServeMux answers
// HEAD on every "GET ..." pattern, so without this guard a HEAD on any other
// GET route reaches a handler that never opted into HEAD semantics — for
// public shares that leaked an existence oracle (GHSA-fxmc-p684-h63x, M4).
// WebDAV is method-less mount pattern and is intentionally not matched here:
// its HEAD handling stays with webDAVMethodPermission downstream.
var headAllowedRouteSuffixes = []string{"/resources/download", "/media/stream"}

func isHEADAllowedRoute(path string) bool {
	p := strings.TrimSuffix(path, "/")
	// WebDAV mounts (method-less patterns, see configureHTTPRouter) are
	// served by the WebDAV permission layer, which handles HEAD itself; the
	// guard must not 405 them. Match the dav segment under the configured
	// base URL so non-root deployments exempt the right prefix.
	rel := strings.TrimPrefix(p, settings.Config.Http.BaseURL)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "dav" || strings.HasPrefix(rel, "dav/") {
		return true
	}
	for _, suffix := range headAllowedRouteSuffixes {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}
	return false
}

// headGuardMiddleware rejects HEAD on every route except the allow-listed
// ones above. It installs outermost (before LoggingMiddleware) so no handler,
// share gate, or mux pattern can be reached by an implicit HEAD.
func headGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && !isHEADAllowedRoute(r.URL.Path) {
			w.Header().Set("Allow", "GET")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func muxWithMiddleware(mux *http.ServeMux) *http.ServeMux {
	wrappedMux := http.NewServeMux()
	wrappedMux.Handle("/", headGuardMiddleware(LoggingMiddleware(mux)))
	return wrappedMux
}
func LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// DEFER RECOVERY FUNCTION
		defer func() {
			if rcv := recover(); rcv != nil {
				// ErrAbortHandler is the sentinel net/http panics with to abort a
				// response whose client disconnected (e.g. ReverseProxy mid-copy).
				// Re-panic so the server suppresses it instead of logging a crash.
				if rcv == http.ErrAbortHandler {
					panic(rcv)
				}
				method := r.Method
				url := r.URL.Path
				if r.URL.RawQuery != "" {
					url += "?" + redactAccessToken(r.URL.RawQuery)
				}
				username := "unknown" // Default username

				// Attempt to get username from ResponseWriterWrapper if it's set
				if ww, ok := w.(*ResponseWriterWrapper); ok && ww.User != "" {
					username = ww.User
				}
				// Get Go-level stack trace
				buf := make([]byte, 16384)     // Increased buffer size for potentially long CGo traces
				n := runtime.Stack(buf, false) // false for current goroutine only
				stackTrace := string(buf[:n])

				logger.Errorf("PANIC RECOVERED: %v\nUser: %s\nMethod: %s\nURL: %s\nRemoteAddr: %s\nGo Stack Trace:\n%s",
					rcv, username, method, url, GetRemoteIP(r), stackTrace)

				// Attempt to send a 500 error response to the client
				// This is a best-effort; the connection might be broken or process too unstable.
				if ww, ok := w.(*ResponseWriterWrapper); ok {
					if !ww.WroteHeader {
						ww.Header().Set("Content-Type", "application/json; charset=utf-8")
						ww.WriteHeader(http.StatusInternalServerError)
					}
				} else {
					_, _ = RenderJSON(w, r, &HttpResponse{
						Status:  500,
						Message: "A critical internal error occurred. Please try again later.",
					}, http.StatusInternalServerError)
				}

			}
		}()

		start := time.Now()
		wrappedWriter := &ResponseWriterWrapper{ResponseWriter: w, StatusCode: http.StatusOK}

		// Call the next handler in the chain
		next.ServeHTTP(wrappedWriter, r)

		// Existing logging logic for normal requests
		fullURL := r.URL.Path
		if r.URL.RawQuery != "" {
			fullURL += "?" + redactAccessToken(r.URL.RawQuery)
		}
		truncUser := wrappedWriter.User
		if truncUser == "" {
			truncUser = "N/A" // Handle case where user might not be set (e.g., if panic occurred before user auth)
		} else if len(truncUser) > 12 {
			truncUser = truncUser[:10] + ".."
		}
		duration := time.Since(start)

		// ApiPathExclude is applied per logging sink inside go-logger (logger.ApiPath).
		logger.ApiPath(wrappedWriter.StatusCode, fullURL,
			fmt.Sprintf("%-7s | %3d | %-15s | %-12s | %-12s | \"%s\"",
				r.Method,
				wrappedWriter.StatusCode,
				GetRemoteIP(r),
				truncUser,
				fmt.Sprintf("%vms", duration.Milliseconds()),
				fullURL))
	})
}
