package search

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
)

// Scope limits a search.
type Scope uint8

const (
	ScopeAll Scope = iota
	ScopeOT
	ScopeNT
	ScopeBook
)

// Options controls a search.
type Options struct {
	Scope  Scope
	BookID uint16
	Limit  int
}

// Query is a parsed search expression.
type Query struct {
	Raw      string
	Terms    []string
	Prefixes []string
	Phrases  [][]string
	Exclude  []string
	Scope    Scope
	BookID   uint16
}

// ParseQuery splits a query into terms, prefixes, phrases, and exclusions.
// Supported syntax is intentionally small:
//
//	word            exact token
//	word*           prefix
//	"exact phrase"  contiguous tokens
//	-word           exclusion
//
// Scope chips in the UI are the primary way to filter; callers may also set
// Query.Scope.
func ParseQuery(raw string) Query {
	q := Query{Raw: raw}
	runes := []rune(raw)
	var cur []rune
	var phrase []rune
	inQuote := false
	neg := false
	flush := func() {
		s := strings.TrimSpace(string(cur))
		cur = cur[:0]
		if s == "" {
			return
		}
		if inQuote {
			phrase = []rune(s)
			return
		}
		p := parseToken(s)
		if neg {
			q.Exclude = append(q.Exclude, p...)
			neg = false
			return
		}
		q.Terms = append(q.Terms, p...)
	}
	for _, r := range runes {
		if r == '"' {
			if inQuote {
				inQuote = false
				addPhrase(&q, string(phrase))
				phrase = phrase[:0]
			} else {
				flush()
				inQuote = true
			}
			continue
		}
		if inQuote {
			phrase = append(phrase, r)
			continue
		}
		if unicode.IsSpace(r) || r == ',' || r == ';' {
			flush()
			continue
		}
		if r == '-' && len(cur) == 0 {
			neg = true
			continue
		}
		cur = append(cur, r)
	}
	if inQuote {
		addPhrase(&q, string(phrase))
	} else {
		flush()
	}
	q.Terms = dedupe(q.Terms)
	q.Prefixes = dedupe(q.Prefixes)
	q.Exclude = dedupe(q.Exclude)
	return q
}

func parseToken(s string) []string {
	prefix := strings.HasSuffix(s, "*")
	if prefix {
		s = strings.TrimRight(s, "*")
	}
	toks := Tokenize(s)
	if len(toks) == 0 {
		return nil
	}
	if prefix {
		return []string{toks[len(toks)-1] + "*"}
	}
	return toks
}

func addPhrase(q *Query, s string) {
	toks := Tokenize(s)
	if len(toks) > 0 {
		q.Phrases = append(q.Phrases, toks)
	}
}

