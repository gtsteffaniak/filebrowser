package css

import (
	"fmt"
	"strings"
	"unicode"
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

// Compile parses source as the documented theme CSS subset and returns canonical CSS.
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
	blocked := []string{
		"@import", "@font-face", "@keyframes", "@charset", "@namespace",
		"@supports", "@layer", "@page", "@document", "@-moz-document",
		"url(", "image(", "image-set(", "cross-fade(", "element(",
		"expression(", "behavior:", "-moz-binding", "javascript:",
		"vbscript:", "data:", "</style", "<script", "attr(",
		"counter(", "counters(",
	}
	for _, f := range blocked {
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
	for p.i < len(p.s) {
		c := p.peek()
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
		if c == '"' || c == '\'' {
			return "", p.err("quoted values are not allowed")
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
	if strings.HasPrefix(prop, "--") {
		if !isAllowedCustomProperty(prop) {
			return "", fmt.Errorf("custom property is not in the allowlist: %s", prop)
		}
		if strings.EqualFold(prop, "--hover-transform") {
			return compileTransform(raw)
		}
		return compileTypedValue(customPropertyKind(prop), raw)
	}
	kind, ok := allowedProperties[prop]
	if !ok {
		return "", fmt.Errorf("property is not allowed: %s", prop)
	}
	return compileTypedValue(kind, raw)
}

func compileTypedValue(kind propKind, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("empty value")
	}
	if strings.ContainsAny(raw, "{}[]") {
		return "", fmt.Errorf("invalid characters in value")
	}
	switch kind {
	case propColor, propCustom:
		return compileColorish(raw)
	case propLength, propRadius:
		return compileLength(raw, kind == propRadius)
	case propBorderStyle:
		return compileKeyword(raw, "none", "solid", "dashed", "dotted", "hidden")
	case propBorderShorthand:
		return compileBorderShorthand(raw)
	case propShadow:
		return compileShadow(raw)
	case propNumber:
		return compileNumber(raw, 0, 1)
	case propFontWeight:
		return compileKeyword(raw, "normal", "bold", "bolder", "lighter", "100", "200", "300", "400", "500", "600", "700", "800", "900")
	case propBox:
		parts := strings.Fields(raw)
		if len(parts) == 0 || len(parts) > 4 {
			return "", fmt.Errorf("invalid box value")
		}
		out := make([]string, len(parts))
		for i, p := range parts {
			v, err := compileLength(p, false)
			if err != nil {
				return "", err
			}
			out[i] = v
		}
		return strings.Join(out, " "), nil
	default:
		return "", fmt.Errorf("unsupported value")
	}
}

func compileColorish(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	low := strings.ToLower(raw)
	if strings.HasPrefix(low, "var(") {
		return compileVar(raw)
	}
	if ok, canon := isLiteralColor(low); ok {
		return canon, nil
	}
	if strings.HasPrefix(low, "rgb(") || strings.HasPrefix(low, "rgba(") ||
		strings.HasPrefix(low, "hsl(") || strings.HasPrefix(low, "hsla(") {
		if strings.Contains(low, "url") || strings.Contains(low, "var(") {
			return "", fmt.Errorf("nested functions are not allowed in colors")
		}
		if !balancedParens(raw) {
			return "", fmt.Errorf("unbalanced color function")
		}
		if len(raw) > 80 {
			return "", fmt.Errorf("color function is too long")
		}
		if strings.ContainsAny(raw, `"'\\`) {
			return "", fmt.Errorf("invalid character in color")
		}
		for _, r := range raw {
			if r < 32 || r == unicode.MaxRune {
				return "", fmt.Errorf("invalid character in color")
			}
		}
		return low, nil
	}
	return "", fmt.Errorf("invalid color or token: %s", raw)
}

func compileVar(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	low := strings.ToLower(trimmed)
	if !strings.HasPrefix(low, "var(") || !strings.HasSuffix(low, ")") {
		return "", fmt.Errorf("invalid var() reference")
	}
	inner := strings.TrimSpace(trimmed[4 : len(trimmed)-1])
	if strings.Contains(inner, ",") {
		return "", fmt.Errorf("var() fallback values are not allowed")
	}
	if !strings.HasPrefix(inner, "--") {
		return "", fmt.Errorf("var() must reference a custom property")
	}
	if !isAllowedCustomProperty(inner) {
		return "", fmt.Errorf("var() target is not in the allowlist")
	}
	return "var(" + inner + ")", nil
}

func compileLength(raw string, radius bool) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "0" || low == "none" {
		if low == "none" && !radius {
			return "0", nil
		}
		return "0", nil
	}
	if strings.HasPrefix(low, "var(") {
		return compileVar(raw)
	}
	num, unit, err := splitNumberUnit(low)
	if err != nil {
		return "", err
	}
	switch unit {
	case "px":
		if num < 0 || num > 64 {
			return "", fmt.Errorf("px length out of range")
		}
	case "em", "rem":
		if num < 0 || num > 4 {
			return "", fmt.Errorf("em/rem length out of range")
		}
	case "%":
		if num < 0 || num > 100 {
			return "", fmt.Errorf("percentage out of range")
		}
	case "":
		if num != 0 {
			return "", fmt.Errorf("unitless length must be 0")
		}
	default:
		return "", fmt.Errorf("length unit is not allowed")
	}
	return formatNum(num) + unit, nil
}

func compileNumber(raw string, min, max float64) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	num, unit, err := splitNumberUnit(low)
	if err != nil {
		return "", err
	}
	if unit != "" {
		return "", fmt.Errorf("unexpected unit")
	}
	if num < min || num > max {
		return "", fmt.Errorf("number out of range")
	}
	return formatNum(num), nil
}

