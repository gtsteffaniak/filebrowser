package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// fakeSiteverify behaves like Google's endpoint: each accepted token can be verified once.
type fakeSiteverify struct {
	calls int32
	mu    sync.Mutex
	used  map[string]bool
	delay time.Duration
}

func (f *fakeSiteverify) handler(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt32(&f.calls, 1)
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	_ = r.ParseForm()
	w.Header().Set("Content-Type", "application/json")
	tok := r.Form.Get("response")
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Form.Get("secret") != "test-secret" || len(tok) < 5 || tok[:5] != "good-" {
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
		return
	}
	if f.used[tok] {
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["timeout-or-duplicate"]}`))
		return
	}
	f.used[tok] = true
	_, _ = w.Write([]byte(`{"success":true}`))
}

func setupRecaptcha(t *testing.T) *fakeSiteverify {
	t.Helper()
	f := &fakeSiteverify{used: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	prevRC := settings.Config.Auth.Methods.PasswordAuth.Recaptcha
	prevEndpoint := recaptchaVerifyEndpoint
	settings.Config.Auth.Methods.PasswordAuth.Recaptcha = settings.Recaptcha{
		Host: "https://www.google.com/recaptcha/api.js", Key: "test-key", Secret: "test-secret",
	}
	recaptchaVerifyEndpoint = srv.URL
	recaptchaMu.Lock()
	recaptchaContinuations = map[string]time.Time{}
	recaptchaConsumed = map[string]time.Time{}
	recaptchaInFlight = map[string]*recaptchaCall{}
	recaptchaMu.Unlock()
	t.Cleanup(func() {
		srv.Close()
		settings.Config.Auth.Methods.PasswordAuth.Recaptcha = prevRC
		recaptchaVerifyEndpoint = prevEndpoint
	})
	return f
}

func req(username, token, remoteAddr string) *http.Request {
	u := "/api/auth/login?username=" + username
	if token != "" {
		u += "&recaptcha=" + token
	}
	r := httptest.NewRequest(http.MethodPost, u, nil)
	if remoteAddr != "" {
		r.RemoteAddr = remoteAddr
	}
	return r
}

func TestVerifyRecaptcha_DisabledWhenNotConfigured(t *testing.T) {
	prev := settings.Config.Auth.Methods.PasswordAuth.Recaptcha
	settings.Config.Auth.Methods.PasswordAuth.Recaptcha = settings.Recaptcha{}
	defer func() { settings.Config.Auth.Methods.PasswordAuth.Recaptcha = prev }()
	if err := verifyRecaptcha(req("admin", "", ""), "admin"); err != nil {
		t.Fatalf("expected nil when recaptcha is not configured, got %v", err)
	}
}

func TestVerifyRecaptcha_MissingAndInvalidToken(t *testing.T) {
	f := setupRecaptcha(t)
	if err := verifyRecaptcha(req("admin", "", ""), "admin"); err == nil {
		t.Fatal("expected error for missing token")
	}
	if atomic.LoadInt32(&f.calls) != 0 {
		t.Fatal("verification endpoint must not be called without a token")
	}
	if err := verifyRecaptcha(req("admin", "bad-token", ""), "admin"); err == nil || err == ErrRecaptchaUnavailable {
		t.Fatalf("expected rejection for invalid token, got %v", err)
	}
}

func TestVerifyRecaptcha_NoReuseWithoutContinuation(t *testing.T) {
	setupRecaptcha(t)
	if err := verifyRecaptcha(req("admin", "good-1", ""), "admin"); err != nil {
		t.Fatalf("first use should pass, got %v", err)
	}
	// e.g. the password was wrong: no continuation was stored, the token is spent.
	if err := verifyRecaptcha(req("admin", "good-1", ""), "admin"); err == nil {
		t.Fatal("reusing a token without a continuation must fail")
	}
}

func TestVerifyRecaptcha_ContinuationIsScoped(t *testing.T) {
	f := setupRecaptcha(t)
	r := req("admin", "good-2", "203.0.113.5:1234")
	if err := verifyRecaptcha(r, "admin"); err != nil {
		t.Fatalf("first use should pass, got %v", err)
	}
	rememberRecaptchaContinuation(r, "admin")

	if err := verifyRecaptcha(req("admin", "good-2", "203.0.113.5:4321"), "admin"); err != nil {
		t.Fatalf("same token, user and IP should continue, got %v", err)
	}
	if err := verifyRecaptcha(req("other", "good-2", "203.0.113.5:1234"), "other"); err == nil {
		t.Fatal("continuation must not apply to a different username")
	}
	if err := verifyRecaptcha(req("admin", "good-2", "198.51.100.7:1234"), "admin"); err == nil {
		t.Fatal("continuation must not apply to a different client IP")
	}
	ConsumeRecaptchaContinuation(req("admin", "good-2", "203.0.113.5:1234"))
	before := atomic.LoadInt32(&f.calls)
	if err := verifyRecaptcha(req("admin", "good-2", "203.0.113.5:1234"), "admin"); err == nil {
		t.Fatal("consumed continuation must not be reusable")
	}
	if atomic.LoadInt32(&f.calls) != before+1 {
		t.Fatal("after consumption the token must go back to siteverify")
	}
}

func TestVerifyRecaptcha_ContinuationExpires(t *testing.T) {
	setupRecaptcha(t)
	r := req("admin", "good-3", "")
	if err := verifyRecaptcha(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rememberRecaptchaContinuation(r, "admin")
	recaptchaMu.Lock()
	for k := range recaptchaContinuations {
		recaptchaContinuations[k] = time.Now().Add(-time.Second)
	}
	recaptchaMu.Unlock()
	if err := verifyRecaptcha(req("admin", "good-3", ""), "admin"); err == nil {
		t.Fatal("expired continuation must not be accepted")
	}
}

func TestVerifyRecaptcha_OutageIsUnavailable(t *testing.T) {
	setupRecaptcha(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	recaptchaVerifyEndpoint = down.URL
	if err := verifyRecaptcha(req("admin", "good-4", ""), "admin"); err != ErrRecaptchaUnavailable {
		t.Fatalf("expected ErrRecaptchaUnavailable for 500, got %v", err)
	}
	down.Close()
	if err := verifyRecaptcha(req("admin", "good-4", ""), "admin"); err != ErrRecaptchaUnavailable {
		t.Fatalf("expected ErrRecaptchaUnavailable for unreachable endpoint, got %v", err)
	}
}

func TestVerifyRecaptcha_ConcurrentFirstUseSharesResult(t *testing.T) {
	f := setupRecaptcha(t)
	f.delay = 100 * time.Millisecond
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = verifyRecaptcha(req("admin", "good-5", ""), "admin")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: expected shared success, got %v", i, err)
		}
	}
	if n := atomic.LoadInt32(&f.calls); n != 1 {
		t.Fatalf("expected a single siteverify call, got %d", n)
	}
}

func TestVerifyRecaptcha_ConcurrentDifferentAttemptRejected(t *testing.T) {
	f := setupRecaptcha(t)
	f.delay = 150 * time.Millisecond
	first := make(chan error, 1)
	go func() { first <- verifyRecaptcha(req("alice", "good-8", "203.0.113.1:1"), "alice") }()
	time.Sleep(30 * time.Millisecond) // let the first call get in flight
	if err := verifyRecaptcha(req("bob", "good-8", "203.0.113.1:1"), "bob"); err == nil {
		t.Fatal("a different username must not share an in-flight verification")
	}
	if err := verifyRecaptcha(req("alice", "good-8", "198.51.100.2:1"), "alice"); err == nil {
		t.Fatal("a different client IP must not share an in-flight verification")
	}
	if err := <-first; err != nil {
		t.Fatalf("original attempt should pass, got %v", err)
	}
	if n := atomic.LoadInt32(&f.calls); n != 1 {
		t.Fatalf("expected a single siteverify call, got %d", n)
	}
}

func TestRememberRecaptchaContinuation_KeepsOriginalExpiry(t *testing.T) {
	setupRecaptcha(t)
	r := req("admin", "good-9", "")
	if err := verifyRecaptcha(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rememberRecaptchaContinuation(r, "admin")
	key := continuationKey(r, "admin")
	recaptchaMu.Lock()
	original := time.Now().Add(30 * time.Second)
	recaptchaContinuations[key] = original
	recaptchaMu.Unlock()
	rememberRecaptchaContinuation(req("admin", "good-9", ""), "admin") // retry
	recaptchaMu.Lock()
	got := recaptchaContinuations[key]
	recaptchaMu.Unlock()
	if !got.Equal(original) {
		t.Fatalf("retry must not extend the window: got %v, want %v", got, original)
	}
}

func TestConsumeRecaptchaContinuation_LateRequestCannotRestore(t *testing.T) {
	setupRecaptcha(t)
	r := req("admin", "good-10", "")
	if err := verifyRecaptcha(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rememberRecaptchaContinuation(r, "admin")
	ConsumeRecaptchaContinuation(req("admin", "good-10", ""))           // login completed
	rememberRecaptchaContinuation(req("admin", "good-10", ""), "admin") // late password check
	recaptchaMu.Lock()
	_, exists := recaptchaContinuations[continuationKey(r, "admin")]
	recaptchaMu.Unlock()
	if exists {
		t.Fatal("a consumed continuation must not be recreated")
	}
	if err := verifyRecaptcha(req("admin", "good-10", ""), "admin"); err == nil {
		t.Fatal("token must not be accepted after the login completed")
	}
}

func TestRequireRecaptcha_UsesQueryUsername(t *testing.T) {
	setupRecaptcha(t)
	if err := RequireRecaptcha(req("admin", "", "")); err == nil {
		t.Fatal("missing token must be rejected")
	}
	r := req("admin", "good-11", "")
	if err := RequireRecaptcha(r); err != nil {
		t.Fatalf("valid token should pass, got %v", err)
	}
	rememberRecaptchaContinuation(r, "admin")
	if err := RequireRecaptcha(req("admin", "good-11", "")); err != nil {
		t.Fatalf("continuation should apply to the passkey begin step, got %v", err)
	}
}

// fakeUsers is a minimal ports.UserReader for AuthenticatePassword.
type fakeUsers struct{ byName map[string]users.User }

func (f fakeUsers) GetUserByID(id uint64) (users.User, error) {
	for _, u := range f.byName {
		if u.ID == id {
			return u, nil
		}
	}
	return users.User{}, fmt.Errorf("not found")
}
func (f fakeUsers) GetUserByUsername(name string) (users.User, error) {
	if u, ok := f.byName[name]; ok {
		return u, nil
	}
	return users.User{}, fmt.Errorf("not found")
}

func TestAuthenticatePassword_ContinuationOnlyAfterValidPassword(t *testing.T) {
	setupRecaptcha(t)
	prevCost := utils.BcryptCost
	utils.BcryptCost = 4
	t.Cleanup(func() { utils.BcryptCost = prevCost })
	if err := utils.SetInvalidPasswordHash(); err != nil {
		t.Fatal(err)
	}
	hash, err := utils.HashPwd("correct-password")
	if err != nil {
		t.Fatal(err)
	}
	u := users.User{ID: 7, LoginMethod: users.LoginMethodPassword}
	u.Username = "alice"
	u.Password = hash
	u.RequirePasswordChange = true // forces a second request (required password change)
	svc := New(fakeUsers{byName: map[string]users.User{"alice": u}})
	users.SetUsernameToID(func(name string) (uint64, error) {
		if name == "alice" {
			return 7, nil
		}
		return 0, errors.ErrNotExist
	})
	t.Cleanup(func() { users.SetUsernameToID(nil) })

	withPwd := func(token, pwd string) *http.Request {
		r := req("alice", token, "203.0.113.9:1000")
		r.Header.Set("X-Password", pwd)
		return r
	}

	// Wrong password: token is spent and must not become reusable.
	if _, err := svc.AuthenticatePassword(withPwd("good-6", "wrong"), false, false); err == nil {
		t.Fatal("wrong password must fail")
	}
	if _, err := svc.AuthenticatePassword(withPwd("good-6", "wrong-again"), false, false); err != errors.ErrUnauthorized {
		t.Fatalf("token used with a wrong password must not be reusable, got %v", err)
	}

	// Correct password: login stops at the required password change...
	if _, err := svc.AuthenticatePassword(withPwd("good-7", "correct-password"), false, false); err != errors.ErrPasswordChangeRequired {
		t.Fatalf("expected ErrPasswordChangeRequired, got %v", err)
	}
	// ...and the change-required request can continue with the same token.
	if _, err := svc.AuthenticatePassword(withPwd("good-7", "correct-password"), false, true); err != nil {
		t.Fatalf("change-required continuation should pass, got %v", err)
	}
}
