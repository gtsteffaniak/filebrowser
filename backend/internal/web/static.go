package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/icons"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/version"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

var templateRenderer *TemplateRenderer

type TemplateRenderer struct {
	templates *template.Template
	devMode   bool
}

// Render renders a template document with headers and data
func (t *TemplateRenderer) Render(w http.ResponseWriter, name string, data interface{}) error {
	templates := t.templates
	// If in dev mode, reload templates on every render by creating a fresh instance
	if t.devMode {
		var err error
		templates = template.New("").Funcs(template.FuncMap{
			"marshal": func(v interface{}) (string, error) {
				var a []byte
				a, err = json.Marshal(v)
				return string(a), err
			},
		})
		templates, err = templates.ParseFS(assetFs, indexTemplatePath())
		if err != nil {
			return fmt.Errorf("error reloading template: %w", err)
		}
	}
	nonce, err := utils.CSPNonceFromData(data)
	if err != nil {
		return err
	}

	// Inherited by srcdoc preview frames: nonce'd SPA scripts run; untrusted preview scripts do not.
	w.Header().Set("Content-Security-Policy", spaContentSecurityPolicy(nonce))
	w.Header().Set("Cache-Control", "no-cache, private, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Accel-Expires", "0")
	w.Header().Set("Transfer-Encoding", "identity")
	if t.devMode {
		var buf strings.Builder
		if err = templates.ExecuteTemplate(&buf, name, data); err != nil {
			return err
		}
		_, err = w.Write(injectViteDevHTML(buf.String()))
		return err
	}
	return templates.ExecuteTemplate(w, name, data)
}

func jsonString(s string) template.JS {
	b, err := json.Marshal(s)
	if err != nil {
		return template.JS(`""`)
	}
	return template.JS(b)
}

func recaptchaSettings(pwd settings.PasswordAuthConfig) (enabled bool, host, key string) {
	enabled = pwd.Recaptcha.Host != "" && pwd.Recaptcha.Key != ""
	return enabled, pwd.Recaptcha.Host, pwd.Recaptcha.Key
}

// spaContentSecurityPolicy restricts only scripts. srcdoc preview frames inherit
// this header, blocking inline scripts without limiting frames, images, or API calls.
// worker-src blob: is required for Ace editor web workers (analytics/config preview).
func spaContentSecurityPolicy(nonce string) string {
	policy := fmt.Sprintf(
		"script-src 'self' 'nonce-%s' https://cdn.jsdelivr.net https://www.google.com https://www.gstatic.com",
		nonce,
	)
	for _, origin := range onlyOfficeScriptSrcOrigins() {
		policy += " " + origin
	}
	policy += "; worker-src blob:"
	return policy
}

