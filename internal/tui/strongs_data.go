package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/petealeon/tbible/v2/internal/corpus"
	"github.com/petealeon/tbible/v2/internal/embedded"
	"github.com/petealeon/tbible/v2/internal/ref"
	"github.com/petealeon/tbible/v2/internal/search"
	"github.com/petealeon/tbible/v2/internal/strongs"
)

// strongsReadyMsg delivers the lexicon parsed off the UI goroutine.
type strongsReadyMsg struct {
	dict *strongs.Dictionary
	err  error
}

// loadStrongs parses the embedded lexicon in the background. Decompressing and
// decoding it costs roughly 100 ms, long enough to be a visible pause at
// startup, so the first frame draws with corpus-supplied tags only and the
// dictionary summaries fill in once this completes.
func loadStrongs() tea.Cmd {
	return func() tea.Msg {
		dict, err := embedded.Strongs()
		return strongsReadyMsg{dict: dict, err: err}
	}
}

// dictionary returns the lexicon, loading it on first use. Startup prefetches
// it in the background, and this guarantees a summary drawn before that lands
// still resolves instead of silently going missing.
func (m *model) dictionary() *strongs.Dictionary {
	if m.strongsDict == nil {
		dict, err := embedded.Strongs()
		if err != nil {
			return nil
		}
		m.strongsDict = dict
	}
	return m.strongsDict
}

// concordance builds the Strong's occurrence table for the active translation
// on first use. Switching translations swaps corpora, so the cache is keyed on
// the corpus pointer.
func (m *model) concordance() *strongs.Concordance {
	if m.strongsConc == nil || m.strongsConcBible != m.bible {
		m.strongsConc = strongs.NewConcordance(m.bible)
		m.strongsConcBible = m.bible
	}
	return m.strongsConc
}

func verseFocusKey(id string, v *corpus.Verse) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%s|%d:%d:%d", id, v.BookID, v.Chapter, v.Number)
}

// activeStrongsIndex returns the inline focus for v. It is a pure read: the
// focus is anchored to a verse key, so a new verse starts at zero without any
// render path having to write model state.
func (m *model) activeStrongsIndex(v *corpus.Verse) int {
	if v == nil {
		return -1
	}
	spans := v.Strongs()
	if len(spans) == 0 {
		return -1
	}
	idx := 0
	if verseFocusKey(m.translationID, v) == m.strongsFocusVerse {
		idx = m.strongsFocus
	}
	return min(max(idx, 0), len(spans)-1)
}

// spanIndexForTag finds the first span in v carrying tag.
func spanIndexForTag(spans []corpus.StrongSpan, tag string) int {
	greek, n, ok := strongs.ParseTag(tag)
	if !ok {
		return -1
	}
	for i, s := range spans {
		if s.Greek == greek && s.Number == n {
			return i
		}
	}
	return -1
}

// focusedStrongs resolves the tagged words for the currently focused verse.
// The word cursor is independent of any search result: the pane decides
// separately whether it is following a tag or an ordinary word.
func (m *model) focusedStrongs() ([]corpus.StrongSpan, int, *corpus.Verse, bool) {
	_, v, ok := m.focusedVerse()
	if !ok || v == nil {
		return nil, -1, nil, false
	}
	spans := v.Strongs()
	if len(spans) == 0 {
		return nil, -1, nil, false
	}
	return spans, m.activeStrongsIndex(v), v, true
}

func strongWord(v *corpus.Verse, s corpus.StrongSpan) string {
	if v == nil || s.Start < 0 || s.End <= s.Start || s.End > len(v.Text) {
		return ""
	}
	return v.Text[s.Start:s.End]
}

// matchedWords returns the distinct surface forms in v that carry tag. A verse
// repeating a number is reported once; two different forms are both useful.
func matchedWords(v *corpus.Verse, tag string) string {
	greek, n, ok := strongs.ParseTag(tag)
	if !ok || v == nil {
		return ""
	}
	var words []string
	seen := make(map[string]bool)
	for _, s := range v.Strongs() {
		if s.Greek != greek || s.Number != n {
			continue
		}
		word := strongWord(v, s)
		if word == "" || seen[word] {
			continue
		}
		seen[word] = true
		words = append(words, word)
	}
	if len(words) > 2 {
		words = append(words[:2], fmt.Sprintf("+%d", len(words)-2))
	}
	return strings.Join(words, "/")
}

func (m *model) scopeAllowsBook(bookID uint16) bool {
	bk := m.bible.BookByID(bookID)
	if bk == nil {
		return false
	}
	switch m.scope {
	case search.ScopeOT:
		return bk.Testament == 0
	case search.ScopeNT:
		return bk.Testament == 1
	case search.ScopeBook:
		return bookID == m.scopeBook
	default:
		return true
	}
}

