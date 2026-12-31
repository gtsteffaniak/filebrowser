package css

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// scan removes comments and rejects anything that a browser could read differently or that is on the blocklist.
func scan(src string, opts Options) (string, error) {
	var out strings.Builder
	var brackets []byte
	fail := func(at int, msg string) (string, error) {
		return "", diagnosticAt(src, at, msg)
	}
	if i := strings.Index(src, "</"); i >= 0 {
		return fail(i, `"</" is not allowed`)
	}
	if i := strings.Index(src, "<!"); i >= 0 {
		return fail(i, `"<!" is not allowed`)
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		// isIdentByte would read these as part of a name
		if c >= utf8.RuneSelf {
			if r, _ := utf8.DecodeRuneInString(src[i:]); unicode.IsSpace(r) {
				return fail(i, "non-ASCII whitespace is only allowed inside strings and comments")
			}
		}
		switch c {
		case 0:
			return fail(i, "NUL bytes are not allowed")
		case '\\':
			return fail(i, "escapes are only allowed inside strings")
		case '/':
			if i+1 < len(src) && src[i+1] == '*' {
				end := strings.Index(src[i+2:], "*/")
				if end < 0 {
					return fail(i, "unclosed comment")
				}
				comment := src[i : i+end+4]
				newlines := strings.Count(comment, "\n")
				out.WriteByte(' ')
				out.WriteString(strings.Repeat("\n", newlines))
				i += len(comment) - 1
				continue
			}
		case '"', '\'':
			end, err := stringEnd(src, i)
			if err != "" {
				return fail(i, err)
			}
			out.WriteString(src[i : end+1])
			i = end
			continue
		case '@':
			name := strings.ToLower(src[i+1 : identEnd(src, i+1)])
			if _, blocked := blockedAtRules[name]; blocked {
				return fail(i, "at-rule is not allowed: @"+name)
			}
		case '(':
			start := len(out.String())
			written := out.String()
			for start > 0 && isIdentByte(written[start-1]) {
				start--
			}
			name := strings.ToLower(written[start:])
			nameAt := i - len(written[start:])
			if _, blocked := blockedFunctions[name]; blocked {
				return fail(nameAt, "function is not allowed: "+name+"()")
			}
			if name == "url" {
				url, end, err := urlArgument(src, i+1, opts)
				if err != "" {
					return fail(nameAt, err)
				}
				out.WriteString(`("`)
				out.WriteString(url)
				out.WriteString(`")`)
				i = end
				continue
			}
			brackets = append(brackets, ')')
		case '[':
			brackets = append(brackets, ']')
		case '{':
			brackets = append(brackets, '}')
		case ')', ']', '}':
			if len(brackets) == 0 || brackets[len(brackets)-1] != c {
				return fail(i, "unbalanced '"+string(c)+"'")
			}
			brackets = brackets[:len(brackets)-1]
		}
		out.WriteByte(c)
	}
	if len(brackets) > 0 {
		return fail(len(src), "missing '"+string(brackets[len(brackets)-1])+"'")
	}
	return out.String(), nil
}

// StripComments removes comments, leaving strings untouched.
func StripComments(src string) string {
	var out strings.Builder
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '"', '\'':
			if end, err := stringEnd(src, i); err == "" {
				out.WriteString(src[i : end+1])
				i = end
				continue
			}
		case '/':
			if strings.HasPrefix(src[i:], "/*") {
				end := strings.Index(src[i+2:], "*/")
				if end < 0 {
					return out.String()
				}
				i += end + 3
				continue
			}
		}
		out.WriteByte(src[i])
	}
	return out.String()
}

// stringEnd returns the index of the quote closing the string opened at start.
func stringEnd(src string, start int) (int, string) {
	quote := src[start]
	for i := start + 1; i < len(src); i++ {
		switch src[i] {
		case quote:
			return i, ""
		case '\n', '\r', '\f':
			// Browsers end the string here and read what follows as CSS.
			return 0, "strings cannot contain line breaks"
		case 0:
			return 0, "NUL bytes are not allowed"
		case '\\':
			i++
			if i < len(src) && (src[i] == '\n' || src[i] == '\r' || src[i] == '\f') {
				return 0, "escaped line breaks are not allowed"
			}
		}
	}
	return 0, "unclosed string"
}

// urlArgument reads `"https://…")` starting just after "url(". It returns the
// URL and the index of the closing parenthesis.
func urlArgument(src string, i int, opts Options) (string, int, string) {
	const invalid = `url() must contain a quoted https URL, as in url("https://example.com/a.jpg")`
	if !opts.AllowURLs {
		return "", 0, "url() is only allowed in themes written by admins"
	}
	skipSpace := func() {
		for i < len(src) && strings.IndexByte(" \t\r\n", src[i]) >= 0 {
			i++
		}
	}
	skipSpace()
	if i >= len(src) || (src[i] != '"' && src[i] != '\'') {
		return "", 0, invalid
	}
	end, err := stringEnd(src, i)
	if err != "" {
		return "", 0, err
	}
	url := src[i+1 : end]
	if !strings.HasPrefix(strings.ToLower(url), "https://") || strings.ContainsAny(url, "\"'\\ \t<>") {
		return "", 0, invalid
	}
	i = end + 1
	skipSpace()
	if i >= len(src) || src[i] != ')' {
		return "", 0, invalid
	}
	return url, i, ""
}

func identEnd(src string, i int) int {
	for i < len(src) && isIdentByte(src[i]) {
		i++
	}
	return i
}

func isIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= 0x80 ||
		(c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
