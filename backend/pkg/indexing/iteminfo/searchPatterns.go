package iteminfo

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

type namePatternMode int

const (
	patternLazyDefault namePatternMode = iota
	patternQuotedLiteral
	patternUserGlob
)

// EscapeGlobLiteral escapes SQLite GLOB metacharacters so text is matched literally.
// SQLite GLOB has no backslash escape; literals are written with bracket classes
// instead (e.g. * -> [*], ? -> [?], [ -> [[]).
func EscapeGlobLiteral(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '*', '?':
			b.WriteByte('[')
			b.WriteRune(r)
			b.WriteByte(']')
		case '[':
			b.WriteString("[[]")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func wrapGlobPattern(s string) string {
	return "*" + s + "*"
}

// NormalizeNameNFC returns s normalized to Unicode NFC form.
func NormalizeNameNFC(s string) string {
	return norm.NFC.String(s)
}

// FoldNameForSearch returns the canonical case-insensitive search form of a name:
// Unicode NFC, lowercased with Go's Unicode case mapping, then NFC again. The
// stored name_fold column and case-insensitive query patterns both use this
// transformation so SQLite matching stays consistent for non-ASCII letters.
func FoldNameForSearch(s string) string {
	return norm.NFC.String(strings.ToLower(norm.NFC.String(s)))
}

// globClassEnd returns the rune index of the ']' closing the character class that
// starts at start ('['), or -1 when the class has no closing bracket. Following
// SQLite GLOB syntax, an optional '^' negates the class and a ']' immediately
// after the opener (or after '^') is a class member, not the closing bracket.
func globClassEnd(runes []rune, start int) int {
	i := start + 1
	if i < len(runes) && runes[i] == '^' {
		i++
	}
	if i < len(runes) && runes[i] == ']' {
		i++
	}
	for ; i < len(runes); i++ {
		if runes[i] == ']' {
			return i
		}
	}
	return -1
}

// normalizeClassMember normalizes a single character-class member rune without
// composing it with neighboring members. With exactCase it applies NFC; otherwise
// it folds the rune the same way as FoldNameForSearch. Runes whose normalized form
// spans multiple runes (rare canonical decompositions such as U+0344) are kept as
// is so a single member never expands into several; a GLOB class member can only
// match one character, so multi-rune sequences are a known limitation of class
// patterns. GLOB class syntax characters ('^' at the start, a leading ']', and
// '-' range separators) are unchanged by both transforms.
func normalizeClassMember(r rune, exactCase bool) rune {
	var s string
	if exactCase {
		s = norm.NFC.String(string(r))
	} else {
		s = FoldNameForSearch(string(r))
	}
	if runes := []rune(s); len(runes) == 1 {
		return runes[0]
	}
	return r
}

// normalizeClassRange returns the endpoints of a character-class range segment
// ("lo-hi"). With exactCase the endpoints are kept exactly as written: rewriting
// them can widen, shrink, or invert the range and change which names match (for
// example [U+2126-U+212B] would become [U+03A9-U+00C5]). Without exactCase, endpoints are
// folded only for ranges of uppercase ASCII letters, where folding maps the range
// onto its contiguous lowercase counterpart ([A-Z] -> [a-z]) to match name_fold;
// other endpoints are kept as written to preserve the written range membership.
func normalizeClassRange(lo, hi rune, exactCase bool) (rune, rune) {
	if exactCase {
		return lo, hi
	}
	if lo >= 'A' && lo <= 'Z' && hi >= 'A' && hi <= 'Z' {
		return lo + ('a' - 'A'), hi + ('a' - 'A')
	}
	return lo, hi
}

// writeNormalizedClassBody writes the body of a GLOB character class (the runes
// between '[' and ']') with each member normalized without composing neighboring
// members. An optional leading '^' negation is syntax and kept as written; the
// first remaining rune is a member even when it is ']'. Range segments are
// written via normalizeClassRange, and a '-' in the first member position or
// immediately after a range is a literal member, following SQLite GLOB rules.
func writeNormalizedClassBody(b *strings.Builder, body []rune, exactCase bool) {
	i := 0
	if i < len(body) && body[i] == '^' {
		b.WriteRune('^')
		i++
	}
	first := i
	afterRange := false
	for i < len(body) {
		if body[i] == '-' && (i == first || afterRange) {
			b.WriteRune('-')
			i++
			afterRange = false
			continue
		}
		if i+2 < len(body) && body[i+1] == '-' {
			lo, hi := normalizeClassRange(body[i], body[i+2], exactCase)
			b.WriteRune(lo)
			b.WriteRune('-')
			b.WriteRune(hi)
			i += 3
			afterRange = true
			continue
		}
		b.WriteRune(normalizeClassMember(body[i], exactCase))
		i++
		afterRange = false
	}
}

// normalizeGlobPattern normalizes literal runs of a SQLite GLOB pattern while
// preserving character-class syntax. Normalizing a whole class would compose
// across class members (for example [e + combining acute] into [acute e]), so
// each member rune is normalized individually instead and range segments keep
// endpoints that normalizing would widen or invert. Unless exactCase is set,
// literal runs are case-folded to match name_fold and singleton class members
// (plus ASCII letter ranges) are folded per rune.
func normalizeGlobPattern(pattern string, exactCase bool) string {
	runes := []rune(pattern)
	var b strings.Builder
	var literal []rune
	flushLiteral := func() {
		if len(literal) == 0 {
			return
		}
		s := string(literal)
		if exactCase {
			b.WriteString(NormalizeNameNFC(s))
		} else {
			b.WriteString(FoldNameForSearch(s))
		}
		literal = literal[:0]
	}
	// Once a class has no closing ']', no later '[' can start a terminated class
	// either: globClassEnd scans the whole suffix for ']'. Remember that so patterns
	// full of '[' are processed in linear time instead of rescanning per bracket.
	noClassTerminator := false
	for i := 0; i < len(runes); {
		switch runes[i] {
		case '*', '?':
			flushLiteral()
			b.WriteRune(runes[i])
			i++
		case '[':
			end := -1
			if !noClassTerminator {
				end = globClassEnd(runes, i)
				if end < 0 {
					noClassTerminator = true
				}
			}
			if end < 0 {
				// Unterminated class: the '[' is copied unchanged and GLOB treats it as an unclosed class.
				literal = append(literal, runes[i])
				i++
				continue
			}
			flushLiteral()
			b.WriteByte('[')
			writeNormalizedClassBody(&b, runes[i+1:end], exactCase)
			b.WriteByte(']')
			i = end + 1
		default:
			literal = append(literal, runes[i])
			i++
		}
	}
	flushLiteral()
	return b.String()
}

// BuildNameGlobPattern converts a search term into a SQLite GLOB pattern for indexed file names.
// The term is normalized to Unicode NFC to match the normalized name column; when exactCase is
// false it is also case-folded to match the name_fold column. Wildcard patterns keep their GLOB
// structure: literal runs are normalized together, and character-class members are normalized
// one rune at a time without composing across members.
func BuildNameGlobPattern(term string, quoted, useWildcard, exactCase bool) string {
	if term == "" {
		return ""
	}

	var mode namePatternMode
	switch {
	case useWildcard:
		mode = patternUserGlob
	case quoted:
		mode = patternQuotedLiteral
	default:
		mode = patternLazyDefault
	}

	if mode == patternUserGlob {
		return normalizeGlobPattern(term, exactCase)
	}

	if exactCase {
		term = NormalizeNameNFC(term)
	} else {
		term = FoldNameForSearch(term)
	}

	var pattern string
	switch mode {
	case patternQuotedLiteral:
		pattern = wrapGlobPattern(EscapeGlobLiteral(term))
	case patternLazyDefault:
		parts := strings.Fields(term)
		if len(parts) == 0 {
			return ""
		}
		escaped := make([]string, len(parts))
		for i, p := range parts {
			escaped[i] = EscapeGlobLiteral(p)
		}
		pattern = wrapGlobPattern(strings.Join(escaped, "*"))
	}
	return pattern
}

// BuildNameLikePrefilter builds an unescaped LIKE pattern used only to narrow rows via
// the FTS trigram index. It is a superset of the exact match: characters like % and _
// in the term only widen the candidate set, and the exact GLOB predicate removes the
// false positives. Never use it without an accompanying exact predicate.
func BuildNameLikePrefilter(term string, quoted bool) string {
	if term == "" {
		return ""
	}
	term = FoldNameForSearch(term)
	if quoted {
		return "%" + term + "%"
	}
	parts := strings.Fields(term)
	if len(parts) == 0 {
		return ""
	}
	return "%" + strings.Join(parts, "%") + "%"
}

// NameFilter describes how a search narrows results by file name. It carries both the
// FTS trigram prefilter (a superset) and the exact predicate applied to the base table.
type NameFilter struct {
	// UseFTS is true when the FTS prefilter is usable (patterns present and a
	// trigram-usable literal run exists). The query layer also requires FTSReady().
	UseFTS bool
	// PrefilterLike is true when FTS holds LIKE patterns (default mode) and false when
	// they are GLOB patterns (case:exact mode).
	PrefilterLike bool
	// FTS is the prefilter applied to index_items_fts.name_fold (LIKE) or
	// index_items_fts.name_nfc (GLOB for case:exact).
	FTS []string
	// Exact is the exact predicate applied to the base table's name_nfc column
	// (case:exact) or name_fold column (case-insensitive).
	Exact []string
	// ExactLower is true when the exact predicate matches the case-folded name_fold
	// column (case-insensitive) instead of the case-preserving name_nfc column.
	ExactLower bool
	// JoinAnd combines patterns with AND instead of OR.
	JoinAnd bool
}

// hasTrigramLiteral reports whether any pattern contains a run of at least 3
// non-wildcard characters, which is required for the FTS trigram index to help.
func hasTrigramLiteral(patterns []string) bool {
	for _, p := range patterns {
		run := 0
		for _, r := range p {
			switch r {
			case '%', '_', '*', '?', '[', ']':
				run = 0
			default:
				run++
				if run >= 3 {
					return true
				}
			}
		}
	}
	return false
}

// NameFilterForSearch builds the name filter for a search, or nil when no name
// filtering applies (largest mode or no terms).
func NameFilterForSearch(opts SearchOptions, useWildcard, largest bool) *NameFilter {
	if largest || len(opts.Terms) == 0 {
		return nil
	}
	exactCase := opts.Conditions["exact"]
	filter := &NameFilter{
		JoinAnd:    opts.MatchAllTerms,
		ExactLower: !exactCase,
	}
	for _, t := range opts.Terms {
		if t == "" {
			continue
		}
		if p := BuildNameGlobPattern(t, opts.Quoted, useWildcard, exactCase); p != "" {
			filter.Exact = append(filter.Exact, p)
		}
		// Wildcard searches stay on the legacy path (name_fold GLOB without FTS).
		if useWildcard {
			continue
		}
		if exactCase {
			if p := BuildNameGlobPattern(t, opts.Quoted, false, true); p != "" {
				filter.FTS = append(filter.FTS, p)
			}
		} else if p := BuildNameLikePrefilter(t, opts.Quoted); p != "" {
			filter.FTS = append(filter.FTS, p)
		}
	}
	if len(filter.Exact) == 0 {
		return nil
	}
	filter.PrefilterLike = !exactCase
	filter.UseFTS = len(filter.FTS) > 0 && hasTrigramLiteral(filter.FTS)
	return filter
}
