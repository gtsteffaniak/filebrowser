package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

const (
	oidcPendingCookieName   = "filebrowser_oidc_pending"
	maxOidcPendingAttempts  = 8
	oidcPendingPayloadVer   = 1
)

type oidcPendingAttempt struct {
	State    string `json:"s"`
	Redirect string `json:"r,omitempty"`
}

type oidcPendingPayload struct {
	V        int                  `json:"v"`
	Attempts []oidcPendingAttempt `json:"a"`
}

func oidcPendingSigningKey() []byte {
	return []byte(settings.Config.Auth.Key)
}

func parseOidcPendingCookie(r *http.Request) ([]oidcPendingAttempt, bool) {
	if settings.Config.Auth.Key == "" {
		return nil, false
	}
	c, err := r.Cookie(oidcPendingCookieName)
	if err != nil {
		return nil, false
	}
	payload, ok := utils.VerifyHMACSHA256Base64URL(oidcPendingSigningKey(), c.Value)
	if !ok {
		return nil, false
	}
	var jar oidcPendingPayload
	if err := json.Unmarshal(payload, &jar); err != nil || jar.V != oidcPendingPayloadVer {
		return nil, false
	}
	out := make([]oidcPendingAttempt, 0, len(jar.Attempts))
	for _, attempt := range jar.Attempts {
		if len(attempt.State) != oidcStateHexLength {
			continue
		}
		out = append(out, attempt)
	}
	return out, true
}

func signOidcPendingAttempts(attempts []oidcPendingAttempt) (string, error) {
	jar := oidcPendingPayload{V: oidcPendingPayloadVer, Attempts: attempts}
	raw, err := json.Marshal(jar)
	if err != nil {
		return "", err
	}
	return utils.SignHMACSHA256Base64URL(oidcPendingSigningKey(), raw), nil
}

func setOidcPendingCookie(w http.ResponseWriter, r *http.Request, attempts []oidcPendingAttempt) {
	if len(attempts) == 0 {
		http.SetCookie(w, oidcFlowCookie(r, oidcPendingCookieName, "", -1))
		return
	}
	signed, err := signOidcPendingAttempts(attempts)
	if err != nil {
		return
	}
	http.SetCookie(w, oidcFlowCookie(r, oidcPendingCookieName, signed, oidcFlowCookieMaxAge))
}

func appendOidcPendingAttempt(w http.ResponseWriter, r *http.Request, state, redirect string) {
	attempts, _ := parseOidcPendingCookie(r)
	attempts = append(attempts, oidcPendingAttempt{State: state, Redirect: redirect})
	if len(attempts) > maxOidcPendingAttempts {
		attempts = attempts[len(attempts)-maxOidcPendingAttempts:]
	}
	setOidcPendingCookie(w, r, attempts)
	expireLegacyPerAttemptOidcCookies(w, r)
}

func consumeOidcPendingState(r *http.Request, w http.ResponseWriter, state string) (redirect string, ok bool) {
	attempts, parsed := parseOidcPendingCookie(r)
	if !parsed {
		return "", false
	}
	remaining := make([]oidcPendingAttempt, 0, len(attempts))
	for _, attempt := range attempts {
		if attempt.State == state {
			ok = true
			redirect = attempt.Redirect
			continue
		}
		remaining = append(remaining, attempt)
	}
	if !ok {
		return "", false
	}
	setOidcPendingCookie(w, r, remaining)
	return redirect, true
}

func expireLegacyPerAttemptOidcCookies(w http.ResponseWriter, r *http.Request) {
	statePrefix := oidcStateCookieName + "_"
	redirectPrefix := oidcRedirectCookieName + "_"
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, statePrefix) || strings.HasPrefix(c.Name, redirectPrefix) {
			http.SetCookie(w, oidcFlowCookie(r, c.Name, "", -1))
		}
	}
}

func expirePerAttemptOidcCookiesForState(w http.ResponseWriter, r *http.Request, state string) {
	http.SetCookie(w, oidcFlowCookie(r, attemptCookieName(oidcStateCookieName, state), "", -1))
	http.SetCookie(w, oidcFlowCookie(r, attemptCookieName(oidcRedirectCookieName, state), "", -1))
}