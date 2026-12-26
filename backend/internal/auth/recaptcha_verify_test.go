package auth

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupRecaptchaTest(t *testing.T, accept string) *int32 {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("secret") == "test-secret" && r.Form.Get("response") == accept {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	prevRC := settings.Config.Auth.Methods.PasswordAuth.Recaptcha
	prevEndpoint := recaptchaVerifyEndpoint
	settings.Config.Auth.Methods.PasswordAuth.Recaptcha = settings.Recaptcha{
		Host: "https://www.google.com/recaptcha/api.js", Key: "test-key", Secret: "test-secret",
	}
	recaptchaVerifyEndpoint = srv.URL
	recaptchaVerifiedMu.Lock()
	recaptchaVerified = map[string]time.Time{}
	recaptchaVerifiedMu.Unlock()
	t.Cleanup(func() {
		srv.Close()
		settings.Config.Auth.Methods.PasswordAuth.Recaptcha = prevRC
		recaptchaVerifyEndpoint = prevEndpoint
	})
	return &calls
}

func loginRequest(token string) *http.Request {
	u := "/api/auth/login?username=admin"
	if token != "" {
		u += "&recaptcha=" + token
	}
	return httptest.NewRequest(http.MethodPost, u, nil)
}

func TestVerifyRecaptcha_DisabledWhenNotConfigured(t *testing.T) {
	prev := settings.Config.Auth.Methods.PasswordAuth.Recaptcha
	settings.Config.Auth.Methods.PasswordAuth.Recaptcha = settings.Recaptcha{}
	defer func() { settings.Config.Auth.Methods.PasswordAuth.Recaptcha = prev }()
	if err := VerifyRecaptcha(loginRequest("")); err != nil {
		t.Fatalf("expected nil when recaptcha is not configured, got %v", err)
	}
}

func TestVerifyRecaptcha_MissingToken(t *testing.T) {
	calls := setupRecaptchaTest(t, "good-token")
	if err := VerifyRecaptcha(loginRequest("")); err == nil {
		t.Fatal("expected error for missing token")
	}
	if atomic.LoadInt32(calls) != 0 {
		t.Fatal("verification endpoint should not be called without a token")
	}
}

func TestVerifyRecaptcha_InvalidToken(t *testing.T) {
	setupRecaptchaTest(t, "good-token")
	if err := VerifyRecaptcha(loginRequest("bad-token")); err == nil {
		t.Fatal("expected error for rejected token")
	}
}

func TestVerifyRecaptcha_ValidTokenAndReuseWindow(t *testing.T) {
	calls := setupRecaptchaTest(t, "good-token")
	if err := VerifyRecaptcha(loginRequest("good-token")); err != nil {
		t.Fatalf("expected valid token to pass, got %v", err)
	}
	// Second request with the same token (TOTP step) must pass without re-verifying.
	if err := VerifyRecaptcha(loginRequest("good-token")); err != nil {
		t.Fatalf("expected reused token to pass within window, got %v", err)
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("expected 1 call to verification endpoint, got %d", n)
	}
}
