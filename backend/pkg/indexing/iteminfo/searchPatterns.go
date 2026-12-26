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

// normalizeGlobPattern normalizes literal runs of a SQLite GLOB pattern while
// leaving character classes intact: normalizing the whole pattern would compose
// bytes across class members (for example [e + combining acute] into [acute e]).
// Unless exactCase is set, literal runs are case-folded to match name_fold and
// class members are lowercased without NFC composition.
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
	for i := 0; i < len(runes); {
		switch runes[i] {
		case '*', '?':
			flushLiteral()
			b.WriteRune(runes[i])
			i++
		case '[':
			end := globClassEnd(runes, i)
			if end < 0 {
				// Unterminated class: treat the bracket as a literal character.
				literal = append(literal, runes[i])
				i++
				continue
			}
			flushLiteral()
			class := string(runes[i : end+1])
			if !exactCase {
				class = strings.ToLower(class)
			}
			b.WriteString(class)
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
// structure: only literal runs are normalized, character-class members are left untouched.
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
