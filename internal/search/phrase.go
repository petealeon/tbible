package search

import (
	"math"
	"slices"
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

// phraseHits returns every verse containing all of phrases, in ascending verse
// order, weighted like the posting lists a keyword query uses: each distinct
// phrase word scores once per verse, and a match earns the same bonus a
// text-verified phrase match does.
//
// A phrase is one unit of the query: its words never become separate posting
// lists, so "the lord" walks its members' postings once instead of building,
// intersecting and re-walking three lists of 24k, 8k and 6.5k entries.
func (ix *Index) phraseHits(phrases [][]string) []weighted {
	slot := make(map[string]int32, len(phrases))
	var entries []*tokenEntry
	var plans [][]int32
	width := 0
	for _, words := range phrases {
		if len(words) == 0 {
			continue
		}
		plan := make([]int32, len(words))
		for i, w := range words {
			s, ok := slot[w]
			if !ok {
				t := ix.findToken(w)
				if t < 0 {
					return nil
				}
				s = int32(len(entries))
				slot[w] = s
				entries = append(entries, &ix.tokens[t])
			}
			plan[i] = s
		}
		plans = append(plans, plan)
		width = max(width, len(plan))
	}
	if len(plans) == 0 {
		return nil
	}

	iters := make([]positionIter, len(entries))
	idf := make([]float64, len(entries))
	driver := 0
	for i, e := range entries {
		iters[i] = ix.positionIter(e)
		idf[i] = ix.idf(e)
		if e.docFreq < entries[driver].docFreq {
			driver = i
		}
	}

	// Drive from the rarest word: every candidate is one of its postings, and
	// each other word is advanced alongside it. Positions are decoded only for
	// verses where every word meets.
	bufs := make([][]uint16, len(entries))
	view := make([][]uint16, width)
	bonus := phraseBonus * float64(len(plans))
	it := &iters[driver]
	var out []weighted
	for it.advance() {
		verse := it.verse
		aligned := true
		for j := range iters {
			if j == driver {
				continue
			}
			if !iters[j].seek(verse) {
				aligned = false
				break
			}
		}
		if !aligned {
			continue
		}
		for j := range iters {
			bufs[j] = iters[j].positions(bufs[j])
		}
		match := true
		for _, plan := range plans {
			for i, s := range plan {
				view[i] = bufs[s]
			}
			if !phraseAt(view[:len(plan)]) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		var weight float64
		for j := range iters {
			weight += ix.tfScore(idf[j], posting{verse: verse, tf: uint16(iters[j].tf)})
		}
		out = append(out, weighted{verse: verse, weight: weight + bonus})
	}
	return out
}

// phraseAt reports whether the position lists contain a run one apart, which is
// what contiguous tokens mean.
func phraseAt(lists [][]uint16) bool {
	if len(lists) == 0 || len(lists[0]) == 0 {
		return false
	}
	for _, start := range lists[0] {
		ok := true
		for j := 1; j < len(lists); j++ {
			if !hasPosition(lists[j], int(start)+j) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func hasPosition(list []uint16, want int) bool {
	if want > math.MaxUint16 {
		return false
	}
	_, found := slices.BinarySearch(list, uint16(want))
	return found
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
