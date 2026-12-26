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
	// When set, each call signals started and blocks until release is closed.
	started chan struct{}
	release chan struct{}
}

func (f *fakeSiteverify) handler(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt32(&f.calls, 1)
	if f.started != nil {
		f.started <- struct{}{}
		select {
		case <-f.release:
		case <-time.After(5 * time.Second):
		}
	}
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
	recaptchaJoinHook = nil
	recaptchaMu.Lock()
	recaptchaContinuations = map[string]time.Time{}
	recaptchaConsumed = map[string]time.Time{}
	recaptchaInFlight = map[string]*recaptchaCall{}
	recaptchaMu.Unlock()
	t.Cleanup(func() {
		srv.Close()
		settings.Config.Auth.Methods.PasswordAuth.Recaptcha = prevRC
		recaptchaVerifyEndpoint = prevEndpoint
		recaptchaJoinHook = nil
	})
	return f
}

// vr and rem adapt the internal API for tests.
func vr(r *http.Request, username string) error {
	_, err := verifyRecaptcha(r, username)
	return err
}

func rem(r *http.Request, username string) {
	rememberRecaptchaContinuation(r, username, time.Now().Add(recaptchaContinuationWindow))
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
	if err := vr(req("admin", "", ""), "admin"); err != nil {
		t.Fatalf("expected nil when recaptcha is not configured, got %v", err)
	}
}

func TestVerifyRecaptcha_MissingAndInvalidToken(t *testing.T) {
	f := setupRecaptcha(t)
	if err := vr(req("admin", "", ""), "admin"); err == nil {
		t.Fatal("expected error for missing token")
	}
	if atomic.LoadInt32(&f.calls) != 0 {
		t.Fatal("verification endpoint must not be called without a token")
	}
	if err := vr(req("admin", "bad-token", ""), "admin"); err == nil || err == ErrRecaptchaUnavailable {
		t.Fatalf("expected rejection for invalid token, got %v", err)
	}
}

func TestVerifyRecaptcha_NoReuseWithoutContinuation(t *testing.T) {
	setupRecaptcha(t)
	if err := vr(req("admin", "good-1", ""), "admin"); err != nil {
		t.Fatalf("first use should pass, got %v", err)
	}
	// e.g. the password was wrong: no continuation was stored, the token is spent.
	if err := vr(req("admin", "good-1", ""), "admin"); err == nil {
		t.Fatal("reusing a token without a continuation must fail")
	}
}

func TestVerifyRecaptcha_ContinuationIsScoped(t *testing.T) {
	f := setupRecaptcha(t)
	r := req("admin", "good-2", "203.0.113.5:1234")
	if err := vr(r, "admin"); err != nil {
		t.Fatalf("first use should pass, got %v", err)
	}
	rem(r, "admin")

	if err := vr(req("admin", "good-2", "203.0.113.5:4321"), "admin"); err != nil {
		t.Fatalf("same token, user and IP should continue, got %v", err)
	}
	if err := vr(req("other", "good-2", "203.0.113.5:1234"), "other"); err == nil {
		t.Fatal("continuation must not apply to a different username")
	}
	if err := vr(req("admin", "good-2", "198.51.100.7:1234"), "admin"); err == nil {
		t.Fatal("continuation must not apply to a different client IP")
	}
	ConsumeRecaptchaContinuation(req("admin", "good-2", "203.0.113.5:1234"))
	before := atomic.LoadInt32(&f.calls)
	if err := vr(req("admin", "good-2", "203.0.113.5:1234"), "admin"); err == nil {
		t.Fatal("consumed continuation must not be reusable")
	}
	if atomic.LoadInt32(&f.calls) != before+1 {
		t.Fatal("after consumption the token must go back to siteverify")
	}
}

