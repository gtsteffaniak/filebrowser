package css

import "strings"

// blockedTypeSelectors rejects element selectors that should never be styled by
// user-authored themes. Class, ID, and other valid identifier selectors are
// allowed; safety is enforced by the parser, construct blocklist, escape checks,
// and property/value validation in compile.go.
var blockedTypeSelectors = map[string]struct{}{
	"script":   {},
	"style":    {},
	"head":     {},
	"meta":     {},
	"link":     {},
	"title":    {},
	"iframe":   {},
	"object":   {},
	"embed":    {},
	"template": {},
}

var allowedPseudos = map[string]struct{}{
	":hover": {}, ":focus": {}, ":focus-visible": {}, ":disabled": {},
	":last-child": {}, ":first-child": {}, ":root": {},
}

// forbiddenConstructs are substrings that must not appear anywhere in theme CSS,
// including inside property values (checked case-insensitively after comment strip).
var forbiddenConstructs = []string{
	"@import", "@font-face", "@keyframes", "@charset", "@namespace",
	"@supports", "@layer", "@page", "@document", "@-moz-document",
	"url(", "image(", "image-set(", "cross-fade(", "element(", "src(",
	"expression(", "behavior:", "-moz-binding", "javascript:",
	"vbscript:", "data:", "</style", "<script", "attr(",
	"counter(", "counters(",
}

func isBlockedType(name string) bool {
	_, blocked := blockedTypeSelectors[strings.ToLower(name)]
	return blocked
}

func isAllowedPseudo(name string) bool {
	_, ok := allowedPseudos[strings.ToLower(name)]
	return ok
}