package css

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// cssSpace is what CSS treats as whitespace. Trimming anything wider would emit
// text that differs from what scan checked.
const cssSpace = " \t\r\n\f"

// Diagnostic describes a validation failure.
type Diagnostic struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func (d Diagnostic) Error() string {
	if d.Line <= 0 {
		return d.Message
	}
	return fmt.Sprintf("line %d:%d: %s", d.Line, d.Column, d.Message)
}

// Options sets what the author of a theme is trusted with.
type Options struct {
	// AllowURLs permits url() with https URLs. Set it only for admin authors
	AllowURLs bool
}

// Result is the re-serialized CSS from Compile.
type Result struct {
	CSS         string
	Diagnostics []Diagnostic
	RuleCount   int
	SourceBytes int
	OutputBytes int
}

// Compile checks source against the theme blocklist and returns it without
// comments with consistent formatting.
func Compile(source string, opts Options) (Result, error) {
	res := Result{SourceBytes: len(source)}
	if !utf8.ValidString(source) {
		return res, Diagnostic{Message: "source is not valid UTF-8"}
	}
	if len(source) > MaxSourceBytes {
		return res, Diagnostic{Message: fmt.Sprintf("source exceeds %d bytes", MaxSourceBytes)}
	}
	scanned, err := scan(source, opts)
	if err != nil {
		return res, err
	}
	p := parser{s: scanned}
	if err = p.block(0); err != nil {
		return res, err
	}
	if p.rules == 0 {
		return res, Diagnostic{Message: "theme CSS must contain at least one rule"}
	}
	out := strings.TrimSuffix(p.out.String(), "\n")
	if len(out) > MaxCompiledBytes {
		return res, Diagnostic{Message: fmt.Sprintf("compiled CSS exceeds %d bytes", MaxCompiledBytes)}
	}
	res.CSS = out
	res.RuleCount = p.rules
	res.OutputBytes = len(out)
	return res, nil
}

// parser splits scanned CSS into rules and declarations. scan has already
// checked that strings are closed and brackets are balanced.
type parser struct {
	s     string
	i     int
	rules int
	out   strings.Builder
}

func (p *parser) err(at int, msg string) Diagnostic {
	return diagnosticAt(p.s, at, msg)
}

// diagnosticAt reports msg at the line and byte column of offset at in src
func diagnosticAt(src string, at int, msg string) Diagnostic {
	line := 1 + strings.Count(src[:at], "\n")
	column := at - strings.LastIndexByte(src[:at], '\n')
	return Diagnostic{Line: line, Column: column, Message: msg}
}

// next returns the text up to the following ';', '{' or '}' that is outside
// strings and parentheses, and that terminator (0 at the end of the input)
func (p *parser) next() (string, byte) {
	start, nesting := p.i, 0
	for ; p.i < len(p.s); p.i++ {
		switch c := p.s[p.i]; c {
		case '"', '\'':
			end, _ := stringEnd(p.s, p.i)
			p.i = end
		case '(', '[':
			nesting++
		case ')', ']':
			nesting--
		case ';', '{', '}':
			if nesting == 0 {
				text := p.s[start:p.i]
				p.i++
				return text, c
			}
		}
	}
	return p.s[start:], 0
}

// block writes the rules and declarations of one level, up to its closing '}'
func (p *parser) block(depth int) error {
	indent := strings.Repeat("  ", depth)
	for {
		start := p.i
		raw, end := p.next()
		text := strings.Trim(raw, cssSpace)
		at := start + len(raw) - len(strings.TrimLeft(raw, cssSpace))
		if end == '{' {
			if text == "" {
				return p.err(at, "expected a selector")
			}
			if strings.HasPrefix(text, "--") {
				return p.err(at, "{} blocks are not allowed in custom properties")
			}
			if depth >= MaxDepth {
				return p.err(at, "rules are nested too deeply")
			}
			p.rules++
			if p.rules > MaxRules {
				return p.err(at, fmt.Sprintf("too many rules (max %d)", MaxRules))
			}
			p.out.WriteString(indent)
			p.out.WriteString(text)
			p.out.WriteString(" {\n")
			if err := p.block(depth + 1); err != nil {
				return err
			}
			p.out.WriteString(indent)
			p.out.WriteString("}\n")
			continue
		}
		if text != "" {
			decl, msg := statement(text, depth)
			if msg != "" {
				return p.err(at, msg)
			}
			p.out.WriteString(indent)
			p.out.WriteString(decl)
			p.out.WriteString(";\n")
		}
		if end != ';' {
			return nil
		}
	}
}

// statement checks a declaration, or an at-rule that has no block
func statement(text string, depth int) (string, string) {
	if strings.HasPrefix(text, "@") {
		return text, ""
	}
	name, value, ok := strings.Cut(text, ":")
	name = strings.Trim(name, cssSpace)
	value = strings.Trim(value, cssSpace)
	if depth == 0 || !ok || name == "" || identEnd(name, 0) != len(name) {
		return "", "expected a rule or a declaration"
	}
	if !strings.HasPrefix(name, "--") {
		name = strings.ToLower(name)
		if _, blocked := blockedProperties[name]; blocked {
			return "", "property is not allowed: " + name
		}
		if value == "" {
			return "", "empty property value"
		}
	}
	return name + ": " + value, ""
}
