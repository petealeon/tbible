package strongs

import "strings"

// QueryKind distinguishes a number lookup from a lexicon headword search.
type QueryKind uint8

const (
	// QueryTag looks up an exact number such as H7225 or G3056.
	QueryTag QueryKind = iota
	// QueryHeadword searches lemma, transliteration, and gloss.
	QueryHeadword
)

// Query is a parsed Strong's search expression.
type Query struct {
	Kind   QueryKind
	Greek  bool
	Number uint16
	Tag    string // canonical tag for QueryTag, e.g. H7225
	Term   string // folded search term for QueryHeadword
}

// ParseQuery recognises the omnibox forms for Strong's lookups:
//
//	H7225       exact number
//	G3056       exact number
//	strongs:H7225
//	strongs:love
//
// Anything else is not a Strong's query, including a bare number such as 7225,
// which stays a chapter or verse reference.
func ParseQuery(raw string) (Query, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Query{}, false
	}
	if len(s) >= len("strongs:") && strings.EqualFold(s[:len("strongs:")], "strongs:") {
		term := strings.TrimSpace(s[len("strongs:"):])
		if term == "" {
			return Query{}, false
		}
		if greek, n, ok := tagToken(term); ok {
			return Query{Kind: QueryTag, Greek: greek, Number: n, Tag: FormatTag(greek, n)}, true
		}
		return Query{Kind: QueryHeadword, Term: term}, true
	}
	if greek, n, ok := tagToken(s); ok {
		return Query{Kind: QueryTag, Greek: greek, Number: n, Tag: FormatTag(greek, n)}, true
	}
	return Query{}, false
}

// tagToken reports whether s is a single H/G number token such as H7225. A
// trailing letter is tolerated because the source lexicons carry extended
// numbers such as H7225G, which fold into their base number.
func tagToken(s string) (greek bool, n uint16, ok bool) {
	if strings.ContainsAny(s, " \t\n\r") {
		return false, 0, false
	}
	if len(s) < 2 || (s[0] != 'H' && s[0] != 'h' && s[0] != 'G' && s[0] != 'g') {
		return false, 0, false
	}
	i := 1
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 1 {
		return false, 0, false
	}
	for ; i < len(s); i++ {
		if !isASCIILetter(s[i]) {
			return false, 0, false
		}
	}
	return ParseTag(s)
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
