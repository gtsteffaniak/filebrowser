package themes

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	MinNameRunes = 1
	MaxNameRunes = 64
)

var reservedNameKeys = map[string]struct{}{
	"default": {}, "alternative": {}, "system": {}, "private": {},
	"none": {}, "reset": {}, "halloween": {},
}

func ValidateName(name string) (trimmed string, key string, err error) {
	trimmed = strings.TrimSpace(name)
	if trimmed == "" {
		return "", "", fmt.Errorf("theme name is required")
	}
	if !utf8.ValidString(trimmed) {
		return "", "", fmt.Errorf("theme name is not valid UTF-8")
	}
	n := utf8.RuneCountInString(trimmed)
	if n < MinNameRunes || n > MaxNameRunes {
		return "", "", fmt.Errorf("theme name must be 1–64 characters")
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || isBidiOverride(r) {
			return "", "", fmt.Errorf("theme name contains disallowed characters")
		}
	}
	key = NameKey(trimmed)
	if key == "" {
		return "", "", fmt.Errorf("theme name is invalid")
	}
	if _, ok := reservedNameKeys[key]; ok {
		return "", "", fmt.Errorf("theme name is reserved")
	}
	return trimmed, key, nil
}

func NameKey(name string) string {
	s := strings.TrimSpace(name)
	s = norm.NFKC.String(s)
	return strings.ToLower(s)
}

func isBidiOverride(r rune) bool {
	switch r {
	case '\u202A', '\u202B', '\u202C', '\u202D', '\u202E',
		'\u2066', '\u2067', '\u2068', '\u2069':
		return true
	default:
		return false
	}
}

func IsReservedNameKey(key string) bool {
	_, ok := reservedNameKeys[key]
	return ok
}
