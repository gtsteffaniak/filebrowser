package css

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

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

// Result is canonical CSS plus diagnostics from Compile.
type Result struct {
	CSS          string
	Diagnostics  []Diagnostic
	RuleCount    int
	SourceBytes  int
	OutputBytes  int
}

// Compile parses user theme CSS with a safety blocklist (not a property allowlist) and returns canonical CSS.
func Compile(source string) (Result, error) {
	res := Result{SourceBytes: len(source)}
	if !utf8.ValidString(source) {
		return res, Diagnostic{Message: "source is not valid UTF-8"}
	}
	if len(source) > MaxSourceBytes {
		return res, Diagnostic{Message: fmt.Sprintf("source exceeds %d bytes", MaxSourceBytes)}
	}
	stripped, err := stripComments(source)
	if err != nil {
		return res, err
	}
	if err = rejectForbiddenText(stripped); err != nil {
		return res, err
	}
	p := newParser(stripped)
	rules, err := p.parseStylesheet()
	if err != nil {
		return res, err
	}
	if len(rules) == 0 {
		return res, Diagnostic{Message: "theme CSS must contain at least one rule"}
	}
	if len(rules) > MaxRules {
		return res, Diagnostic{Message: fmt.Sprintf("too many rules (max %d)", MaxRules)}
	}
	var b strings.Builder
	for i, rule := range rules {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(rule)
	}
	out := b.String()
	if len(out) > MaxCompiledBytes {
		return res, Diagnostic{Message: fmt.Sprintf("compiled CSS exceeds %d bytes", MaxCompiledBytes)}
	}
	res.CSS = out
	res.RuleCount = len(rules)
	res.OutputBytes = len(out)
	return res, nil
}

func stripComments(src string) (string, error) {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	line, col := 1, 1
	inStr := byte(0)
	for i < len(src) {
		c := src[i]
		if inStr != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				b.WriteByte(src[i+1])
				i += 2
				col += 2
				continue
			}
			if c == inStr {
				inStr = 0
			}
			if c == '\n' {
				line++
				col = 1
			} else {
				col++
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			inStr = c
			b.WriteByte(c)
			i++
			col++
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			col += 2
			closed := false
			for i < len(src) {
				if src[i] == '*' && i+1 < len(src) && src[i+1] == '/' {
					i += 2
					col += 2
					closed = true
					break
				}
				if src[i] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
				i++
			}
			if !closed {
				return "", Diagnostic{Line: line, Column: col, Message: "unclosed comment"}
			}
			b.WriteByte(' ')
			continue
		}
		if c == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		b.WriteByte(c)
		i++
	}
	if inStr != 0 {
		return "", Diagnostic{Message: "unclosed string"}
	}
	return b.String(), nil
}

func rejectForbiddenText(src string) error {
	lower := strings.ToLower(src)
	for _, f := range forbiddenConstructs {
		if strings.Contains(lower, f) {
			return Diagnostic{Message: "forbidden construct: " + strings.TrimRight(f, "(")}
		}
	}
	if strings.Contains(src, "\\") {
		if err := rejectEscapes(src); err != nil {
			return err
		}
	}
	return nil
}

func rejectEscapes(src string) error {
	for i := 0; i < len(src); i++ {
		if src[i] != '\\' {
			continue
		}
		// Allow simple identifier hex escapes that decode to letters/digits/hyphen.
		j := i + 1
		if j >= len(src) {
			return Diagnostic{Message: "dangling escape"}
		}
		if src[j] == '\n' || src[j] == '\r' {
			return Diagnostic{Message: "escaped newline is not allowed"}
		}
	}
	decoded := decodeCSSEscapes(src)
	lower := strings.ToLower(decoded)
	for _, f := range []string{"url(", "@import", "expression(", "javascript:", "</style"} {
		if strings.Contains(lower, f) {
			return Diagnostic{Message: "forbidden construct hidden by escape"}
		}
	}
	return nil
}

func decodeCSSEscapes(src string) string {
	var b strings.Builder
	i := 0
	for i < len(src) {
		if src[i] != '\\' || i+1 >= len(src) {
			b.WriteByte(src[i])
			i++
			continue
		}
		j := i + 1
		hex := 0
		var rv rune
		for j < len(src) && hex < 6 {
			c := src[j]
			var d rune
			switch {
			case c >= '0' && c <= '9':
				d = rune(c - '0')
			case c >= 'a' && c <= 'f':
				d = rune(c - 'a' + 10)
			case c >= 'A' && c <= 'F':
				d = rune(c - 'A' + 10)
			default:
				d = -1
			}
			if d < 0 {
				break
			}
			rv = rv*16 + d
			hex++
			j++
		}
		if hex > 0 {
			if j < len(src) && src[j] == ' ' {
				j++
			}
			if rv == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(rv)
			}
			i = j
			continue
		}
		b.WriteByte(src[i+1])
		i += 2
	}
	return b.String()
}

