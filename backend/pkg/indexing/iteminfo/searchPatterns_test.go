package iteminfo

import (
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestBuildNameGlobPattern(t *testing.T) {
	tests := []struct {
		term        string
		quoted      bool
		useWildcard bool
		exactCase   bool
		want        string
	}{
		{"cons", false, false, false, "*cons*"},
		{"new folder", false, false, false, "*new*folder*"},
		{"new folder", true, false, false, "*new folder*"},
		{"new*folder", false, true, false, "new*folder"},
		{"Blade Runner", false, false, false, "*blade*runner*"},
		{"Blade Runner", false, false, true, "*Blade*Runner*"},
		{"test[1]", false, false, false, "*test[[]1]*"},
		{"a?b*c", false, false, false, "*a[?]b[*]c*"},
	}

	for _, tt := range tests {
		got := BuildNameGlobPattern(tt.term, tt.quoted, tt.useWildcard, tt.exactCase)
		if got != tt.want {
			t.Errorf("BuildNameGlobPattern(%q, quoted=%v, wildcard=%v, exact=%v) = %q, want %q",
				tt.term, tt.quoted, tt.useWildcard, tt.exactCase, got, tt.want)
		}
	}
}

func TestBuildNameLikePrefilter(t *testing.T) {
	tests := []struct {
		term   string
		quoted bool
		want   string
	}{
		{"house", false, "%house%"},
		{"new folder", false, "%new%folder%"},
		{"new folder", true, "%new folder%"},
		{"", false, ""},
	}
	for _, tt := range tests {
		if got := BuildNameLikePrefilter(tt.term, tt.quoted); got != tt.want {
			t.Errorf("BuildNameLikePrefilter(%q, quoted=%v) = %q, want %q", tt.term, tt.quoted, got, tt.want)
		}
	}
}

func TestBuildNamePatternsNormalizeToNFC(t *testing.T) {
	const (
		nfc = "\u30c9\u30f3\u30b1\u30c4"       // ドンケツ (NFC)
		nfd = "\u30c8\u3099\u30f3\u30b1\u30c4" // ト + combining voiced sound mark + ンケツ (NFD)
	)
	if norm.NFC.String(nfd) != nfc {
		t.Fatalf("test fixture mismatch: NFC(NFD) = %q, want %q", norm.NFC.String(nfd), nfc)
	}
	if got, want := BuildNameGlobPattern(nfd, false, false, false), "*"+nfc+"*"; got != want {
		t.Errorf("BuildNameGlobPattern(NFD) = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(nfd, true, false, true), "*"+nfc+"*"; got != want {
		t.Errorf("BuildNameGlobPattern(NFD, quoted, exact) = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(nfd+"*", false, true, false), nfc+"*"; got != want {
		t.Errorf("BuildNameGlobPattern(NFD wildcard) = %q, want %q", got, want)
	}
	if got, want := BuildNameLikePrefilter(nfd, false), "%"+nfc+"%"; got != want {
		t.Errorf("BuildNameLikePrefilter(NFD) = %q, want %q", got, want)
	}
	if got, want := BuildNameLikePrefilter(nfd, true), "%"+nfc+"%"; got != want {
		t.Errorf("BuildNameLikePrefilter(NFD, quoted) = %q, want %q", got, want)
	}
}

func TestBuildNamePatternsFoldToLowercaseNFC(t *testing.T) {
	const (
		nfcUpper = "\u00c9cole"
		nfcLower = "\u00e9cole"
		nfdUpper = "E\u0301cole"
		nfdLower = "e\u0301cole"
	)
	if got, want := BuildNameGlobPattern(nfdUpper, false, false, false), "*"+nfcLower+"*"; got != want {
		t.Errorf("BuildNameGlobPattern(NFD, case-insensitive) = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(nfdUpper, false, false, true), "*"+nfcUpper+"*"; got != want {
		t.Errorf("BuildNameGlobPattern(NFD, case:exact) = %q, want %q", got, want)
	}
	if got, want := BuildNameLikePrefilter(nfdUpper, false), "%"+nfcLower+"%"; got != want {
		t.Errorf("BuildNameLikePrefilter(NFD, case-insensitive) = %q, want %q", got, want)
	}
	if got, want := BuildNameLikePrefilter(nfdLower, true), "%"+nfcLower+"%"; got != want {
		t.Errorf("BuildNameLikePrefilter(NFD, quoted) = %q, want %q", got, want)
	}
}

func TestBuildNameGlobPatternPreservesClasses(t *testing.T) {
	const (
		class = "[e\u0301]"
		lit   = "e\u0301"
		nfc   = "\u00e9"
		upper = "\u00c9"
	)
	// Character-class members must not be composed across each other.
	if got, want := BuildNameGlobPattern(class, false, true, false), "[e\u0301]"; got != want {
		t.Errorf("case-insensitive wildcard class = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(class, false, true, true), "[e\u0301]"; got != want {
		t.Errorf("case:exact wildcard class = %q, want %q", got, want)
	}
	// Literal runs are normalized (and folded unless case:exact).
	if got, want := BuildNameGlobPattern(lit+"*", false, true, false), nfc+"*"; got != want {
		t.Errorf("case-insensitive wildcard literal = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(lit+"*", false, true, true), nfc+"*"; got != want {
		t.Errorf("case:exact wildcard literal = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("E\u0301*", false, true, true), upper+"*"; got != want {
		t.Errorf("case:exact wildcard uppercase literal = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("E\u0301*", false, true, false), nfc+"*"; got != want {
		t.Errorf("case-insensitive wildcard uppercase literal = %q, want %q", got, want)
	}
	// Class members are case-folded without composing adjacent members.
	if got, want := BuildNameGlobPattern("[A-Z]", false, true, false), "[a-z]"; got != want {
		t.Errorf("case-insensitive class range = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[A-Z]", false, true, true), "[A-Z]"; got != want {
		t.Errorf("case:exact class range = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[E\u0301]", false, true, false), "[e\u0301]"; got != want {
		t.Errorf("case-insensitive class uppercase member = %q, want %q", got, want)
	}
	// ']' can be a member when it is the first character of the class.
	if got, want := BuildNameGlobPattern("[]]x", false, true, true), "[]]x"; got != want {
		t.Errorf("class with leading ] = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[^]]x", false, true, true), "[^]]x"; got != want {
		t.Errorf("negated class with leading ] = %q, want %q", got, want)
	}
	// An unterminated class is handled as a literal without panicking.
	if got, want := BuildNameGlobPattern("[abc", false, true, true), "[abc"; got != want {
		t.Errorf("unterminated class = %q, want %q", got, want)
	}
	// Canonically equivalent singleton class members are normalized per rune so
	// they match the NFC name column (U+212B ANGSTROM SIGN -> U+00C5).
	if norm.NFC.String("\u212b") != "\u00c5" {
		t.Fatalf("test fixture mismatch: NFC(U+212B) = %q, want U+00C5", norm.NFC.String("\u212b"))
	}
	if got, want := BuildNameGlobPattern("[\u212b]", false, true, true), "[\u00c5]"; got != want {
		t.Errorf("case:exact singleton class = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[\u212b]", false, true, false), "[\u00e5]"; got != want {
		t.Errorf("case-insensitive singleton class = %q, want %q", got, want)
	}
	// Class syntax stays intact while members are normalized individually.
	if got, want := BuildNameGlobPattern("x[\u212bA-Z]y", false, true, true), "x[A-Z\u00c5]y"; got != want {
		t.Errorf("case:exact mixed class = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("x[\u212bA-Z]y", false, true, false), "x[a-z\u00e5]y"; got != want {
		t.Errorf("case-insensitive mixed class = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[^\u212b]-", false, true, true), "[^\u00c5]-"; got != want {
		t.Errorf("negated singleton class = %q, want %q", got, want)
	}
	// A member whose normalized form is multiple runes is kept as a single rune.
	if norm.NFC.String("\u0344") == "\u0344" {
		t.Fatalf("test fixture mismatch: expected NFC(U+0344) to decompose")
	}
	if got, want := BuildNameGlobPattern("[\u0344]", false, true, true), "[\u0344]"; got != want {
		t.Errorf("case:exact decomposing member = %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern("[\u0344]", false, true, false), "[\u0344]"; got != want {
		t.Errorf("case-insensitive decomposing member = %q, want %q", got, want)
	}
}

func TestBuildNameGlobPatternExpandsClassRanges(t *testing.T) {
	tests := []struct {
		name      string
		term      string
		exactCase bool
		want      string
	}{
		// Ranges are expanded to their normalized member set and re-emitted as
		// sorted contiguous ranges and singletons, so rewriting endpoints never
		// widens or inverts the range: U+212A normalizes to 'K' and U+212B to
		// U+00C5, so [U+212A-U+212B] matches exactly those two names rather than
		// the wider [K-U+00C5] range that would also match 'Z'.
		{"exact kelvin-angstrom range", "[\u212a-\u212b]", true, "[K\u00c5]"},
		{"exact ohm-angstrom range", "[\u2126-\u212b]", true, "[K\u00c5\u03a9\u2127-\u2129]"},
		{"exact negated range", "[^\u212a-\u212b]", true, "[^K\u00c5]"},
		// Folding expands ranges per rune to match the folded name column.
		{"folded kelvin-angstrom range", "[\u212a-\u212b]", false, "[k\u00e5]"},
		{"folded ohm-angstrom range", "[\u2126-\u212b]", false, "[k\u00e5\u03c9\u2127-\u2129]"},
		{"folded accented range", "[\u00c0-\u00d6]", false, "[\u00e0-\u00f6]"},
		{"exact accented range", "[\u00c0-\u00d6]", true, "[\u00c0-\u00d6]"},
		{"folded negated accented range", "[^\u00c0-\u00d6]", false, "[^\u00e0-\u00f6]"},
		// The multiplication sign inside this range folds to itself, splitting
		// the lowercase run around it.
		{"folded accented range across multiplication sign", "[\u00c9-\u00de]", false, "[\u00d7\u00e9-\u00f6\u00f8-\u00fe]"},
		// ASCII, digit, and CJK ranges remain contiguous.
		{"exact uppercase range", "[A-Z]", true, "[A-Z]"},
		{"folded uppercase range", "[A-Z]", false, "[a-z]"},
		{"folded lowercase range", "[a-z]", false, "[a-z]"},
		{"folded uppercase subrange", "[A-M]", false, "[a-m]"},
		{"folded digit range", "[0-9]", false, "[0-9]"},
		{"exact cjk range", "[\u4e00-\u9fff]", true, "[\u4e00-\u9fff]"},
		{"folded cjk range", "[\u4e00-\u9fff]", false, "[\u4e00-\u9fff]"},
		// Mixed-case range folds upper and lower letters into one lowercase run
		// while keeping the punctuation between them; ']' and '^' are emitted
		// where GLOB treats them as literal members.
		{"folded mixed-case range", "[A-z]", false, "[][\\_-z^]"},
		// Singleton members are normalized alongside expanded ranges.
		{"exact range with trailing singleton", "[a-z\u212b]", true, "[a-z\u00c5]"},
		{"exact range with leading singleton", "[\u212bA-Z]", true, "[A-Z\u00c5]"},
		{"folded range with trailing singleton", "[A-Z\u212b]", false, "[a-z\u00e5]"},
		// Literal hyphens stay literal when re-emitted and are not parsed as
		// range separators.
		{"folded range with leading hyphen", "[-A-Z]", false, "[-a-z]"},
		{"folded range with trailing hyphen", "[A-Z-]", false, "[-a-z]"},
		{"folded range with following hyphen", "[A-Z-0]", false, "[-0a-z]"},
		{"exact hyphen and caret members", "[a^-]", true, "[-a^]"},
		// Overlapping and duplicate members collapse into one sorted set.
		{"overlapping ranges", "[a-cb-d]", true, "[a-d]"},
		{"duplicate singleton", "[aa]", true, "[a]"},
		// Reversed ranges follow SQLite GLOB and match only their lower endpoint.
		{"exact reversed range", "[Z-A]", true, "[Z]"},
		{"folded reversed range", "[Z-A]", false, "[z]"},
		// Special members are placed where GLOB keeps them literal.
		{"leading bracket member", "[]]x", true, "[]]x"},
		{"negated leading bracket member", "[^]]x", true, "[^]]x"},
		{"folded bracket and dash members", "[]-a]", false, "[]-a]"},
		// Ranges wider than the expansion limit keep their written endpoints.
		{"exact huge range", "[a-\U0010ffff]", true, "[a-\U0010ffffa]"},
		{"folded huge range", "[A-\U0010ffff]", false, "[A-\U0010ffffa]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildNameGlobPattern(tt.term, false, true, tt.exactCase)
			if got != tt.want {
				t.Errorf("BuildNameGlobPattern(%q, exact=%v) = %q, want %q",
					tt.term, tt.exactCase, got, tt.want)
			}
		})
	}
}

func TestBuildNameGlobPatternManyUnterminatedClasses(t *testing.T) {
	const count = 20000
	runes := strings.Repeat("[", count)

	// Every '[' has no closing ']' anywhere after it, so all of them are literals.
	if got := BuildNameGlobPattern(runes, false, true, true); got != runes {
		t.Errorf("case:exact repeated '[' = %d runes, want %d runes", len(got), len(runes))
	}
	if got := BuildNameGlobPattern(runes, false, true, false); got != runes {
		t.Errorf("case-insensitive repeated '[' = %d runes, want %d runes", len(got), len(runes))
	}

	// Literal runs after an unterminated '[' are still normalized.
	const (
		pfx  = "\u212b"
		nfc  = "\u00c5"
		fold = "\u00e5"
	)
	pattern := runes + pfx + "E\u0301"
	if got, want := BuildNameGlobPattern(pattern, false, true, true), runes+nfc+"\u00c9"; got != want {
		t.Errorf("case:exact trailing literal mismatch: got %q, want %q", got, want)
	}
	if got, want := BuildNameGlobPattern(pattern, false, true, false), runes+fold+"\u00e9"; got != want {
		t.Errorf("case-insensitive trailing literal mismatch: got %q, want %q", got, want)
	}

	// Mixed input: a terminated class still parses, and a later unterminated '[' is literal.
	mixed := "[\u212bA-Z]\u212b" + runes + "E\u0301"
	if got, want := BuildNameGlobPattern(mixed, false, true, true), "[A-Z\u00c5]"+nfc+runes+"\u00c9"; got != want {
		t.Errorf("case:exact mixed pattern: got %d bytes, want %d bytes", len(got), len(want))
	}
	if got, want := BuildNameGlobPattern(mixed, false, true, false), "[a-z\u00e5]"+fold+runes+"\u00e9"; got != want {
		t.Errorf("case-insensitive mixed pattern: got %d bytes, want %d bytes", len(got), len(want))
	}

	// A class before an unterminated bracket still normalizes its members; a
	// valid class after a terminated one is still parsed.
	if got, want := BuildNameGlobPattern("[\u212b][", false, true, true), "[\u00c5]["; got != want {
		t.Errorf("class then unterminated '[' = %q, want %q", got, want)
	}
}

func TestNameFilterForSearch(t *testing.T) {
	// Default (case-insensitive substring): LIKE prefilter plus lower(name) exact.
	f := NameFilterForSearch(SearchOptions{Terms: []string{"house", "car"}}, false, false)
	if f == nil {
		t.Fatal("expected a filter")
	}
	if !f.UseFTS || !f.PrefilterLike || !f.ExactLower || f.JoinAnd {
		t.Fatalf("unexpected flags: %+v", f)
	}
	if len(f.Exact) != 2 || f.Exact[0] != "*house*" || f.Exact[1] != "*car*" {
		t.Fatalf("unexpected exact: %#v", f.Exact)
	}
	if len(f.FTS) != 2 || f.FTS[0] != "%house%" || f.FTS[1] != "%car%" {
		t.Fatalf("unexpected fts prefilter: %#v", f.FTS)
	}

	// Quoted phrase keeps the space literal.
	f = NameFilterForSearch(SearchOptions{Terms: []string{"new folder"}, Quoted: true}, false, false)
	if len(f.Exact) != 1 || f.Exact[0] != "*new folder*" || f.FTS[0] != "%new folder%" {
		t.Fatalf("unexpected quoted filter: %#v / %#v", f.Exact, f.FTS)
	}

	// case:exact uses a case-sensitive GLOB prefilter and no lower().
	f = NameFilterForSearch(SearchOptions{
		Terms:      []string{"House"},
		Conditions: map[string]bool{"exact": true},
	}, false, false)
	if f.PrefilterLike || f.ExactLower {
		t.Fatalf("case:exact should not use LIKE/lower: %+v", f)
	}
	if len(f.FTS) != 1 || f.FTS[0] != "*House*" {
		t.Fatalf("unexpected case:exact fts: %#v", f.FTS)
	}

	// Wildcard stays on the legacy path (no FTS prefilter).
	f = NameFilterForSearch(SearchOptions{Terms: []string{"new*folder"}}, true, false)
	if f.UseFTS || len(f.FTS) != 0 {
		t.Fatalf("wildcard should not use FTS: %+v", f)
	}
	if len(f.Exact) != 1 || f.Exact[0] != "new*folder" {
		t.Fatalf("unexpected wildcard exact: %#v", f.Exact)
	}

	// Too short for trigrams => no FTS.
	f = NameFilterForSearch(SearchOptions{Terms: []string{"ab"}}, false, false)
	if f.UseFTS {
		t.Fatalf("short term should not use FTS: %+v", f)
	}

	// largest mode => no filter.
	if f := NameFilterForSearch(SearchOptions{Terms: []string{"test"}}, false, true); f != nil {
		t.Fatalf("largest mode should return nil, got %#v", f)
	}
}
