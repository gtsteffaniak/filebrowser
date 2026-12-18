package web

import (
	"net/url"
	"strings"
)

// SafeRelativeRedirectPath reports whether raw is a safe in-app path for post-login redirects.
// Only single-leading-slash paths are allowed; protocol-relative, backslash and ASCII control
// character tricks (for example "/\t/evil.example", which browsers normalize to "//evil.example")
// are rejected, both in the raw input and after percent-decoding.
func SafeRelativeRedirectPath(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if hasControlChar(raw) {
		return "", false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		decoded = raw
	}
	if hasControlChar(decoded) {
		return "", false
	}
	decoded = strings.TrimSpace(decoded)
	if decoded == "" {
		return "", false
	}
	if strings.Contains(decoded, "://") {
		return "", false
	}
	if !strings.HasPrefix(decoded, "/") {
		return "", false
	}
	if strings.HasPrefix(decoded, "//") {
		return "", false
	}
	// Any backslash is rejected: http.Redirect cleans dot segments, so "/x/../\\evil.example/"
	// would become Location "/\\evil.example/", which browsers treat as "//evil.example/".
	if strings.Contains(decoded, "\\") {
		return "", false
	}
	return decoded, true
}

// hasControlChar reports whether s contains an ASCII control character (C0 range or DEL).
func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}
