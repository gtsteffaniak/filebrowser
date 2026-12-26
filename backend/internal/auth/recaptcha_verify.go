package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

// Server-side reCAPTCHA v2 verification.
//
// The login page renders the reCAPTCHA widget and sends its response token as the
// "recaptcha" query parameter, but the token was never verified by the backend, so
// any client calling /api/auth/login directly could skip the captcha. When
// auth.methods.password.recaptcha has host, key and secret configured, every password
// authentication now requires a token that Google's siteverify endpoint accepts.

var (
	recaptchaHTTPClient = &http.Client{Timeout: 10 * time.Second}
	// recaptchaVerifyEndpoint can be overridden in tests.
	recaptchaVerifyEndpoint = ""

	// A token is single-use on Google's side, but the TOTP flow re-sends the same
	// login request (with the same token) after asking for the one-time code.
	// Remember successfully verified tokens for a short window so that second
	// request is not rejected as "timeout-or-duplicate".
	recaptchaVerified   = map[string]time.Time{}
	recaptchaVerifiedMu sync.Mutex
)

const recaptchaReuseWindow = 3 * time.Minute

func recaptchaConfigured() (bool, string) {
	rc := settings.Config.Auth.Methods.PasswordAuth.Recaptcha
	if rc.Host == "" || rc.Key == "" || rc.Secret == "" {
		return false, ""
	}
	return true, rc.Secret
}

func recaptchaVerifyURL() string {
	if recaptchaVerifyEndpoint != "" {
		return recaptchaVerifyEndpoint
	}
	if u, err := url.Parse(settings.Config.Auth.Methods.PasswordAuth.Recaptcha.Host); err == nil && strings.Contains(u.Host, "recaptcha.net") {
		return "https://www.recaptcha.net/recaptcha/api/siteverify"
	}
	return "https://www.google.com/recaptcha/api/siteverify"
}

// VerifyRecaptcha returns nil when reCAPTCHA is not configured or when the request
// carries a valid reCAPTCHA response token.
func VerifyRecaptcha(r *http.Request) error {
	enabled, secret := recaptchaConfigured()
	if !enabled {
		return nil
	}
	token := r.URL.Query().Get("recaptcha")
	if token == "" {
		return fmt.Errorf("recaptcha token missing")
	}
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:])
	now := time.Now()

	recaptchaVerifiedMu.Lock()
	for k, t := range recaptchaVerified {
		if now.Sub(t) > recaptchaReuseWindow {
			delete(recaptchaVerified, k)
		}
	}
	_, seen := recaptchaVerified[key]
	recaptchaVerifiedMu.Unlock()
	if seen {
		return nil
	}

	resp, err := recaptchaHTTPClient.PostForm(recaptchaVerifyURL(), url.Values{"secret": {secret}, "response": {token}})
	if err != nil {
		logger.Errorf("recaptcha: unable to reach verification endpoint: %v", err)
		return fmt.Errorf("recaptcha verification unavailable")
	}
	defer resp.Body.Close()
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("recaptcha: invalid verification response: %v", err)
	}
	if !out.Success {
		return fmt.Errorf("recaptcha token rejected: %v", out.ErrorCodes)
	}

	recaptchaVerifiedMu.Lock()
	recaptchaVerified[key] = now
	recaptchaVerifiedMu.Unlock()
	return nil
}
