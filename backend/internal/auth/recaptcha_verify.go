package auth

import (
	"context"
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
// siteverify. The continuation never outlives the window started by the siteverify call, and
// once it is consumed (login completed) it cannot be recreated by a late request. A token that was used with a wrong
// password is never reusable.

// ErrRecaptchaUnavailable is returned when the verification endpoint cannot be reached or
// returns an unusable response. Callers should not treat it as a credential failure.
var ErrRecaptchaUnavailable = stderrors.New("recaptcha verification unavailable")

var errRecaptchaRejected = stderrors.New("recaptcha verification failed")

var (
	recaptchaHTTPClient = &http.Client{Timeout: 10 * time.Second}
	// recaptchaVerifyEndpoint can be overridden in tests.
	recaptchaVerifyEndpoint = ""
	// recaptchaJoinHook is called when a request joins an in-flight verification (tests only).
	recaptchaJoinHook func()
	// recaptchaNow is the clock used for continuation windows (overridden in tests).
	recaptchaNow = time.Now

	recaptchaMu            sync.Mutex
	recaptchaContinuations = map[string]time.Time{} // attempt key -> expiry
	recaptchaConsumed      = map[string]time.Time{} // attempt key -> tombstone expiry
	recaptchaInFlight      = map[string]*recaptchaCall{}
)

type recaptchaCall struct {
	attempt  string // hash of continuation key + password of the request that started the call
	done     chan struct{}
	err      error
	deadline time.Time
}

const recaptchaContinuationWindow = 3 * time.Minute

// recaptchaVerifiedCtxKey marks a request whose token was already verified earlier in the
// same submission (for example before LDAP, when LDAP fails and password auth runs next).
type recaptchaVerifiedCtxKey struct{}

type recaptchaVerified struct {
	key      string
	deadline time.Time
}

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
	for k, t := range recaptchaConsumed {
		if now.After(t) {
			delete(recaptchaConsumed, k)
		}
	}
}

