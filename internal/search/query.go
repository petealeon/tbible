package search

import (
	"cmp"
	"math"
	"math/bits"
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
	// HitsOnly skips Result.AllMatches for callers that only display the top
	// hits. Total is still exact; the heatmap asks for the complete set when it
	// is actually shown.
	HitsOnly bool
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

// highlightWords lists the folded tokens a result should highlight: the query's
// terms and phrase members, deduped, with prefix markers removed.
func highlightWords(q Query) []string {
	words := append([]string(nil), q.Terms...)
	for _, p := range q.Phrases {
		words = append(words, p...)
	}
	words = dedupe(words)
	for i := range words {
		words[i] = strings.TrimSuffix(words[i], "*")
	}
	return words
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
	// AllMatches contains every match, including those beyond Hits, in
	// ascending verse order. The scores are exact, but the list is deliberately
	// not ranked: aggregating it (the heatmap) does not need the order, and
	// ranking tens of thousands of rows to display fifty was the most expensive
	// thing a common-word query did.
	AllMatches []Hit
	Total      int
	Relaxed    bool
	Query      Query
	// Words lists folded tokens that should be highlighted.
	Words []string
}

// Search runs q against the index. text returns the display text of a verse;
// it is only needed to verify phrases on an index without token positions, and
// may be nil for a query with no phrases or for an index that carries them.
func (ix *Index) Search(q Query, text func(int) string, opts Options) Result {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	res := Result{Query: q}

	// Every positive token must be present before scoring. Prefix entries are
	// expanded inside postingLists.
	//
	// On an index with token positions a phrase is one unit, matched exactly
	// from positions and never split into its members' posting lists. On an
	// index without them (packs published before the format carried positions)
	// the members stay ordinary conjuncts and are verified from verse text
	// afterwards.
	terms := append([]string(nil), q.Terms...)
	verifiable := len(q.Phrases) > 0 && text != nil
	var verify *phraseMatcher
	var phraseList []weighted
	if len(q.Phrases) > 0 {
		if ix.posBytes != nil {
			if phraseList = ix.phraseHits(q.Phrases); phraseList == nil {
				return res
			}
		} else {
			for _, p := range q.Phrases {
				terms = append(terms, p...)
			}
			if verifiable {
				verify = newPhraseMatcher(q.Phrases)
			}
		}
	}
	terms = dedupe(terms)
	if len(terms) == 0 && phraseList == nil {
		return res
	}

	lists := make([][]weighted, 0, len(terms)+1)
	for _, t := range terms {
		prefix := strings.HasSuffix(t, "*")
		t = strings.TrimSuffix(t, "*")
		l := ix.postingList(t, prefix)
		if len(l) == 0 {
			return res
		}
		lists = append(lists, l)
	}
	if phraseList != nil {
		lists = append(lists, phraseList)
	}
	if len(lists) == 0 {
		return res
	}

	hits := ix.intersect(lists, opts)
	// A quoted phrase is an exact requirement, not a bag of words relaxation
	// may discard: dropping it wholesale would return verses that do not
	// contain the phrase at all. Only ordinary terms take part in the
	// leave-one-out fallback below.
	phraseIdx := -1
	if phraseList != nil {
		phraseIdx = len(lists) - 1
	}
	if len(hits) == 0 && len(lists) > 1 {
		// Leave-one-out fallback: prefer verses that match all but one term
		// over a plain union, which lets a single common term dominate. Each
		// partition keeps the best score a verse earned, so the merge needs a
		// map only on this rare path.
		best := make(map[uint32]float64)
		for i := range lists {
			if i == phraseIdx {
				continue
			}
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
			// The map walk above is unordered; ranking relies on verse order.
			sortByVerse(hits)
		} else if phraseList != nil {
			// Every term is absent from the phrase's verses; show the phrase
			// matches rather than a union that abandons the quoted text.
			hits = phraseList
			res.Relaxed = true
		} else {
			hits = ix.union(lists, opts)
			res.Relaxed = len(hits) > 0
		}
	}
	if len(hits) == 0 {
		return res
	}

	// Exclusions, and the text-verified phrase check for indexes without
	// positions.
	excluded := ix.exclusionSet(q.Exclude)
	kept := hits[:0]
	for _, h := range hits {
		if _, bad := excluded[h.verse]; bad {
			continue
		}
		if verify != nil {
			if !verify.matches(text(int(h.verse))) {
				continue
			}
			h.weight += phraseBonus * float64(len(q.Phrases))
		}
		kept = append(kept, h)
	}
	hits = kept

	res.Total = len(hits)
	if !opts.HitsOnly {
		res.AllMatches = allMatches(hits)
	}
	res.Hits = topHits(hits, opts.Limit)
	res.Words = highlightWords(q)
	return res
}

type weighted struct {
	verse  uint32
	weight float64
}

const (
	bm25K1 = 1.2
	bm25B  = 0.75
	// phraseBonus is added to a verse's weight for each phrase it satisfies, so
	// an exact phrase match outranks a verse that merely holds the same words
	// apart. It applies whether the phrase was matched from token positions or
	// verified against verse text on a version 1 index.
	phraseBonus = 8
)

// allMatches copies the verse-ordered hits for callers that aggregate over the
// whole result set.
func allMatches(hits []weighted) []Hit {
	out := make([]Hit, len(hits))
	for i := range hits {
		out[i] = Hit{Verse: int(hits[i].verse), Score: hits[i].weight}
	}
	return out
}

// better reports whether a belongs before b in the ranked list.
func better(a, b weighted) bool {
	if a.weight != b.weight {
		return a.weight > b.weight
	}
	return a.verse < b.verse
}

// topHits returns the limit best hits in display order. Short result lists are
// ranked outright; longer ones keep their best limit in a worst-first heap, so a
// query matching 24k verses pays for 24k comparisons plus a sort of fifty rows
// instead of numbering and scattering every match.
func topHits(hits []weighted, limit int) []Hit {
	if limit <= 0 || len(hits) == 0 {
		return nil
	}
	if len(hits) <= limit {
		return rankHits(hits)
	}

	kept := make([]weighted, limit)
	copy(kept, hits[:limit])
	for i := limit/2 - 1; i >= 0; i-- {
		siftWorstDown(kept, i)
	}
	for _, h := range hits[limit:] {
		if better(h, kept[0]) {
			kept[0] = h
			siftWorstDown(kept, 0)
		}
	}
	slices.SortFunc(kept, func(a, b weighted) int {
		switch {
		case a.weight > b.weight:
			return -1
		case a.weight < b.weight:
			return 1
		}
		return cmp.Compare(a.verse, b.verse)
	})
	out := make([]Hit, len(kept))
	for i := range kept {
		out[i] = Hit{Verse: int(kept[i].verse), Score: kept[i].weight}
	}
	return out
}

// siftWorstDown restores the worst-first heap order below i. Children are
// sifted whenever the node is better than them, so the root always holds the
// weakest hit kept so far.
func siftWorstDown(h []weighted, i int) {
	for {
		worst := i
		if l := 2*i + 1; l < len(h) && better(h[worst], h[l]) {
			worst = l
		}
		if r := 2*i + 2; r < len(h) && better(h[worst], h[r]) {
			worst = r
		}
		if worst == i {
			return
		}
		h[i], h[worst] = h[worst], h[i]
		i = worst
	}
}

const rankHashMul = 0x9E3779B97F4A7C15

// rankHits orders hits by descending score, ties by ascending verse. hits must
// already be in ascending verse order, which every producer here guarantees.
//
// A comparator sort dominated the cost of a common-word query: pdqsort over
// 24k hits was ~3.3 ms of a ~7.5 ms keystroke. Scores are highly repetitive (a
// 24k-hit query holds only a few hundred distinct values), so ranking by
// counting is far cheaper than comparing: number the distinct scores, order
// just those keys, then scatter every hit into its run. Scores stay exact, and
// because the scatter walks the input in verse order, each run stays ascending
// so equal scores keep the canonical verse order.
func rankHits(hits []weighted) []Hit {
	out := make([]Hit, len(hits))
	if len(hits) == 0 {
		return out
	}

	// Open addressing keeps the distinct-score lookup out of the map runtime,
	// which costs more than the rest of the ranking together. A real key is
	// never zero: it is the complement of a non-negative float's bits.
	size := 8
	for size < 2*len(hits) {
		size <<= 1
	}
	mask := uint64(size - 1)
	shift := uint(64 - bits.Len(uint(size)) + 1)
	table := make([]uint64, size)
	slotOf := make([]int32, size)
	slots := make([]int32, len(hits))
	distinct := make([]uint64, 0, 64)
	for i := range hits {
		key := ^math.Float64bits(hits[i].weight)
		pos := (key * rankHashMul) >> shift
		for table[pos] != key {
			if table[pos] == 0 {
				table[pos] = key
				slotOf[pos] = int32(len(distinct))
				distinct = append(distinct, key)
				break
			}
			pos = (pos + 1) & mask
		}
		slots[i] = slotOf[pos]
	}

	// Ascending key order is descending score, because a positive float's bits
	// invert monotonically.
	rank := make([]int32, len(distinct))
	order := make([]int32, len(distinct))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int {
		return cmp.Compare(distinct[a], distinct[b])
	})
	for r, s := range order {
		rank[s] = int32(r)
	}

	// Counting sort: run offsets first, then place each hit in verse order so
	// the runs end up ascending.
	next := make([]int32, len(distinct)+1)
	for _, s := range slots {
		next[rank[s]+1]++
	}
	for i := 1; i < len(next); i++ {
		next[i] += next[i-1]
	}
	for i := range hits {
		r := rank[slots[i]]
		out[next[r]] = Hit{Verse: int(hits[i].verse), Score: hits[i].weight}
		next[r]++
	}
	return out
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
	sortByVerse(out)
	return out
}

// sortByVerse orders postings by verse, the order every caller here expects.
func sortByVerse(list []weighted) {
	slices.SortFunc(list, func(a, b weighted) int { return cmp.Compare(a.verse, b.verse) })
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
	if len(lists) == 1 && opts.Scope == ScopeAll {
		// The single list is freshly built by postingList and already
		// ascending, and the default scope admits every verse, so filtering
		// it into a copy only to read it once is wasted work.
		return lists[0]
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