func TestVerifyRecaptcha_ContinuationExpires(t *testing.T) {
	setupRecaptcha(t)
	r := req("admin", "good-3", "")
	if err := vr(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rem(r, "admin")
	recaptchaMu.Lock()
	for k := range recaptchaContinuations {
		recaptchaContinuations[k] = time.Now().Add(-time.Second)
	}
	recaptchaMu.Unlock()
	if err := vr(req("admin", "good-3", ""), "admin"); err == nil {
		t.Fatal("expired continuation must not be accepted")
	}
}

func TestVerifyRecaptcha_OutageIsUnavailable(t *testing.T) {
	setupRecaptcha(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	recaptchaVerifyEndpoint = down.URL
	if err := vr(req("admin", "good-4", ""), "admin"); err != ErrRecaptchaUnavailable {
		t.Fatalf("expected ErrRecaptchaUnavailable for 500, got %v", err)
	}
	down.Close()
	if err := vr(req("admin", "good-4", ""), "admin"); err != ErrRecaptchaUnavailable {
		t.Fatalf("expected ErrRecaptchaUnavailable for unreachable endpoint, got %v", err)
	}
}

func TestVerifyRecaptcha_ConcurrentFirstUseSharesResult(t *testing.T) {
	f := setupRecaptcha(t)
	first := startInFlight(t, f, "admin", "good-5", "", "pw")
	const dups = 4
	joined := make(chan struct{}, dups)
	recaptchaJoinHook = func() { joined <- struct{}{} }
	errs := make(chan error, dups)
	for i := 0; i < dups; i++ {
		go func() {
			r := req("admin", "good-5", "")
			r.Header.Set("X-Password", "pw")
			errs <- vr(r, "admin")
		}()
	}
	for i := 0; i < dups; i++ {
		select {
		case <-joined:
		case <-time.After(5 * time.Second):
			t.Fatal("duplicates did not join the in-flight verification")
		}
	}
	close(f.release)
	if err := <-first; err != nil {
		t.Fatalf("first request: expected success, got %v", err)
	}
	for i := 0; i < dups; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("duplicate %d: expected shared success, got %v", i, err)
		}
	}
	if n := atomic.LoadInt32(&f.calls); n != 1 {
		t.Fatalf("expected a single siteverify call, got %d", n)
	}
}

// startInFlight begins a verification for (user, token, IP, password) and waits until the
// fake endpoint has received it, so the call is guaranteed to be in flight.
func startInFlight(t *testing.T, f *fakeSiteverify, user, token, addr, pwd string) <-chan error {
	t.Helper()
	f.started = make(chan struct{}, 4)
	f.release = make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-f.release:
		default:
			close(f.release)
		}
	})
	done := make(chan error, 1)
	go func() {
		r := req(user, token, addr)
		r.Header.Set("X-Password", pwd)
		done <- vr(r, user)
	}()
	select {
	case <-f.started:
	case <-time.After(5 * time.Second):
		t.Fatal("verification did not reach the endpoint")
	}
	return done
}