// verifyRecaptcha checks the request's token before credentials are evaluated. It returns
// nil when reCAPTCHA is not configured, when a matching continuation exists, or when
// siteverify accepts the token. The returned deadline is the latest time a continuation for
// this login may live: the existing continuation's expiry, or now+window after siteverify.
func verifyRecaptcha(r *http.Request, username string) (time.Time, error) {
	enabled, secret := recaptchaConfigured()
	if !enabled {
		return time.Time{}, nil
	}
	token := recaptchaToken(r)
	if token == "" {
		return time.Time{}, errRecaptchaRejected
	}
	now := recaptchaNow()
	key := continuationKey(r, username)
	// The token was already verified for this exact submission (same request).
	if v, ok := r.Context().Value(recaptchaVerifiedCtxKey{}).(recaptchaVerified); ok && v.key == key {
		return v.deadline, nil
	}
	// In-flight sharing is limited to exact duplicates of a credential submission.
	attempt := hashParts(key, r.Header.Get("X-Password"))
	tokenKey := hashParts(token)

	recaptchaMu.Lock()
	pruneContinuationsLocked(now)
	if exp, ok := recaptchaContinuations[key]; ok && now.Before(exp) {
		recaptchaMu.Unlock()
		return exp, nil
	}
	// Share one siteverify call between concurrent duplicates of the same submission (same
	// token, username, client IP and password); otherwise the second call would be rejected
	// as a duplicate. Any other request reusing an in-flight token is rejected, as Google
	// would reject the duplicate anyway.
	if call, ok := recaptchaInFlight[tokenKey]; ok {
		recaptchaMu.Unlock()
		if call.attempt != attempt {
			return time.Time{}, errRecaptchaRejected
		}
		if recaptchaJoinHook != nil {
			recaptchaJoinHook()
		}
		<-call.done
		return call.deadline, call.err
	}
	call := &recaptchaCall{attempt: attempt, done: make(chan struct{})}
	recaptchaInFlight[tokenKey] = call
	recaptchaMu.Unlock()

	call.err = siteverify(secret, token, recaptchaClientIP(r))
	if call.err == nil {
		call.deadline = recaptchaNow().Add(recaptchaContinuationWindow)
	}

	recaptchaMu.Lock()
	delete(recaptchaInFlight, tokenKey)
	recaptchaMu.Unlock()
	close(call.done)
	return call.deadline, call.err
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
// verified, so the remaining steps of the same login can reuse the token. The deadline comes
// from verifyRecaptcha, so retries never extend the window (even if the password check ends
// after the original expiry), and a continuation that was already consumed is not recreated.
func rememberRecaptchaContinuation(r *http.Request, username string, deadline time.Time) {
	if enabled, _ := recaptchaConfigured(); !enabled || recaptchaToken(r) == "" {
		return
	}
	key := continuationKey(r, username)
	now := recaptchaNow()
	if !now.Before(deadline) {
		return
	}
	recaptchaMu.Lock()
	defer recaptchaMu.Unlock()
	pruneContinuationsLocked(now)
	if _, consumed := recaptchaConsumed[key]; consumed {
		return
	}
	if _, exists := recaptchaContinuations[key]; exists {
		return
	}
	recaptchaContinuations[key] = deadline
}

// PreverifyRecaptcha verifies the request's reCAPTCHA token (or a matching continuation) for
// credential checks outside AuthenticatePassword: LDAP (which may fall back to password auth)
// and the passkey MFA begin step. The returned request carries the result, so later checks of
// the same request do not call siteverify again with the single-use token, and
// RememberRecaptchaContinuation can keep the original deadline. It returns r unchanged when
// reCAPTCHA is not configured.
func PreverifyRecaptcha(r *http.Request) (*http.Request, error) {
	username := r.URL.Query().Get("username")
	deadline, err := verifyRecaptcha(r, username)
	if err != nil {
		return r, err
	}
	if enabled, _ := recaptchaConfigured(); !enabled {
		return r, nil
	}
	v := recaptchaVerified{key: continuationKey(r, username), deadline: deadline}
	return r.WithContext(context.WithValue(r.Context(), recaptchaVerifiedCtxKey{}, v)), nil
}

// RememberRecaptchaContinuation stores the continuation for a request returned by
// PreverifyRecaptcha, once its credentials were accepted, so the remaining steps of the same
// login can reuse the token. The deadline is the one fixed at verification. It is a no-op when
// the request was not preverified.
func RememberRecaptchaContinuation(r *http.Request) {
	v, ok := r.Context().Value(recaptchaVerifiedCtxKey{}).(recaptchaVerified)
	if !ok {
		return
	}
	username := r.URL.Query().Get("username")
	if continuationKey(r, username) != v.key {
		return
	}
	rememberRecaptchaContinuation(r, username, v.deadline)
}

// RecaptchaContinuationKey returns the continuation key of the request's login attempt, or ""
// when reCAPTCHA is not configured or no token was sent. Flows that finish in a later request
// (passkey MFA) store it at the start and pass it to ConsumeRecaptchaContinuationKey.
func RecaptchaContinuationKey(r *http.Request) string {
	if enabled, _ := recaptchaConfigured(); !enabled || recaptchaToken(r) == "" {
		return ""
	}
	return continuationKey(r, r.URL.Query().Get("username"))
}

// ConsumeRecaptchaContinuation ends the continuation for a login that has completed (or no
// longer needs the token). Later requests cannot recreate it within the window.
func ConsumeRecaptchaContinuation(r *http.Request) {
	ConsumeRecaptchaContinuationKey(RecaptchaContinuationKey(r))
}

// ConsumeRecaptchaContinuationKey ends the continuation identified by key (see
// RecaptchaContinuationKey). An empty key is a no-op.
func ConsumeRecaptchaContinuationKey(key string) {
	if key == "" {
		return
	}
	recaptchaMu.Lock()
	delete(recaptchaContinuations, key)
	recaptchaConsumed[key] = recaptchaNow().Add(recaptchaContinuationWindow)
	recaptchaMu.Unlock()
}