func compileTransform(raw string) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "none" {
		return "none", nil
	}
	if strings.HasPrefix(low, "var(") {
		return compileVar(raw)
	}
	if strings.HasPrefix(low, "scale(") && strings.HasSuffix(low, ")") {
		inner := strings.TrimSpace(low[6 : len(low)-1])
		n, unit, err := splitNumberUnit(inner)
		if err != nil || unit != "" {
			return "", fmt.Errorf("invalid scale()")
		}
		if n < 1 || n > 1.08 {
			return "", fmt.Errorf("scale() out of range")
		}
		return "scale(" + formatNum(n) + ")", nil
	}
	return "", fmt.Errorf("transform is not allowed")
}

func compileKeyword(raw string, allowed ...string) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(low, "var(") {
		return compileVar(raw)
	}
	for _, a := range allowed {
		if low == a {
			return a, nil
		}
	}
	return "", fmt.Errorf("value is not allowed: %s", raw)
}

func splitValueTokens(raw string) []string {
	var parts []string
	start := 0
	depth := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r', '\f':
			if depth == 0 {
				if i > start {
					parts = append(parts, raw[start:i])
				}
				start = i + 1
			}
		}
	}
	if start < len(raw) {
		parts = append(parts, raw[start:])
	}
	return parts
}

func compileBorderShorthand(raw string) (string, error) {
	parts := splitValueTokens(raw)
	if len(parts) == 0 || len(parts) > 3 {
		return "", fmt.Errorf("invalid border shorthand")
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if v, err := compileLength(part, false); err == nil {
			out = append(out, v)
			continue
		}
		if v, err := compileKeyword(part, "none", "solid", "dashed", "dotted", "hidden"); err == nil {
			out = append(out, v)
			continue
		}
		if v, err := compileColorish(part); err == nil {
			out = append(out, v)
			continue
		}
		return "", fmt.Errorf("invalid border value: %s", part)
	}
	return strings.Join(out, " "), nil
}

func compileShadow(raw string) (string, error) {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "none" {
		return "none", nil
	}
	if strings.HasPrefix(low, "var(") {
		return compileVar(raw)
	}
	if strings.Contains(low, "inset") {
		return "", fmt.Errorf("inset box-shadow is not allowed")
	}
	parts := splitValueTokens(raw)
	if len(parts) < 2 || len(parts) > 6 {
		return "", fmt.Errorf("invalid box-shadow")
	}
	out := make([]string, 0, len(parts))
	lengths := 0
	for _, part := range parts {
		if v, err := compileLength(part, false); err == nil {
			lengths++
			if lengths > 4 {
				return "", fmt.Errorf("too many shadow lengths")
			}
			out = append(out, v)
			continue
		}
		if v, err := compileColorish(part); err == nil {
			out = append(out, v)
			continue
		}
		return "", fmt.Errorf("invalid box-shadow value")
	}
	return strings.Join(out, " "), nil
}

func splitNumberUnit(s string) (float64, string, error) {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		return 0, "", fmt.Errorf("signed lengths are not allowed except via 0")
	}
	dots := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '.') {
		if s[i] == '.' {
			dots++
			if dots > 1 {
				return 0, "", fmt.Errorf("invalid number")
			}
		}
		i++
	}
	if i == 0 {
		return 0, "", fmt.Errorf("expected number")
	}
	var num float64
	if _, err := fmt.Sscanf(s[:i], "%f", &num); err != nil {
		return 0, "", fmt.Errorf("invalid number")
	}
	unit := s[i:]
	return num, unit, nil
}