func TestVerifyRecaptcha_ConcurrentDifferentAttemptRejected(t *testing.T) {
	f := setupRecaptcha(t)
	first := startInFlight(t, f, "alice", "good-8", "203.0.113.1:1", "pw-1")

	other := func(user, addr, pwd string) error {
		r := req(user, "good-8", addr)
		r.Header.Set("X-Password", pwd)
		return vr(r, user)
	}
	if err := other("bob", "203.0.113.1:1", "pw-1"); err == nil {
		t.Fatal("a different username must not share an in-flight verification")
	}
	if err := other("alice", "198.51.100.2:1", "pw-1"); err == nil {
		t.Fatal("a different client IP must not share an in-flight verification")
	}
	if err := other("alice", "203.0.113.1:1", "pw-2"); err == nil {
		t.Fatal("a different password must not share an in-flight verification")
	}

	// An exact duplicate shares the result.
	joined := make(chan struct{}, 1)
	recaptchaJoinHook = func() { joined <- struct{}{} }
	dup := make(chan error, 1)
	go func() { dup <- other("alice", "203.0.113.1:2", "pw-1") }()
	select {
	case <-joined:
	case <-time.After(5 * time.Second):
		t.Fatal("duplicate did not join the in-flight verification")
	}
	close(f.release)
	if err := <-first; err != nil {
		t.Fatalf("original attempt should pass, got %v", err)
	}
	select {
	case err := <-dup:
		if err != nil {
			t.Fatalf("exact duplicate should share the result, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("duplicate did not finish")
	}
	if n := atomic.LoadInt32(&f.calls); n != 1 {
		t.Fatalf("expected a single siteverify call, got %d", n)
	}
}

// fakeClock replaces recaptchaNow for the duration of a test.
func fakeClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Now()
	prev := recaptchaNow
	recaptchaNow = func() time.Time { return now }
	t.Cleanup(func() { recaptchaNow = prev })
	return &now
}

func TestRememberRecaptchaContinuation_DeadlineCrossingDoesNotRenew(t *testing.T) {
	setupRecaptcha(t)
	now := fakeClock(t)
	r := req("admin", "good-12", "")
	deadline, err := verifyRecaptcha(r, "admin")
	if err != nil {
		t.Fatal(err)
	}
	rememberRecaptchaContinuation(r, "admin", deadline)
	key := continuationKey(r, "admin")
	// A retry passes verifyRecaptcha through the continuation and gets the original deadline...
	got, err := verifyRecaptcha(req("admin", "good-12", ""), "admin")
	if err != nil || !got.Equal(deadline) {
		t.Fatalf("expected continuation hit with original deadline, got %v %v", got, err)
	}
	// ...and its password check finishes after the expiry.
	*now = deadline.Add(time.Second)
	rememberRecaptchaContinuation(req("admin", "good-12", ""), "admin", got)
	recaptchaMu.Lock()
	exp, exists := recaptchaContinuations[key]
	recaptchaMu.Unlock()
	if exists && !exp.Equal(deadline) {
		t.Fatalf("a retry crossing the expiry must not renew the continuation: got %v, want %v", exp, deadline)
	}
	if err := vr(req("admin", "good-12", ""), "admin"); err == nil {
		t.Fatal("token must not be accepted after the continuation expired")
	}
}

func TestPreverifyRecaptcha_SharedWithinSubmission(t *testing.T) {
	f := setupRecaptcha(t)
	if _, err := PreverifyRecaptcha(req("alice", "", "")); err == nil {
		t.Fatal("missing token must be rejected before any credential backend runs")
	}
	if _, err := PreverifyRecaptcha(req("alice", "bad-1", "")); err == nil {
		t.Fatal("invalid token must be rejected")
	}
	r := req("alice", "good-13", "203.0.113.9:1000")
	verified, err := PreverifyRecaptcha(r)
	if err != nil {
		t.Fatal(err)
	}
	calls := atomic.LoadInt32(&f.calls)
	// The password fallback of the same submission reuses the result...
	if err := vr(verified, "alice"); err != nil {
		t.Fatalf("same submission should reuse the verification, got %v", err)
	}
	if n := atomic.LoadInt32(&f.calls); n != calls {
		t.Fatalf("siteverify must not be called again, got %d calls (was %d)", n, calls)
	}
	// ...but only for the username it was verified for, and not for other requests.
	if err := vr(verified, "bob"); err == nil {
		t.Fatal("verification must not apply to another username")
	}
	if err := vr(req("alice", "good-13", "203.0.113.9:1000"), "alice"); err == nil {
		t.Fatal("verification must not carry over to a new request")
	}
}

func TestPreverifyRecaptcha_OutageIsUnavailable(t *testing.T) {
	setupRecaptcha(t)
	recaptchaVerifyEndpoint = "http://127.0.0.1:1/unreachable"
	if _, err := PreverifyRecaptcha(req("alice", "good-14", "")); err != ErrRecaptchaUnavailable {
		t.Fatalf("expected ErrRecaptchaUnavailable, got %v", err)
	}
}

func TestConsumeRecaptchaContinuationKey_UsesStoredKey(t *testing.T) {
	setupRecaptcha(t)
	begin := req("admin", "good-15", "203.0.113.9:1000")
	if err := vr(begin, "admin"); err != nil {
		t.Fatal(err)
	}
	rem(begin, "admin")
	// Key stored with the passkey session at begin-login.
	key := RecaptchaContinuationKey(begin)
	if key == "" {
		t.Fatal("expected a continuation key")
	}
	// finish-login carries no username or token: consuming by request is a no-op...
	ConsumeRecaptchaContinuation(req("", "", "203.0.113.9:1000"))
	if err := vr(req("admin", "good-15", "203.0.113.9:1000"), "admin"); err != nil {
		t.Fatalf("continuation should still be alive, got %v", err)
	}
	// ...while the stored key ends it.
	ConsumeRecaptchaContinuationKey(key)
	if err := vr(req("admin", "good-15", "203.0.113.9:1000"), "admin"); err == nil {
		t.Fatal("continuation must end once the passkey login completed")
	}
	ConsumeRecaptchaContinuationKey("") // no-op
}

func TestRememberRecaptchaContinuation_KeepsOriginalExpiry(t *testing.T) {
	setupRecaptcha(t)
	r := req("admin", "good-9", "")
	if err := vr(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rem(r, "admin")
	key := continuationKey(r, "admin")
	recaptchaMu.Lock()
	original := time.Now().Add(30 * time.Second)
	recaptchaContinuations[key] = original
	recaptchaMu.Unlock()
	rem(req("admin", "good-9", ""), "admin") // retry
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
	if err := vr(r, "admin"); err != nil {
		t.Fatal(err)
	}
	rem(r, "admin")
	ConsumeRecaptchaContinuation(req("admin", "good-10", "")) // login completed
	rem(req("admin", "good-10", ""), "admin")                 // late password check
	recaptchaMu.Lock()
	_, exists := recaptchaContinuations[continuationKey(r, "admin")]
	recaptchaMu.Unlock()
	if exists {
		t.Fatal("a consumed continuation must not be recreated")
	}
	if err := vr(req("admin", "good-10", ""), "admin"); err == nil {
		t.Fatal("token must not be accepted after the login completed")
	}
}

func TestPreverifyRecaptcha_UsesQueryUsername(t *testing.T) {
	setupRecaptcha(t)
	if _, err := PreverifyRecaptcha(req("admin", "", "")); err == nil {
		t.Fatal("missing token must be rejected")
	}
	r := req("admin", "good-11", "")
	if _, err := PreverifyRecaptcha(r); err != nil {
		t.Fatalf("valid token should pass, got %v", err)
	}
	rem(r, "admin")
	if _, err := PreverifyRecaptcha(req("admin", "good-11", "")); err != nil {
		t.Fatalf("continuation should apply to the passkey begin step, got %v", err)
	}
}

func TestRememberRecaptchaContinuation_AfterPreverify(t *testing.T) {
	setupRecaptcha(t)
	now := fakeClock(t)
	// Without preverification nothing is stored.
	RememberRecaptchaContinuation(req("admin", "good-17", ""))
	recaptchaMu.Lock()
	n := len(recaptchaContinuations)
	recaptchaMu.Unlock()
	if n != 0 {
		t.Fatal("a request that was not preverified must not create a continuation")
	}
	// Direct passkey begin (or LDAP): verified, then the credentials were accepted later.
	verified, err := PreverifyRecaptcha(req("admin", "good-18", ""))
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	RememberRecaptchaContinuation(verified)
	key := continuationKey(verified, "admin")
	recaptchaMu.Lock()
	exp, ok := recaptchaContinuations[key]
	recaptchaMu.Unlock()
	if !ok {
		t.Fatal("expected a continuation after the credentials were accepted")
	}
	if want := now.Add(recaptchaContinuationWindow - time.Minute); !exp.Equal(want) {
		t.Fatalf("continuation must keep the verification deadline: got %v, want %v", exp, want)
	}
	// A retry of the same step (e.g. after a cancelled passkey prompt) is accepted.
	if _, err := PreverifyRecaptcha(req("admin", "good-18", "")); err != nil {
		t.Fatalf("retry should use the continuation, got %v", err)
	}
	// Past the deadline it is gone.
	*now = exp.Add(time.Second)
	if _, err := PreverifyRecaptcha(req("admin", "good-18", "")); err == nil {
		t.Fatal("continuation must expire at the original deadline")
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

func TestAuthenticatePassword_UsesPreverifiedRecaptcha(t *testing.T) {
	f := setupRecaptcha(t)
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
	u := users.User{ID: 8, LoginMethod: users.LoginMethodPassword}
	u.Username = "carol"
	u.Password = hash
	svc := New(fakeUsers{byName: map[string]users.User{"carol": u}})
	users.SetUsernameToID(func(name string) (uint64, error) {
		if name == "carol" {
			return 8, nil
		}
		return 0, errors.ErrNotExist
	})
	t.Cleanup(func() { users.SetUsernameToID(nil) })

	// LDAP is tried first and fails; the password fallback must accept the same submission.
	r := req("carol", "good-16", "203.0.113.9:1000")
	r.Header.Set("X-Password", "correct-password")
	verified, err := PreverifyRecaptcha(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticatePassword(verified, false, false); err != nil {
		t.Fatalf("password fallback after a preverified token should pass, got %v", err)
	}
	if n := atomic.LoadInt32(&f.calls); n != 1 {
		t.Fatalf("expected a single siteverify call, got %d", n)
	}
}