func onlyOfficeScriptSrcOrigins() []string {
	oo := settings.Config.Integrations.OnlyOffice
	if oo.IsCollabora() {
		// Collabora is an iframe, not a script the SPA loads.
		return nil
	}
	candidates := []string{
		cspOriginFromURL(oo.Url),
		cspOriginFromURL(oo.InternalUrl),
	}
	var origins []string
	seen := make(map[string]struct{}, len(candidates))
	for _, origin := range candidates {
		if origin == "" {
			continue
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	return origins
}

func cspOriginFromURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// userThemeCSS is kept for tests that still resolve a legacy name against
// CustomThemeOptions. Runtime bootstrap uses state.ResolvedThemeCSS instead.
func userThemeCSS(name string) string {
	if name == "" {
		name = "default"
	}
	theme, ok := settings.Config.Frontend.Styling.CustomThemeOptions[name]
	if !ok {
		return ""
	}
	return theme.CssRaw
}

// explicitShareTheme is the share's forced system theme. Empty and the legacy
// form sentinel "default" mean inherit: logged-in viewers keep their theme.
func explicitShareTheme(d *requestContext) (string, bool) {
	if d == nil || !d.ShareValid || d.Share.Hash == "" {
		return "", false
	}
	ref := strings.TrimSpace(d.Share.ShareTheme)
	if ref == "" || ref == themes.LegacyNameDefault {
		return "", false
	}
	return ref, true
}

// bootstrapSelectedTheme is the CSS inlined into index.html before Vue mounts.
// A share with an explicit theme uses that system theme. If the share has none
// and the viewer is logged in, their personal theme is used. Anonymous shares
// with no theme fall back to the bundled default.
func bootstrapSelectedTheme(d *requestContext) (id string, css string) {
	if d == nil {
		return "", ""
	}
	if shareTheme, ok := explicitShareTheme(d); ok {
		return state.ResolvedThemeCSS("", nil, shareTheme, true)
	}
	if d.User != nil && d.User.Username != "anonymous" {
		return state.ResolvedThemeCSS(d.User.CustomTheme, d.User, "", false)
	}
	if d.ShareValid && d.Share.Hash != "" {
		return state.ResolvedThemeCSS("", nil, "", true)
	}
	return "", ""
}

func handleWithStaticData(w http.ResponseWriter, r *http.Request, d *requestContext, file, contentType string) (int, error) {
	w.Header().Set("Content-Type", contentType)
	userSelectedTheme := ""
	userSelectedThemeID := ""
	versionString := ""
	commitSHAString := ""
	externalLinks := settings.Config.Frontend.ExternalLinks
	if settings.Env.IsPlaywright {
		versionString = version.Version
		commitSHAString = version.CommitSHA
	}
	if d.User != nil && d.User.Username != "anonymous" {
		versionString = version.Version
		commitSHAString = version.CommitSHA
	} else if !settings.Env.IsPlaywright {
		newExternalLinks := []settings.ExternalLink{}
		// remove version and commit SHA from external links
		for _, link := range externalLinks {
			if link.Title == version.CommitSHA {
				continue
			}
			newExternalLinks = append(newExternalLinks, link)
		}
		externalLinks = newExternalLinks
	}

	// Instance default dark mode: htmlVars/defaultDark use a boolean for first paint;
	// globalVars.darkMode carries the full preference (including "auto") for the SPA.
	defaultDark := settings.DefaultDarkMode()
	defaultThemeColor := settings.Config.Frontend.Styling.LightBackground
	if defaultDark {
		defaultThemeColor = settings.Config.Frontend.Styling.DarkBackground
	}
	staticURL := settings.Config.Http.BaseURL + "public/static"
	description := settings.Config.Frontend.Description
	title := settings.Config.Frontend.Name
	banner := staticURL + "/icons/pwa-icon-512.png" // largest generated PWA icon
	disableSidebar := false

	// Use custom favicon if configured and validated, otherwise fall back to default
	// Determine the correct favicon extension based on type
	faviconExt := ".svg" // Default to SVG
	if settings.Env.FaviconIsCustom && strings.ToLower(filepath.Ext(settings.Env.FaviconPath)) != ".svg" {
		faviconExt = ".png"
	}
	favicon := staticURL + "/favicon" + faviconExt
	shareHash := ""
	data := make(map[string]interface{})
	disableNavButtons := settings.Config.Frontend.DisableNavButtons
	if d.ShareValid && d.Share.Hash != "" {
		if d.Share.Favicon != "" {
			if strings.HasPrefix(d.Share.Favicon, "http") {
				favicon = d.Share.Favicon
			} else {
				favicon = staticURL + "/" + d.Share.Favicon
			}
		}
		if d.Share.Description != "" {
			description = d.Share.Description
		}
		if d.Share.Title != "" {
			title = d.Share.Title
		}
		if d.Share.DisableSidebar {
			disableSidebar = true
		}
		banner = d.Share.BannerURL()
		shareFavicon := d.Share.FaviconURL()
		if shareFavicon != "" {
			favicon = shareFavicon
		}
		shareHash = d.Share.Hash
	}
	userSelectedThemeID, userSelectedTheme = bootstrapSelectedTheme(d)
	recaptchaEnabled, recaptchaHost, recaptchaKey := recaptchaSettings(settings.Config.Auth.Methods.PasswordAuth)

	// Set login icon URL
	loginIcon := staticURL + "/loginIcon"

	// Load loading spinners CSS from static files
	loadingSpinnersCSS := ""
	cssPath := "css/loadingSpinners.css"
	cssContent, err := fs.ReadFile(assetFs, cssPath)
	if err == nil {
		loadingSpinnersCSS = string(cssContent)
	}

	// Determine OpenGraph image: use banner if set, otherwise use largest available icon (512x512)
	ogImage := banner
	if banner == staticURL+"/icons/pwa-icon-512.png" {
		// Note: 512x512 is square; OpenGraph prefers 1200x630 (1.91:1 ratio) but square works fine
		ogImage = staticURL + "/icons/pwa-icon-512.png"
	}

	// Construct the full URL for the current request
	fullURL := requestPageFullURL(r)

	pwaIcon192 := staticURL + "/icons/pwa-icon-192.png"
	pwaIcon256 := staticURL + "/icons/pwa-icon-256.png"
	pwaIcon512 := staticURL + "/icons/pwa-icon-512.png"

	// Dev CSS loads fonts from /fonts/; production CSS uses ../fonts/ under staticURL.
	fontURL := staticURL + "/fonts"
	if settings.Env.IsDevMode {
		fontURL = "/fonts"
	}

	manifestURL := staticURL + "/site.webmanifest"
	if shareHash != "" {
		pwaStartURL := settings.Config.Http.BaseURL + "public/share/" + shareHash + "/"
		query := url.Values{}
		query.Set("start", pwaStartURL)
		if title != settings.Config.Frontend.Name {
			query.Set("name", title)
		}
		if description != settings.Config.Frontend.Description {
			query.Set("description", description)
		}
		manifestURL = staticURL + "/site.webmanifest?" + query.Encode()
	}

	// only include constant values that don't change during a users session
	data["htmlVars"] = map[string]interface{}{
		"title":              title,
		"customCSS":          template.CSS(settings.Config.Frontend.Styling.CustomCSSRaw),
		"userSelectedThemeJSON": jsonString(userSelectedTheme),
		"userSelectedThemeID":   userSelectedThemeID,
		"defaultDarkMode":    settings.DefaultDarkMode(),
		"autoDarkMode":       settings.DefaultDarkModeIsAuto(),
		"lightBackground":    settings.Config.Frontend.Styling.LightBackground,
		"darkBackground":     settings.Config.Frontend.Styling.DarkBackground,
		"staticURL":          staticURL,
		"fontURL":            fontURL,
		"baseURL":            settings.Config.Http.BaseURL,
		"favicon":            favicon,
		"loginIcon":          loginIcon,
		"color":              defaultThemeColor,
		"winIcon":            staticURL + "/icons/mstile-256x256.png",
		"appIcon":            staticURL + "/icons/apple-touch-icon.png",
		"description":        description,
		"loadingSpinnersCSS": template.CSS(loadingSpinnersCSS),
		"banner":             banner,
		"image":              ogImage,
		"url":                fullURL,
		"pwaIcon192":         pwaIcon192,
		"pwaIcon256":         pwaIcon256,
		"pwaIcon512":         pwaIcon512,
		"manifestURL":        manifestURL,
		"devMode":            settings.Env.IsDevMode,
	}

	// only include constant values that don't change during a users session
	data["globalVars"] = map[string]interface{}{
		"name":                   settings.Config.Frontend.Name,
		"minSearchLength":        settings.Config.Server.MinSearchLength,
		"searchResultsLimit":     settings.Config.Server.SearchResultsLimit,
		"disableExternal":        settings.Config.Frontend.DisableDefaultLinks,
		"darkMode":               settings.DefaultDarkModePreference(),
		"singleClick":            settings.Config.UserDefaults.Listing.SingleClick,
		"lightBackground":        settings.Config.Frontend.Styling.LightBackground,
		"darkBackground":         settings.Config.Frontend.Styling.DarkBackground,
		"baseURL":                settings.Config.Http.BaseURL,
		"version":                versionString,
		"commitSHA":              commitSHAString,
		"signup":                 settings.Config.Auth.Methods.PasswordAuth.Signup,
		"noAuth":                 settings.Config.Auth.Methods.NoAuth,
		"enableThumbs":           !settings.Config.Server.DisablePreviews,
		"externalLinks":          externalLinks,
		"externalUrl":            strings.TrimSuffix(settings.Config.Http.ExternalUrl, "/"),
		"onlyOfficeUrl":          onlyOfficeUrlForSPA(),
		"oidcAvailable":          settings.Config.Auth.Methods.OidcAuth.Enabled,
		"jwtAvailable":           settings.Config.Auth.Methods.JwtAuth.Enabled,
		"proxyAvailable":         settings.Config.Auth.Methods.ProxyAuth.Enabled,
		"passwordAvailable":      settings.Config.Auth.Methods.PasswordAuth.Enabled,
		"passwordMinLength":      settings.PasswordMinLength(),
		"ldapAvailable":          settings.Config.Auth.Methods.LdapAuth.Enabled,
		"ffmpegAvailable":        settings.FFmpegEnabled(),
		"docPreviewExtensions":   viewerDocExtensionsFor().spa,
		"updateAvailable":        utils.GetUpdateAvailableUrl(),
		"disableNavButtons":      disableNavButtons,
		"userSelectableThemes":   map[string]settings.CustomTheme{},
		"eventBasedThemes":       !settings.Config.Frontend.Styling.DisableEventBasedThemes,
		"loginIcon":              loginIcon,
		"disableSidebar":         disableSidebar,
		"shareHash":              shareHash,
		"oidcLoginButtonText":    settings.Config.Frontend.OIDCLoginButtonText,
		"loginButtonText":        settings.Config.Frontend.LoginButtonText,
		"passkeyAvailable":       settings.Config.Auth.Methods.PasskeyAuth.Enabled,
		"passkeyLoginButtonText": settings.Config.Auth.Methods.PasskeyAuth.LoginButtonText,
		"recaptcha":              recaptchaEnabled,
		"recaptchaHost":          recaptchaHost,
		"recaptchaKey":           recaptchaKey,
		"disablePWAInstall":      settings.Config.Frontend.DisablePWAInstall,
		"devMode":                settings.Env.IsDevMode,
		"playwrightTest":         settings.Env.IsPlaywright,
		"officeProduct":          officeProductForSPA(),
		"officeExtensions":       wopiExtensionsForSPA(),
		"textPreviewMimeTypes":   iteminfo.TextPreviewMimeTypes(),
		"webdavDisabled":         settings.Config.Http.DisableWebDAV,
	}

	cspNonce, err := utils.CSPNonce()
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("csp nonce: %w", err)
	}
	globalVars, ok := data["globalVars"].(map[string]interface{})
	if !ok {
		return http.StatusInternalServerError, errors.New("unable to load global variables")
	}
	globalVars["cspNonce"] = cspNonce
	data["cspNonce"] = cspNonce

	// Marshal each variable to JSON strings for direct template usage
	globalVarsJSON, err := json.Marshal(data["globalVars"])
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("error marshaling globalVars: %w", err)
	}

	// Mark as JS for html/template to avoid escaping
	data["globalVars"] = template.JS(globalVarsJSON)

	// Render the template with global variables
	if err := templateRenderer.Render(w, file, data); err != nil {
		return http.StatusInternalServerError, err
	}
	return http.StatusOK, nil
}