func formatNum(n float64) string {
	s := fmt.Sprintf("%.4f", n)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func balancedParens(s string) bool {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '(' {
			n++
		}
		if s[i] == ')' {
			n--
			if n < 0 {
				return false
			}
		}
	}
	return n == 0
}

func isLiteralColor(low string) (bool, string) {
	if low == "transparent" || low == "currentcolor" {
		return true, low
	}
	if strings.HasPrefix(low, "#") {
		h := low[1:]
		if len(h) != 3 && len(h) != 4 && len(h) != 6 && len(h) != 8 {
			return false, ""
		}
		for _, c := range h {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false, ""
			}
		}
		return true, low
	}
	named := map[string]struct{}{
		"aliceblue": {}, "antiquewhite": {}, "aqua": {}, "aquamarine": {}, "azure": {},
		"beige": {}, "bisque": {}, "black": {}, "blanchedalmond": {}, "blue": {}, "blueviolet": {},
		"brown": {}, "burlywood": {}, "cadetblue": {}, "chartreuse": {}, "chocolate": {},
		"coral": {}, "cornflowerblue": {}, "cornsilk": {}, "crimson": {}, "cyan": {},
		"darkblue": {}, "darkcyan": {}, "darkgoldenrod": {}, "darkgray": {}, "darkgreen": {},
		"darkgrey": {}, "darkkhaki": {}, "darkmagenta": {}, "darkolivegreen": {}, "darkorange": {},
		"darkorchid": {}, "darkred": {}, "darksalmon": {}, "darkseagreen": {}, "darkslateblue": {},
		"darkslategray": {}, "darkslategrey": {}, "darkturquoise": {}, "darkviolet": {}, "deeppink": {},
		"deepskyblue": {}, "dimgray": {}, "dimgrey": {}, "dodgerblue": {}, "firebrick": {},
		"floralwhite": {}, "forestgreen": {}, "fuchsia": {}, "gainsboro": {}, "ghostwhite": {},
		"gold": {}, "goldenrod": {}, "gray": {}, "green": {}, "greenyellow": {}, "grey": {},
		"honeydew": {}, "hotpink": {}, "indianred": {}, "indigo": {}, "ivory": {},
		"khaki": {}, "lavender": {}, "lavenderblush": {}, "lawngreen": {}, "lemonchiffon": {},
		"lightblue": {}, "lightcoral": {}, "lightcyan": {}, "lightgoldenrodyellow": {}, "lightgray": {},
		"lightgreen": {}, "lightgrey": {}, "lightpink": {}, "lightsalmon": {}, "lightseagreen": {},
		"lightskyblue": {}, "lightslategray": {}, "lightslategrey": {}, "lightsteelblue": {}, "lightyellow": {},
		"lime": {}, "limegreen": {}, "linen": {}, "magenta": {}, "maroon": {}, "mediumaquamarine": {},
		"mediumblue": {}, "mediumorchid": {}, "mediumpurple": {}, "mediumseagreen": {}, "mediumslateblue": {},
		"mediumspringgreen": {}, "mediumturquoise": {}, "mediumvioletred": {}, "midnightblue": {}, "mintcream": {},
		"mistyrose": {}, "moccasin": {}, "navajowhite": {}, "navy": {}, "oldlace": {},
		"olive": {}, "olivedrab": {}, "orange": {}, "orangered": {}, "orchid": {},
		"palegoldenrod": {}, "palegreen": {}, "paleturquoise": {}, "palevioletred": {}, "papayawhip": {},
		"peachpuff": {}, "peru": {}, "pink": {}, "plum": {}, "powderblue": {},
		"purple": {}, "rebeccapurple": {}, "red": {}, "rosybrown": {}, "royalblue": {},
		"saddlebrown": {}, "salmon": {}, "sandybrown": {}, "seagreen": {}, "seashell": {},
		"sienna": {}, "silver": {}, "skyblue": {}, "slateblue": {}, "slategray": {},
		"slategrey": {}, "snow": {}, "springgreen": {}, "steelblue": {}, "tan": {},
		"teal": {}, "thistle": {}, "tomato": {}, "turquoise": {}, "violet": {},
		"wheat": {}, "white": {}, "whitesmoke": {}, "yellow": {}, "yellowgreen": {},
	}
	if _, ok := named[low]; ok {
		return true, low
	}
	return false, ""
}
