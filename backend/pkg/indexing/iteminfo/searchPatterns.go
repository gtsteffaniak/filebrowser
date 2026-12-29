package iteminfo

import (
	"slices"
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

// maxClassRangeExpansion bounds how many runes a single character-class range
// segment is expanded into when normalizing its member set. Wider ranges are
// written back unchanged (with their written endpoints) to keep pattern
// construction linear in the size of the written pattern.
const maxClassRangeExpansion = 65536

// writeNormalizedClassBody writes the body of a GLOB character class (the runes
// between '[' and ']') with each member normalized without composing neighboring
// members. An optional leading '^' negation is syntax and kept as written; the
// first remaining rune is a member even when it is ']'.
//
// Range segments follow SQLite's GLOB parser: a '-' joins the previous literal
// member and the next rune into an inclusive range, and is literal at the start
// of the class (after '[' or '[^') or immediately after a range closes. Ranges
// are expanded into the set of runes they match and each rune is normalized (or
// case-folded) individually, then the member set is written back as sorted,
// contiguous ranges and singletons. That preserves the exact normalized member
// set instead of widening, shrinking, or inverting a range by rewriting its
// endpoints: [U+212A-U+212B] matches the normalized forms of those two runes
// (K and U+00C5) rather than the wider [K-U+00C5] range, and [U+00C0-U+00D6]
// folds to [U+00E0-U+00F6] to match name_fold values.
//
// Emission keeps GLOB syntax unambiguous: ']' is written first (it is only a
// member in the first position), raw fallback ranges come next (before any
// extracted '-' member, so a literal '-' followed by the range's '-' forms the
// range), '-' is written before any other expanded member (it cannot act as a
// range separator there), and a literal '^' member is written last so it is not
// parsed as negation.
func writeNormalizedClassBody(b *strings.Builder, body []rune, exactCase bool) {
	negated := false
	if len(body) > 0 && body[0] == '^' {
		negated = true
		body = body[1:]
	}

	members := make(map[rune]struct{}, len(body))
	var rawRanges []string
	addMember := func(r rune) {
		members[normalizeClassMember(r, exactCase)] = struct{}{}
	}
	addRange := func(lo, hi rune) {
		if lo > hi {
			// SQLite GLOB matches the lower endpoint of a reversed range
			// literally; it is already in the member set as a literal.
			addMember(lo)
			return
		}
		if hi-lo > maxClassRangeExpansion {
			rawRanges = append(rawRanges, string(lo)+"-"+string(hi))
			return
		}
		for r := lo; r <= hi; r++ {
			addMember(r)
		}
	}

	pos := 0
	if pos < len(body) && body[pos] == ']' {
		addMember(']')
		pos++
	}
	var prior rune
	for pos < len(body) {
		r := body[pos]
		if r == '-' && prior > 0 && pos+1 < len(body) {
			addRange(prior, body[pos+1])
			prior = 0
			pos += 2
			continue
		}
		addMember(r)
		prior = r
		pos++
	}
	if len(members) == 0 && len(rawRanges) == 0 {
		return
	}

	if negated {
		b.WriteRune('^')
	}
	if _, ok := members[']']; ok {
		b.WriteRune(']')
		delete(members, ']')
	}
	for _, raw := range rawRanges {
		b.WriteString(raw)
	}
	if _, ok := members['-']; ok {
		b.WriteRune('-')
		delete(members, '-')
	}
	hasCaret := false
	if _, ok := members['^']; ok {
		hasCaret = true
		delete(members, '^')
	}

	runes := make([]rune, 0, len(members))
	for r := range members {
		runes = append(runes, r)
	}
	slices.Sort(runes)
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) && runes[j] == runes[j-1]+1 {
			j++
		}
		if j-i >= 3 {
			b.WriteRune(runes[i])
			b.WriteRune('-')
			b.WriteRune(runes[j-1])
			i = j
			continue
		}
		for ; i < j; i++ {
			b.WriteRune(runes[i])
		}
	}
	if hasCaret {
		b.WriteRune('^')
	}
}

// normalizeGlobPattern normalizes literal runs of a SQLite GLOB pattern while
// preserving character-class syntax. Normalizing a whole class would compose
// across class members (for example [e + combining acute] into [acute e]), so
// each member rune is normalized individually instead and class ranges are
// expanded to their normalized member sets. Unless exactCase is set, literal
// runs are case-folded to match name_fold and class members (including ranges)
// are folded per rune.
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
