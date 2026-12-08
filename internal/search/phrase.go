package search

import (
	"unicode"
	"unicode/utf8"
)

// phrasePattern is one quoted phrase prepared for scanning. words holds folded
// tokens; fail is the KMP failure table that makes overlapping phrases (for
// example "a a b" inside "a a a b") match.
type phrasePattern struct {
	words []string
	fail  []int32
}

// phraseMatcher reports whether a text contains every phrase as a run of
// contiguous tokens.
//
// Verification used to normalise each candidate verse into one string and
// search it once per phrase. Normalising allocates a token slice, a joined
// string and two padded copies per verse, for every candidate and every
// phrase, and it was measured at ~3.2us and ten allocations for a single
// twenty-five-word verse: the whole cost of a phrase query. Folding and
// comparing tokens in place removes all of that, and the scan stops as soon as
// the last phrase has matched.
//
// A matcher is query state, not index state: build one per search and reuse it
// across candidate verses.
type phraseMatcher struct {
	pats    []phrasePattern
	state   []int32
	matched []bool
	done    int
}

// newPhraseMatcher prepares phrases for scanning. Each phrase must be a
// non-empty list of non-empty folded tokens, which is what ParseQuery produces.
func newPhraseMatcher(phrases [][]string) *phraseMatcher {
	m := &phraseMatcher{
		pats:    make([]phrasePattern, 0, len(phrases)),
		state:   make([]int32, len(phrases)),
		matched: make([]bool, len(phrases)),
	}
	for _, p := range phrases {
		if len(p) == 0 {
			continue
		}
		m.pats = append(m.pats, phrasePattern{words: p, fail: buildFail(p)})
	}
	return m
}

// buildFail fills the KMP failure table for words.
func buildFail(words []string) []int32 {
	fail := make([]int32, len(words))
	var k int32
	for i := 1; i < len(words); i++ {
		for k > 0 && words[i] != words[k] {
			k = fail[k-1]
		}
		if words[i] == words[k] {
			k++
		}
		fail[i] = k
	}
	return fail
}

// matches reports whether text contains every phrase. It resets its own state,
// so one matcher serves a whole result list.
func (m *phraseMatcher) matches(text string) bool {
	if len(m.pats) == 0 {
		return true
	}
	clear(m.matched)
	clear(m.state)
	m.done = 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !isTokenRune(r, size) {
			i += size
			continue
		}
		start := i
		for i < len(text) {
			r, size = utf8.DecodeRuneInString(text[i:])
			if !isTokenRune(r, size) {
				break
			}
			i += size
		}
		if m.advance(text[start:i]) {
			return true
		}
	}
	return false
}

// advance feeds one token to every unfinished phrase and reports whether that
// completed the last one.
func (m *phraseMatcher) advance(tok string) bool {
	for i := range m.pats {
		if m.matched[i] {
			continue
		}
		p := &m.pats[i]
		k := m.state[i]
		for k > 0 && !tokenEquals(tok, p.words[k]) {
			k = p.fail[k-1]
		}
		if tokenEquals(tok, p.words[k]) {
			k++
		}
		if int(k) == len(p.words) {
			m.matched[i] = true
			m.done++
			m.state[i] = 0
			if m.done == len(m.pats) {
				return true
			}
			continue
		}
		m.state[i] = k
	}
	return false
}

// isTokenRune reports whether r is part of a search token, matching the rules
// Tokenize uses: letters and digits, with malformed bytes separating tokens.
func isTokenRune(r rune, size int) bool {
	if r < utf8.RuneSelf {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	}
	if r == utf8.RuneError && size == 1 {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// tokenEquals reports whether the folded form of the source token raw equals
// the folded token want. ASCII folds to lower case only, so the common case is
// an in-place comparison; the general folding path (ligatures, diacritics) is
// reserved for the rare non-ASCII token.
func tokenEquals(raw, want string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] >= utf8.RuneSelf {
			return Fold(raw) == want
		}
	}
	if len(raw) != len(want) {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != want[i] {
			return false
		}
	}
	return true
}