type parser struct {
	s    string
	i    int
	line int
	col  int
}

func newParser(s string) *parser {
	return &parser{s: s, line: 1, col: 1}
}

func (p *parser) peek() byte {
	if p.i >= len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func (p *parser) adv() byte {
	if p.i >= len(p.s) {
		return 0
	}
	c := p.s[p.i]
	p.i++
	if c == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return c
}

func (p *parser) skipSpace() {
	for {
		c := p.peek()
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			p.adv()
			continue
		}
		break
	}
}

func (p *parser) err(msg string) Diagnostic {
	return Diagnostic{Line: p.line, Column: p.col, Message: msg}
}

func (p *parser) parseStylesheet() ([]string, error) {
	var rules []string
	for {
		p.skipSpace()
		if p.i >= len(p.s) {
			break
		}
		if p.peek() == '@' {
			return nil, p.err("at-rules are not allowed")
		}
		rule, err := p.parseRule()
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func (p *parser) parseRule() (string, error) {
	sels, err := p.parseSelectorList()
	if err != nil {
		return "", err
	}
	p.skipSpace()
	if p.peek() != '{' {
		return "", p.err("expected '{'")
	}
	p.adv()
	decls, err := p.parseDeclarations()
	if err != nil {
		return "", err
	}
	p.skipSpace()
	if p.peek() != '}' {
		return "", p.err("expected '}'")
	}
	p.adv()
	if len(decls) == 0 {
		return "", p.err("rule has no declarations")
	}
	var b strings.Builder
	b.WriteString(strings.Join(sels, ", "))
	b.WriteString(" {\n")
	for _, d := range decls {
		b.WriteString("  ")
		b.WriteString(d)
		b.WriteString(";\n")
	}
	b.WriteString("}")
	return b.String(), nil
}

func (p *parser) parseSelectorList() ([]string, error) {
	var sels []string
	for {
		p.skipSpace()
		sel, err := p.parseSelector()
		if err != nil {
			return nil, err
		}
		sels = append(sels, sel)
		if len(sels) > MaxSelectorsPerRule {
			return nil, p.err("too many selectors in rule")
		}
		p.skipSpace()
		if p.peek() == ',' {
			p.adv()
			continue
		}
		break
	}
	return sels, nil
}

func (p *parser) parseSelector() (string, error) {
	var parts []string
	compounds := 0
	for {
		p.skipSpace()
		c, err := p.parseCompound()
		if err != nil {
			return "", err
		}
		parts = append(parts, c)
		compounds++
		if compounds > MaxCompounds {
			return "", p.err("selector is too complex")
		}
		p.skipSpace()
		next := p.peek()
		if next == '>' {
			p.adv()
			p.skipSpace()
			parts = append(parts, ">")
			continue
		}
		if next == '+' || next == '~' {
			return "", p.err("sibling combinators are not allowed")
		}
		if next == '{' || next == ',' || next == 0 {
			break
		}
		if isIdentStart(next) || next == '.' || next == '#' || next == ':' {
			parts = append(parts, " ")
			continue
		}
		break
	}
	return strings.Join(parts, ""), nil
}

func (p *parser) parseCompound() (string, error) {
	var b strings.Builder
	got := false
	for {
		c := p.peek()
		switch {
		case c == ':':
			pseudo, err := p.parsePseudo()
			if err != nil {
				return "", err
			}
			if !got && pseudo != ":root" {
				return "", p.err("pseudo-class must follow a type, class, or id (except :root)")
			}
			if got && pseudo == ":root" {
				return "", p.err(":root cannot be combined with other selectors")
			}
			b.WriteString(pseudo)
			got = true
		case c == '.':
			p.adv()
			name, err := p.parseIdent()
			if err != nil {
				return "", err
			}
			b.WriteByte('.')
			b.WriteString(name) // Class names are case-sensitive in HTML.
			got = true
		case c == '#':
			p.adv()
			name, err := p.parseIdent()
			if err != nil {
				return "", err
			}
			b.WriteByte('#')
			b.WriteString(strings.ToLower(name))
			got = true
		case c == '*':
			return "", p.err("universal selector is not allowed")
		case c == '[':
			return "", p.err("attribute selectors are not allowed")
		case isIdentStart(c):
			name, err := p.parseIdent()
			if err != nil {
				return "", err
			}
			if isBlockedType(name) {
				return "", p.err("element selector is not allowed: " + name)
			}
			b.WriteString(strings.ToLower(name))
			got = true
		default:
			if !got {
				return "", p.err("expected selector")
			}
			return b.String(), nil
		}
		if b.Len() > 200 {
			return "", p.err("selector is too long")
		}
	}
}

func (p *parser) parsePseudo() (string, error) {
	p.adv()
	if p.peek() == ':' {
		return "", p.err("pseudo-elements are not allowed")
	}
	name, err := p.parseIdent()
	if err != nil {
		return "", err
	}
	if p.peek() == '(' {
		return "", p.err("functional pseudo-classes are not allowed")
	}
	full := ":" + strings.ToLower(name)
	if !isAllowedPseudo(full) {
		return "", p.err("pseudo-class is not allowed: " + full)
	}
	return full, nil
}

func (p *parser) parseIdent() (string, error) {
	if p.peek() == '\\' {
		return "", p.err("escaped identifiers are not allowed")
	}
	if !isIdentStart(p.peek()) {
		return "", p.err("expected identifier")
	}
	start := p.i
	p.adv()
	for isIdentPart(p.peek()) {
		if p.peek() == '\\' {
			return "", p.err("escaped identifiers are not allowed")
		}
		p.adv()
	}
	return p.s[start:p.i], nil
}

func (p *parser) parseDeclarations() ([]string, error) {
	var decls []string
	for {
		p.skipSpace()
		if p.peek() == '}' || p.peek() == 0 {
			break
		}
		if p.peek() == ';' {
			p.adv()
			continue
		}
		d, err := p.parseDeclaration()
		if err != nil {
			return nil, err
		}
		decls = append(decls, d)
		if len(decls) > MaxDeclarations {
			return nil, p.err("too many declarations")
		}
		p.skipSpace()
		if p.peek() == ';' {
			p.adv()
		}
	}
	return decls, nil
}

func (p *parser) parseDeclaration() (string, error) {
	name, err := p.parseIdent()
	if err != nil {
		return "", err
	}
	p.skipSpace()
	if p.peek() != ':' {
		return "", p.err("expected ':'")
	}
	p.adv()
	p.skipSpace()
	valStart := p.i
	depth := 0
	inStr := byte(0)
	for p.i < len(p.s) {
		c := p.peek()
		if inStr != 0 {
			p.adv()
			if c == '\\' && p.i < len(p.s) {
				p.adv()
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inStr = c
			p.adv()
			continue
		}
		if c == '(' {
			depth++
			p.adv()
			continue
		}
		if c == ')' {
			if depth == 0 {
				return "", p.err("unbalanced ')'")
			}
			depth--
			p.adv()
			continue
		}
		if (c == ';' || c == '}') && depth == 0 {
			break
		}
		p.adv()
	}
	if depth != 0 {
		return "", p.err("unbalanced '('")
	}
	rawVal := strings.TrimSpace(p.s[valStart:p.i])
	if rawVal == "" {
		return "", p.err("empty property value")
	}
	val, important, errImp := splitDeclarationImportant(rawVal)
	if errImp != nil {
		return "", p.err(errImp.Error())
	}
	lookupName := strings.ToLower(name)
	canonVal, err2 := compileValue(lookupName, val)
	if err2 != nil {
		return "", p.err(err2.Error())
	}
	outName := lookupName
	if strings.HasPrefix(name, "--") {
		outName = name
	}
	decl := outName + ": " + canonVal
	if important {
		decl += " !important"
	}
	return decl, nil
}

func splitDeclarationImportant(raw string) (value string, important bool, err error) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	const suffix = "!important"
	if !strings.HasSuffix(lower, suffix) {
		return trimmed, false, nil
	}
	value = strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
	if value == "" {
		return "", false, fmt.Errorf("empty property value before !important")
	}
	return value, true, nil
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func compileValue(prop, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("empty value")
	}
	if strings.ContainsAny(raw, "{}[]") {
		return "", fmt.Errorf("invalid characters in value")
	}
	if err := validatePropertyValue(raw); err != nil {
		return "", err
	}
	return raw, nil
}

func validatePropertyValue(raw string) error {
	if err := rejectForbiddenText(raw); err != nil {
		if d, ok := err.(Diagnostic); ok {
			return fmt.Errorf("%s", d.Message)
		}
		return err
	}
	return nil
}