func dedupe(in []string) []string {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// MatchesToken reports whether a folded token matches a positive query term,
// prefix, or phrase member. Excluded terms never match.
func (q Query) MatchesToken(tok string) bool {
	if tok == "" {
		return false
	}
	match := func(t string) bool {
		if strings.HasSuffix(t, "*") {
			p := strings.TrimSuffix(t, "*")
			return p != "" && strings.HasPrefix(tok, p)
		}
		return t == tok
	}
	for _, t := range q.Terms {
		if match(t) {
			return true
		}
	}
	for _, p := range q.Prefixes {
		if p != "" && strings.HasPrefix(tok, p) {
			return true
		}
	}
	for _, phrase := range q.Phrases {
		for _, t := range phrase {
			if match(t) {
				return true
			}
		}
	}
	return false
}

// Hit is one ranked verse.
type Hit struct {
	Verse int
	Score float64
}

// Result is the outcome of a search.
type Result struct {
	// Hits is the ranked, limited result list intended for display.
	Hits []Hit
	// AllHits contains every ranked match, including any beyond Hits. It lets
	// callers aggregate the complete result set without rerunning the search.
	AllHits []Hit
	Total   int
	Relaxed bool
	Query   Query
	// Words lists folded tokens that should be highlighted.
	Words []string
}

// Search runs q against the index. text returns the display text of a verse;
// it is required for exact-phrase verification and may be nil when the query
// has no phrases.
func (ix *Index) Search(q Query, text func(int) string, opts Options) Result {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	res := Result{Query: q}

	// Every positive token, including phrase members, must be present before
	// scoring. Prefix entries are expanded inside postingLists.
	terms := append([]string(nil), q.Terms...)
	for _, p := range q.Phrases {
		terms = append(terms, p...)
	}
	terms = dedupe(terms)
	if len(terms) == 0 {
		return res
	}

	lists := make([][]weighted, 0, len(terms))
	for _, t := range terms {
		prefix := strings.HasSuffix(t, "*")
		t = strings.TrimSuffix(t, "*")
		l := ix.postingList(t, prefix)
		if len(l) == 0 {
			return res
		}
		lists = append(lists, l)
	}

	hits := ix.intersect(lists, opts)
	if len(hits) == 0 && len(lists) > 1 {
		// Leave-one-out fallback: prefer verses that match all but one term
		// over a plain union, which lets a single common term dominate. Each
		// partition keeps the best score a verse earned, so the merge needs a
		// map only on this rare path.
		best := make(map[uint32]float64)
		for i := range lists {
			part := make([][]weighted, 0, len(lists)-1)
			part = append(part, lists[:i]...)
			part = append(part, lists[i+1:]...)
			for _, h := range ix.intersect(part, opts) {
				if cur, ok := best[h.verse]; !ok || h.weight > cur {
					best[h.verse] = h.weight
				}
			}
		}
		if len(best) > 0 {
			res.Relaxed = true
			hits = make([]weighted, 0, len(best))
			for v, s := range best {
				hits = append(hits, weighted{verse: v, weight: s})
			}
		} else {
			hits = ix.union(lists, opts)
			res.Relaxed = len(hits) > 0
		}
	}
	if len(hits) == 0 {
		return res
	}

	// Phrase verification and exclusions.
	excluded := ix.exclusionSet(q.Exclude)
	verify := len(q.Phrases) > 0 && text != nil
	kept := hits[:0]
	for _, h := range hits {
		if _, bad := excluded[h.verse]; bad {
			continue
		}
		if verify {
			if !containsAllPhrases(text(int(h.verse)), q.Phrases) {
				continue
			}
			h.weight += 8 * float64(len(q.Phrases))
		}
		kept = append(kept, h)
	}
	hits = kept

	res.Total = len(hits)
	all := make([]Hit, len(hits))
	for i, h := range hits {
		all[i] = Hit{Verse: int(h.verse), Score: h.weight}
	}
	slices.SortFunc(all, compareHits)
	res.AllHits = all
	if len(all) > opts.Limit {
		all = all[:opts.Limit]
	}
	res.Hits = all
	res.Words = terms
	for i := range res.Words {
		res.Words[i] = strings.TrimSuffix(res.Words[i], "*")
	}
	return res
}

type weighted struct {
	verse  uint32
	weight float64
}

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// compareHits orders hits by descending score, then ascending verse, so ties
// are presented in canonical order. The comparisons are written out rather
// than routed through cmp.Compare because this runs O(n log n) times for every
// keystroke and the generic call is not inlined.
func compareHits(a, b Hit) int {
	switch {
	case a.Score > b.Score:
		return -1
	case a.Score < b.Score:
		return 1
	case a.Verse < b.Verse:
		return -1
	case a.Verse > b.Verse:
		return 1
	}
	return 0
}

// idf is fixed for a term, so it is computed once per token rather than once
// per posting.
func (ix *Index) idf(e *tokenEntry) float64 {
	n := float64(ix.verseCount)
	df := float64(e.docFreq)
	return math.Log(1 + (n-df+0.5)/(df+0.5))
}

func (ix *Index) tfScore(idf float64, p posting) float64 {
	if int(p.verse) >= len(ix.docLen) {
		return 0
	}
	tf := float64(p.tf)
	dl := float64(ix.docLen[p.verse])
	avg := ix.avgLen
	if avg <= 0 {
		avg = 1
	}
	tfNorm := tf * (bm25K1 + 1) / (tf + bm25K1*(1-bm25B+bm25B*dl/avg))
	return idf * tfNorm
}

func (ix *Index) postingList(token string, prefix bool) []weighted {
	if !prefix {
		i := ix.findToken(token)
		if i < 0 {
			return nil
		}
		e := &ix.tokens[i]
		idf := ix.idf(e)
		out := make([]weighted, int(e.docFreq))
		j := 0
		ix.forEachPosting(e, func(p posting) {
			out[j] = weighted{verse: p.verse, weight: ix.tfScore(idf, p)}
			j++
		})
		return out
	}
	lo, hi := ix.prefixRange(token)
	merged := make(map[uint32]float64)
	for i := lo; i < hi; i++ {
		e := &ix.tokens[i]
		idf := ix.idf(e)
		ix.forEachPosting(e, func(p posting) {
			merged[p.verse] += ix.tfScore(idf, p) * 0.75
		})
	}
	out := make([]weighted, 0, len(merged))
	for v, w := range merged {
		out = append(out, weighted{verse: v, weight: w})
	}
	slices.SortFunc(out, func(a, b weighted) int { return cmp.Compare(a.verse, b.verse) })
	return out
}

func (ix *Index) allowed(v uint32, opts Options) bool {
	if int(v) >= len(ix.verseBook) {
		return false
	}
	switch opts.Scope {
	case ScopeOT:
		return ix.verseBook[v] >= 1 && ix.verseBook[v] <= 39
	case ScopeNT:
		return ix.verseBook[v] >= 40 && ix.verseBook[v] <= 66
	case ScopeBook:
		return ix.verseBook[v] == opts.BookID
	default:
		return true
	}
}

// intersect returns the verses present in every list with their weights summed,
// in ascending verse order. Every postingList is already ascending, so this
// walks the lists in step instead of building a hash map per pair.
func (ix *Index) intersect(lists [][]weighted, opts Options) []weighted {
	if len(lists) == 0 {
		return nil
	}
	// Start from the shortest list: every candidate must appear in it.
	shortest := 0
	for i := range lists {
		if len(lists[i]) < len(lists[shortest]) {
			shortest = i
		}
	}
	cur := make([]weighted, 0, len(lists[shortest]))
	for _, p := range lists[shortest] {
		if ix.allowed(p.verse, opts) {
			cur = append(cur, p)
		}
	}
	for i, list := range lists {
		if i == shortest || len(cur) == 0 {
			continue
		}
		cur = intersectSorted(cur, list)
	}
	return cur
}

// intersectSorted keeps the verses cur and list share, summing their weights.
// Both are ascending by verse, so one pass suffices; it compacts cur in place.
func intersectSorted(cur, list []weighted) []weighted {
	out := cur[:0]
	i, j := 0, 0
	for i < len(cur) && j < len(list) {
		switch a, b := cur[i].verse, list[j].verse; {
		case a < b:
			i++
		case a > b:
			j++
		default:
			out = append(out, weighted{verse: a, weight: cur[i].weight + list[j].weight})
			i++
			j++
		}
	}
	return out
}

// union returns every posting from lists in ascending verse order with weights
// summed per verse.
func (ix *Index) union(lists [][]weighted, opts Options) []weighted {
	total := 0
	for _, list := range lists {
		total += len(list)
	}
	if total == 0 {
		return nil
	}
	all := make([]weighted, 0, total)
	for _, list := range lists {
		all = append(all, list...)
	}
	slices.SortFunc(all, func(a, b weighted) int { return cmp.Compare(a.verse, b.verse) })
	merged := all[:0]
	for _, p := range all {
		if n := len(merged); n > 0 && merged[n-1].verse == p.verse {
			merged[n-1].weight += p.weight
			continue
		}
		merged = append(merged, p)
	}
	kept := merged[:0]
	for _, p := range merged {
		if ix.allowed(p.verse, opts) {
			kept = append(kept, p)
		}
	}
	return kept
}

func (ix *Index) exclusionSet(terms []string) map[uint32]struct{} {
	out := make(map[uint32]struct{})
	for _, t := range terms {
		prefix := strings.HasSuffix(t, "*")
		t = strings.TrimSuffix(t, "*")
		for _, p := range ix.postingList(t, prefix) {
			out[p.verse] = struct{}{}
		}
	}
	return out
}

func containsAllPhrases(text string, phrases [][]string) bool {
	norm := " " + Normalize(text) + " "
	for _, p := range phrases {
		if !strings.Contains(norm, " "+strings.Join(p, " ")+" ") {
			return false
		}
	}
	return true
}

// Suggest returns dictionary terms starting with prefix, useful for
// diagnostics and future autocomplete.
func (ix *Index) Suggest(prefix string, limit int) []string {
	if limit <= 0 || prefix == "" {
		return nil
	}
	lo, hi := ix.prefixRange(prefix)
	if hi-lo > limit {
		hi = lo + limit
	}
	out := make([]string, 0, hi-lo)
	for i := lo; i < hi; i++ {
		out = append(out, ix.tokens[i].token)
	}
	return out
}
