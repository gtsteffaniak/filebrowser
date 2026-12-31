package css

import (
	"strings"
	"testing"
)

func TestCompilePalette(t *testing.T) {
	src := `:root {
  --primaryColor: #2196f3;
  --borderRadius: 0.25em;
  --background: rgb(20, 30, 40);
}
.dark-mode {
  --background: #141d24;
  --textPrimary: white;
}
.button, button:hover {
  color: var(--primaryColor);
  border-radius: var(--borderRadius);
}
`
	res, err := Compile(src)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if !strings.Contains(res.CSS, "--primaryColor: #2196f3") {
		t.Fatalf("canonical CSS missing token:\n%s", res.CSS)
	}
	if !strings.Contains(res.CSS, "color: var(--primaryColor)") {
		t.Fatalf("canonical CSS lost var() casing:\n%s", res.CSS)
	}
}

func TestCompileImportantPreserved(t *testing.T) {
	res, err := Compile(".listing-item { border-radius: 0.25em !important; }")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if !strings.Contains(res.CSS, "border-radius: 0.25em !important") {
		t.Fatalf("expected !important in output:\n%s", res.CSS)
	}
}

func TestCompileRejectsURL(t *testing.T) {
	_, err := Compile(`:root { background: url(https://evil.example/x.png); }`)
	if err == nil {
		t.Fatal("expected url rejection")
	}
}

func TestCompileRejectsImport(t *testing.T) {
	_, err := Compile(`@import "https://evil.example/x.css"; :root { color: red; }`)
	if err == nil {
		t.Fatal("expected import rejection")
	}
}

func TestCompileRejectsAttributeSelector(t *testing.T) {
	_, err := Compile(`a[href] { color: red; }`)
	if err == nil {
		t.Fatal("expected attribute selector rejection")
	}
}

func TestCompileRejectsEscapedURL(t *testing.T) {
	_, err := Compile(`:root { color: \75 rl(https://evil.example); }`)
	if err == nil {
		t.Fatal("expected escaped url rejection")
	}
}

func TestCompileRejectsUnknownProperty(t *testing.T) {
	_, err := Compile(`:root { position: fixed; }`)
	if err == nil {
		t.Fatal("expected position rejection")
	}
}

func TestCompileRejectsEmpty(t *testing.T) {
	_, err := Compile(`   `)
	if err == nil {
		t.Fatal("expected empty rejection")
	}
}

func TestCompileRejectsStyleTag(t *testing.T) {
	_, err := Compile(`:root { color: red; } </style><script>`)
	if err == nil {
		t.Fatal("expected style tag rejection")
	}
}

func TestCompileCommentsStripped(t *testing.T) {
	src := `:root { /* secret */ color: blue; }`
	res, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.CSS, "secret") {
		t.Fatalf("comment leaked: %s", res.CSS)
	}
}

func TestCompileArbitraryClass(t *testing.T) {
	res, err := Compile(`.custom-user-class { color: red; }`)
	if err != nil {
		t.Fatalf("expected valid class selector to compile: %v", err)
	}
	if !strings.Contains(res.CSS, ".custom-user-class {") {
		t.Fatalf("missing selector in output: %s", res.CSS)
	}
}

func TestCompileBlockedTypeSelector(t *testing.T) {
	for _, sel := range []string{"script", "style", "iframe", "meta", "link", "object", "embed", "template"} {
		if _, err := Compile(sel + ` { color: red; }`); err == nil {
			t.Fatalf("expected blocked element selector %q to be rejected", sel)
		}
	}
}

func TestCompileVarAllowlist(t *testing.T) {
	_, err := Compile(`:root { color: var(--not-real); }`)
	if err == nil {
		t.Fatal("expected unknown var rejection")
	}
}

func TestCompileComponentSelector(t *testing.T) {
	result, err := Compile(".sizeInput { color: currentColor; }")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.CSS, ".sizeInput {") {
		t.Fatalf("class name changed in %q", result.CSS)
	}
}

func TestCompileScannedClass(t *testing.T) {
	_, err := Compile(".settings-table__row--clickable { color: red; }")
	if err != nil {
		t.Fatalf("expected scanned UI class to compile: %v", err)
	}
}

func TestCompileBundledThemeClass(t *testing.T) {
	_, err := Compile(".icon { border-radius: 0.1em; }")
	if err != nil {
		t.Fatalf("expected bundled theme class to compile: %v", err)
	}
}

func TestCompileBorderShorthandWithSpacedColor(t *testing.T) {
	res, err := Compile(".button { border: 1px solid rgb(20, 30, 40); }")
	if err != nil {
		t.Fatalf("expected spaced rgb() in border shorthand: %v", err)
	}
	if !strings.Contains(res.CSS, "border: 1px solid rgb(20, 30, 40)") {
		t.Fatalf("unexpected border output:\n%s", res.CSS)
	}
}

func TestCompileRejectsQuotedColorFunction(t *testing.T) {
	_, err := Compile(`:root { color: rgb("0,0,0"); }`)
	if err == nil {
		t.Fatal("expected quoted color function rejection")
	}
}