// strongsResult turns a tag into a normal result set. Every match is stored so
// the full heatmap works without rerunning a word search over an empty query.
func (m *model) strongsResult(tag string) search.Result {
	var res search.Result
	greek, n, ok := strongs.ParseTag(tag)
	if !ok {
		return res
	}
	occ := m.concordance().Lookup(greek, n)
	hits := make([]search.Hit, 0, len(occ.Verses))
	for _, vi := range occ.Verses {
		if int(vi) >= len(m.bible.Verses) {
			continue
		}
		v := &m.bible.Verses[vi]
		if !m.scopeAllowsBook(v.BookID) {
			continue
		}
		hits = append(hits, search.Hit{Verse: int(vi), Score: 1})
	}
	res.Total = len(hits)
	res.AllMatches = hits
	res.Hits = hits
	return res
}

type strongsBookCount struct {
	name   string
	verses int
}

type strongsStats struct {
	occurrences int
	verses      int
	ot, nt      int
	first       ref.Reference
	top         []strongsBookCount
}

// strongsStats summarises a number across the whole translation. Scope only
// filters the verse list and the heatmap; the pane describes the entry itself.
func (m *model) strongsStats(tag string) strongsStats {
	var st strongsStats
	greek, n, ok := strongs.ParseTag(tag)
	if !ok {
		return st
	}
	occ := m.concordance().Lookup(greek, n)
	st.occurrences = occ.Count
	st.verses = len(occ.Verses)
	counts := make(map[uint16]int)
	for i, vi := range occ.Verses {
		if int(vi) >= len(m.bible.Verses) {
			continue
		}
		v := &m.bible.Verses[vi]
		if i == 0 {
			st.first = ref.Reference{BookID: v.BookID, Chapter: v.Chapter, Verse: v.Number}
		}
		bk := m.bible.BookByID(v.BookID)
		if bk != nil && bk.Testament == 1 {
			st.nt++
		} else {
			st.ot++
		}
		counts[v.BookID]++
	}
	st.top = make([]strongsBookCount, 0, 3)
	for id, verses := range counts {
		name := fmt.Sprintf("Book %d", id)
		if bk := m.bible.BookByID(id); bk != nil {
			name = bk.Name
		}
		st.top = append(st.top, strongsBookCount{name: name, verses: verses})
	}
	sort.SliceStable(st.top, func(i, j int) bool {
		if st.top[i].verses != st.top[j].verses {
			return st.top[i].verses > st.top[j].verses
		}
		return st.top[i].name < st.top[j].name
	})
	if len(st.top) > 3 {
		st.top = st.top[:3]
	}
	return st
}

// strongsStatsCompact is the one-line stat form used by short panes.
func strongsStatsCompact(st strongsStats, width int) string {
	if st.verses == 0 {
		return mutedStyle.Render(truncateANSI("No tagged verses in this translation.", width))
	}
	return mutedStyle.Render(truncateANSI(fmt.Sprintf("%s · %d occurrences · OT %d · NT %d", verseCount(st.verses), st.occurrences, st.ot, st.nt), width))
}

// strongsStatsLines is shared by the pane and the search preview.
func (m *model) strongsStatsLines(st strongsStats, width int) []string {
	if st.verses == 0 {
		return []string{"", mutedStyle.Render("No tagged verses in this translation.")}
	}
	lines := []string{
		"",
		mutedStyle.Render(truncateANSI(fmt.Sprintf("%s · %d occurrences", verseCount(st.verses), st.occurrences), width)),
		mutedStyle.Render(truncateANSI(fmt.Sprintf("OT %d · NT %d · from %s", st.ot, st.nt, m.translationLabel()), width)),
	}
	if len(st.top) > 0 {
		var parts []string
		for _, b := range st.top {
			parts = append(parts, fmt.Sprintf("%s %d", b.name, b.verses))
		}
		lines = append(lines, mutedStyle.Render(truncateANSI("Top: "+strings.Join(parts, " · "), width)))
	}
	if st.first.BookID != 0 {
		lines = append(lines, mutedStyle.Render(truncateANSI("First: "+st.first.Label(m.bible), width)))
	}
	return lines
}

// strongsRowSummary is the one-line stat shown on a headword search row.
func (m *model) strongsRowSummary(tag string) string {
	st := m.strongsStats(tag)
	if st.verses == 0 {
		return "No tagged verses in this translation"
	}
	s := fmt.Sprintf("%s · %d occurrences", verseCount(st.verses), st.occurrences)
	if st.first.BookID != 0 {
		s += " · first " + st.first.Label(m.bible)
	}
	return s
}