// setContentType sets the appropriate Content-Type header based on file extension
func setContentType(w http.ResponseWriter, path string) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".gif":
		w.Header().Set("Content-Type", "image/gif")
	case ".webp":
		w.Header().Set("Content-Type", "image/webp")
	case ".ico":
		w.Header().Set("Content-Type", "image/x-icon")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	case ".webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json")
	case ".json":
		w.Header().Set("Content-Type", "application/json")
	}
}

// manifestHandler serves the cached PWA manifest, optionally scoped to a public share.
func manifestHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=3600") // Cache for 1 hour

	manifest := icons.CachedManifest
	if startURL := r.URL.Query().Get("start"); startURL != "" {
		name := r.URL.Query().Get("name")
		description := r.URL.Query().Get("description")
		if shareManifest, ok := icons.ManifestForShare(settings.Config.Http.BaseURL, startURL, name, description); ok {
			manifest = shareManifest
		}
	}

	if err := json.NewEncoder(w).Encode(manifest); err != nil {
		http.Error(w, "Failed to serve manifest", http.StatusInternalServerError)
	}
}

// rootFontHandler serves /fonts/* for Vite dev CSS that references absolute font URLs.
func rootFontHandler(w http.ResponseWriter, r *http.Request) {
	const maxAge = 86400
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%v", maxAge))
	w.Header().Set("Content-Security-Policy", `default-src 'self'; style-src 'unsafe-inline';`)

	assetPath := strings.TrimPrefix(r.URL.Path, "/fonts/")
	if assetPath == "" || strings.Contains(assetPath, "..") {
		http.NotFound(w, r)
		return
	}

	fileContents, err := fs.ReadFile(assetFs, "fonts/"+assetPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	setContentType(w, assetPath)
	if _, err = w.Write(fileContents); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// staticAssetHandler serves static assets exactly as the frontend build produces them
func staticAssetHandler(w http.ResponseWriter, r *http.Request) {
	const maxAge = 86400 // 1 day
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%v", maxAge))
	w.Header().Set("Content-Security-Policy", `default-src 'self'; style-src 'unsafe-inline';`)

	// Strip baseURL and /static/ prefix to get clean asset path
	path := strings.TrimPrefix(r.URL.Path, "/public")
	path = strings.TrimPrefix(path, "/static/")
	// Handle special routes that need path mapping
	var assetPath string
	switch path {
	case "site.webmanifest":
		manifestHandler(w, r)
		return
	case "favicon.svg":
		// For custom SVG favicons, serve the SVG directly
		if settings.Env.FaviconIsCustom && strings.ToLower(filepath.Ext(settings.Env.FaviconPath)) == ".svg" {
			http.ServeFile(w, r, settings.Env.FaviconPath)
			return
		}
		// Use embedded default SVG
		assetPath = settings.Env.FaviconEmbeddedPath
	case "favicon.png":
		if settings.Env.FaviconIsCustom && strings.ToLower(filepath.Ext(settings.Env.FaviconPath)) != ".svg" {
			iconPath := filepath.Join(settings.PWAIconsCacheDir(), "pwa-icon-512.png")
			if _, err := os.Stat(iconPath); err == nil {
				http.ServeFile(w, r, iconPath)
				return
			}
		}
		// Fall back to embedded default favicon.png
		assetPath = "img/icons/favicon.png"
	case "icons/favicon-32x32.png",
		"icons/pwa-icon-192.png", "icons/pwa-icon-256.png", "icons/pwa-icon-512.png",
		"icons/pwa-icon-maskable-192.png", "icons/pwa-icon-maskable-512.png",
		"icons/apple-touch-icon.png", "icons/mstile-256x256.png":
		// Files are generated as PWAIconsCacheDir()/basename (URL uses icons/ prefix only for routing)
		rel := strings.TrimPrefix(path, "icons/")
		iconPath := filepath.Join(settings.PWAIconsCacheDir(), rel)
		if _, err := os.Stat(iconPath); err == nil {
			http.ServeFile(w, r, iconPath)
			return
		}
		// Fall back to embedded favicon.png if generation failed
		assetPath = "img/icons/favicon.png"
	case "loginIcon":
		// Handle custom login icon from filesystem
		if settings.Env.LoginIconIsCustom {
			http.ServeFile(w, r, settings.Env.LoginIconPath)
			return
		}
		// Use embedded default
		assetPath = settings.Env.LoginIconEmbeddedPath
	default:
		assetPath = path
	}

	// Try gzipped version first for files that may be compressed
	var fileContents []byte
	var err error

	// Check if gzipped version exists
	if strings.HasSuffix(assetPath, ".js") || strings.HasSuffix(assetPath, ".woff2") {
		gzPath := assetPath + ".gz"
		fileContents, err = fs.ReadFile(assetFs, gzPath)
		if err == nil {
			// Gzipped version exists, serve it
			setContentType(w, assetPath)
			w.Header().Set("Content-Encoding", "gzip")
			_, err = w.Write(fileContents)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}
	}

	// Serve uncompressed version
	fileContents, err = fs.ReadFile(assetFs, assetPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	setContentType(w, assetPath)
	_, err = w.Write(fileContents)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func indexHandler(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
	if r.Method != http.MethodGet {
		return http.StatusNotFound, nil
	}
	return handleWithStaticData(w, r, d, "index.html", "text/html")
}
