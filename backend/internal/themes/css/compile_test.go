package css

import (
	"errors"
	"strings"
	"testing"
)

var admin = Options{AllowURLs: true}

func compiled(t *testing.T, source string, opts Options) string {
	t.Helper()
	res, err := Compile(source, opts)
	if err != nil {
		t.Fatalf("%q: %v", source, err)
	}
	return res.CSS
}

func TestCompileAllowsOrdinaryCSS(t *testing.T) {
	for _, source := range []string{
		":root { --primaryColor: #2196f3; --panel-bg: color-mix(in srgb, var(--a, red) 75%, transparent) }",
		"@media (max-width: 768px) { #login, #main { margin-right: -1.23em !important } }",
		"@supports (backdrop-filter: blur(1px)) { .a { backdrop-filter: blur(12px) invert(0.15) } }",
		"@keyframes spin { from { opacity: 0 } 50% { opacity: .5 } to { opacity: 1 } }",
		"@layer base, theme;",
		"#main::before { content: ''; position: fixed; box-shadow: inset 0 -3em 3em red }",
		`.a[data-v-1]:not([aria-selected="true"]) ~ * + p { max-width: 60em }`,
		".a { color: red; .b & { color: blue } }",
		`.a { content: "\e5cd; { } url(" }`,
		"",
	} {
		if source == "" {
			continue
		}
		if _, err := Compile(source+" .z { color: red }", Options{}); err != nil {
			t.Errorf("%q: %v", source, err)
		}
	}
}

func TestCompileKeepsNesting(t *testing.T) {
	got := compiled(t, "/* c */ @media print{.A{COLOR:red;--Mixed:1}}", Options{})
	want := "@media print {\n  .A {\n    color: red;\n    --Mixed: 1;\n  }\n}"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestCompileURLNeedsAdmin(t *testing.T) {
	source := `#main { background: url('https://example.com/a.jpg?x=1;y=2&z=%2F/*') center/cover fixed !important }`
	if _, err := Compile(source, Options{}); err == nil {
		t.Fatal("expected url rejection")
	}
	got := compiled(t, source, admin)
	if !strings.Contains(got, `url("https://example.com/a.jpg?x=1;y=2&z=%2F/*") center/cover`) {
		t.Fatalf("got %s", got)
	}
}

func TestCompileRejectsUnicodeSpaceURL(t *testing.T) {
	const source = ".a{background:\u00a0url(https://example.com/a.png)}"
	if _, err := Compile(source, Options{}); err == nil {
		t.Errorf("expected rejection of %q", source)
	}
}

func TestCompileErrorPosition(t *testing.T) {
	for source, want := range map[string][2]int{
		".a { color: red; background: url(x) }": {1, 30},
		".a {\n  content: \"<!\" }":             {2, 13},
		"/* a\nb */ .a { behavior: x; c: \\ }":  {2, 27},
	} {
		var got Diagnostic
		if _, err := Compile(source, Options{}); !errors.As(err, &got) || got.Line != want[0] || got.Column != want[1] {
			t.Errorf("%q: got %d:%d, want %d:%d", source, got.Line, got.Column, want[0], want[1])
		}
	}
}

func TestCompileRejects(t *testing.T) {
	for _, source := range []string{
		`.a { background: url(https://example.com/a.png) }`,
		`.a { background: url("http://example.com/a.png") }`,
		`.a { background: url("/api/auth/logout") }`,
		`.a { background: url("data:image/png;base64,AA==") }`,
		`.a { background: URL("//example.com/a.png") }`,
		`.a { background: u\72l("https://example.com/a.png") }`,
		`.a { background: image-set("https://example.com/a.png" 1x) }`,
		`.a { background: -webkit-image-set("https://example.com/a.png" 1x) }`,
		`.a { background: src("https://example.com/a.png") }`,
		`@import "https://example.com/a.css"; .a { color: red }`,
		`@\69mport "https://example.com/a.css";`,
		`@font-face { font-family: x }`,
		`.a { behavior: x }`,
		`.a { width: expression(1) }`,
		`.a::after { content: "</style><script>" }`,
		".a { content: \"x\n} .b { color: red } \" }",
		`.a { color: red`,
		`.a { color: red } }`,
		`.a { x: (} }`,
		`color: red`,
		`.a { color: red; !important; }`,
		`.a { color: red } /* open`,
		``,
		".a{background:\u00a0url(http://e/x)}",
		".a{background:\u2003image-set(\"https://example.com/a.png\" 1x)}",
	} {
		if _, err := Compile(source, admin); err == nil {
			t.Errorf("expected rejection of %q", source)
		}
	}
}

func TestCompileLimits(t *testing.T) {
	if _, err := Compile(strings.Repeat("a{}", MaxRules+1), Options{}); err == nil {
		t.Fatal("expected rule limit")
	}
	deep := strings.Repeat("a{", MaxDepth+2) + strings.Repeat("}", MaxDepth+2)
	if _, err := Compile(deep, Options{}); err == nil {
		t.Fatal("expected depth limit")
	}
}
