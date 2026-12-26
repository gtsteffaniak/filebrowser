package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net"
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
// "recaptcha" query parameter. When auth.methods.password.recaptcha has host, key and
// secret configured, every password authentication requires that token to be accepted
// by Google's siteverify endpoint.
//
// Tokens are single-use on Google's side, but a login may need more than one request
// with the same token (TOTP prompt, OTP enrollment, required password change). After the
// token AND the password have been verified, a short-lived continuation is stored, bound
// to the token, the username and the client IP. Only requests matching all three can skip
// siteverify, and the continuation is consumed when the login completes. A token that was
// used with a wrong password is never reusable.

// ErrRecaptchaUnavailable is returned when the verification endpoint cannot be reached or
// returns an unusable response. Callers should not treat it as a credential failure.
var ErrRecaptchaUnavailable = stderrors.New("recaptcha verification unavailable")

var errRecaptchaRejected = stderrors.New("recaptcha verification failed")

var (
	recaptchaHTTPClient = &http.Client{Timeout: 10 * time.Second}
	// recaptchaVerifyEndpoint can be overridden in tests.
	recaptchaVerifyEndpoint = ""

	recaptchaMu            sync.Mutex
	recaptchaContinuations = map[string]time.Time{}
	recaptchaInFlight      = map[string]*recaptchaCall{}
)

type recaptchaCall struct {
	done chan struct{}
	err  error
}

const recaptchaContinuationWindow = 3 * time.Minute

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

// recaptchaClientIP mirrors the trusted-proxy aware client IP resolution used elsewhere.
func recaptchaClientIP(r *http.Request) string {
	if settings.Config.Http.TrustProxyHeaders && settings.IsTrustedProxyPeer(r) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if ip := settings.TrustedProxyClientIP(xff); ip != "" {
				return ip
			}
		}
		if xri := r.Header.Get("X-Real-IP"); xri != "" {
			return xri
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func hashParts(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func recaptchaToken(r *http.Request) string {
	return r.URL.Query().Get("recaptcha")
}

func continuationKey(r *http.Request, username string) string {
	return hashParts(recaptchaToken(r), username, recaptchaClientIP(r))
}

func pruneContinuationsLocked(now time.Time) {
	for k, t := range recaptchaContinuations {
		if now.After(t) {
			delete(recaptchaContinuations, k)
		}
	}
}

// verifyRecaptcha checks the request's token before credentials are evaluated. It returns
// nil when reCAPTCHA is not configured, when a matching continuation exists, or when
// siteverify accepts the token.
func verifyRecaptcha(r *http.Request, username string) error {
	enabled, secret := recaptchaConfigured()
	if !enabled {
		return nil
	}
	token := recaptchaToken(r)
	if token == "" {
		return errRecaptchaRejected
	}
	now := time.Now()
	key := continuationKey(r, username)
	tokenKey := hashParts(token)

	recaptchaMu.Lock()
	pruneContinuationsLocked(now)
	if exp, ok := recaptchaContinuations[key]; ok && now.Before(exp) {
		recaptchaMu.Unlock()
		return nil
	}
	// Share one siteverify call between concurrent requests carrying the same token,
	// otherwise the second call would be rejected as a duplicate.
	if call, ok := recaptchaInFlight[tokenKey]; ok {
		recaptchaMu.Unlock()
		<-call.done
		return call.err
	}
	call := &recaptchaCall{done: make(chan struct{})}
	recaptchaInFlight[tokenKey] = call
	recaptchaMu.Unlock()

	call.err = siteverify(secret, token, recaptchaClientIP(r))

	recaptchaMu.Lock()
	delete(recaptchaInFlight, tokenKey)
	recaptchaMu.Unlock()
	close(call.done)
	return call.err
}

func siteverify(secret, token, remoteIP string) error {
	form := url.Values{"secret": {secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	resp, err := recaptchaHTTPClient.PostForm(recaptchaVerifyURL(), form)
	if err != nil {
		logger.Errorf("recaptcha: unable to reach verification endpoint: %v", err)
		return ErrRecaptchaUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		logger.Errorf("recaptcha: verification endpoint returned %d", resp.StatusCode)
		return ErrRecaptchaUnavailable
	}
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		logger.Errorf("recaptcha: invalid verification response: %v", err)
		return ErrRecaptchaUnavailable
	}
	if !out.Success {
		logger.Debugf("recaptcha: token rejected: %v", out.ErrorCodes)
		return fmt.Errorf("%w: %v", errRecaptchaRejected, out.ErrorCodes)
	}
	return nil
}

// rememberRecaptchaContinuation is called once the token and the password have both been
// verified, so the remaining steps of the same login can reuse the token.
func rememberRecaptchaContinuation(r *http.Request, username string) {
	if enabled, _ := recaptchaConfigured(); !enabled || recaptchaToken(r) == "" {
		return
	}
	recaptchaMu.Lock()
	recaptchaContinuations[continuationKey(r, username)] = time.Now().Add(recaptchaContinuationWindow)
	recaptchaMu.Unlock()
}

// ConsumeRecaptchaContinuation removes the continuation for a login that has completed.
func ConsumeRecaptchaContinuation(r *http.Request) {
	if enabled, _ := recaptchaConfigured(); !enabled || recaptchaToken(r) == "" {
		return
	}
	recaptchaMu.Lock()
	delete(recaptchaContinuations, continuationKey(r, r.URL.Query().Get("username")))
	recaptchaMu.Unlock()
}
