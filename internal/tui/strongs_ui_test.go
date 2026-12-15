package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/petealeon/tbible/v2/internal/corpus"
	"github.com/petealeon/tbible/v2/internal/ref"
	"github.com/petealeon/tbible/v2/internal/search"
)

func TestStrongTagsAttachToTheirWords(t *testing.T) {
	text := "alpha beta gamma"
	spans := []corpus.StrongSpan{
		{Start: 0, End: 5, Number: 1},
		{Start: 6, End: 10, Number: 2},
	}
	// One italic span covers the whole verse: tags must still land after each
	// word instead of being collected at the end of the decorated segment.
	italics := []corpus.Span{{Start: 0, End: len(text)}}
	got := ansi.Strip(renderVerseRange(text, 0, len(text), italics, nil, spans, -1, true))
	want := "alpha·H0001 beta·H0002 gamma"
	if got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}

func TestMultiwordStrongTagAppearsAfterTheWholePhrase(t *testing.T) {
	text := "the world began"
	spans := []corpus.StrongSpan{{Start: 0, End: 9, Number: 1}}
	got := ansi.Strip(renderVerseRange(text, 0, len(text), nil, nil, spans, -1, true))
	want := "the world·H0001 began"
	if got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}

	// Splitting the phrase across lines must not duplicate its tag.
	first := ansi.Strip(renderVerseRange(text, 0, 4, nil, nil, spans, -1, true))
	second := ansi.Strip(renderVerseRange(text, 4, len(text), nil, nil, spans, -1, true))
	if strings.Contains(first, "H0001") {
		t.Fatalf("tag appeared before the phrase ended: %q", first)
	}
	if strings.Count(second, "H0001") != 1 {
		t.Fatalf("tag count after split = %d in %q", strings.Count(second, "H0001"), second)
	}
}

func TestActiveStrongTagIsStyled(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)

	text := "alpha beta"
	spans := []corpus.StrongSpan{
		{Start: 0, End: 5, Number: 1},
		{Start: 6, End: 10, Number: 2},
	}
	inactive := renderVerseRange(text, 0, len(text), nil, nil, spans, -1, true)
	active := renderVerseRange(text, 0, len(text), nil, nil, spans, 1, true)
	if inactive == active {
		t.Fatal("active Strong's tag was not highlighted")
	}
	if !strings.Contains(active, "beta") {
		t.Fatal("active render lost the highlighted word")
	}
}

func TestVerseWrapCountsInlineTagWidth(t *testing.T) {
	text := "one two three four five six seven eight"
	start := strings.Index(text, "three")
	spans := []corpus.StrongSpan{{Start: start, End: start + 5, Number: 5}}
	const width = 12

	var joined []string
	for _, rg := range wrapVerseRanges(text, width, spans, true) {
		line := ansi.Strip(renderVerseRange(text, rg.Start, rg.End, nil, nil, spans, -1, true))
		if w := displayWidth(line); w > width {
			t.Errorf("line %q is %d cells, want <= %d", line, w, width)
		}
		joined = append(joined, line)
	}
	if got := strings.Join(joined, " "); !strings.Contains(got, "three·H0005") {
		t.Fatalf("tagged word was lost: %q", got)
	}
}

func TestStrongWordCursorAndDictionary(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})

	m.handleReaderKey(keyMsg("s"))
	if !m.showStrongs {
		t.Fatal("s did not enable Strong's tags")
	}
	spans, idx, v, ok := m.focusedStrongs()
	if !ok || idx != 0 {
		t.Fatalf("focusedStrongs = %v, %d, %v", spans, idx, ok)
	}

	m.handleReaderKey(keyMsg("w"))
	spans, idx, v, ok = m.focusedStrongs()
	if !ok || idx != 1 {
		t.Fatalf("w did not move to the next word: %d, %v", idx, ok)
	}
	if summary := strings.Join(m.strongsSummary(v, 80), "\n"); !strings.Contains(summary, strongWord(v, spans[1])) {
		t.Fatalf("summary did not follow the focused word: %q", summary)
	}

	m.handleReaderKey(keyMsg("W"))
	if _, idx, _, _ = m.focusedStrongs(); idx != 0 {
		t.Fatalf("W did not move to the previous word: %d", idx)
	}

	m.handleReaderKey(keyMsg("d"))
	if !m.strongs.isOpen() {
		t.Fatal("d did not open Strong's Pane")
	}
	if m.strongs.isPinned() || m.strongs.tag != spans[0].Tag() {
		t.Fatalf("pane = %+v, want following mode on %s", m.strongs, spans[0].Tag())
	}

	// j still moves by verse while the pane is docked, and the pane follows to
	// the new verse's first tagged word.
	before := m.reader.verse
	m.handleReaderKey(keyMsg("j"))
	m.syncStrongsPanel()
	if m.reader.verse == before {
		t.Fatal("j did not move the reader while the pane was open")
	}

	m.handleReaderKey(keyMsg("esc"))
	if m.strongs.isOpen() {
		t.Fatal("Esc did not close Strong's Pane")
	}
}

func TestStrongFocusNeedsTaggedVerse(t *testing.T) {
	// Mark 9:43 is one of the few KJV verses with no Strong's spans, which
	// exercises the same guard as an installed translation without tags.
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 41, Chapter: 9, Verse: 43})
	m.handleReaderKey(keyMsg("s"))

	m.handleReaderKey(keyMsg("w"))
	if !strings.Contains(m.status, "No Strong's numbers") {
		t.Fatalf("w status = %q", m.status)
	}
	m.handleReaderKey(keyMsg("d"))
	if !m.statusErr || !strings.Contains(m.status, "No Strong's numbers") {
		t.Fatalf("d status = %q, err = %v", m.status, m.statusErr)
	}
}

func TestStrongFocusResetsWhenVerseChanges(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))
	m.handleReaderKey(keyMsg("w"))
	if _, idx, _, _ := m.focusedStrongs(); idx != 1 {
		t.Fatalf("setup focus = %d", idx)
	}

	m.handleReaderKey(keyMsg("j"))
	if _, idx, _, ok := m.focusedStrongs(); !ok || idx != 0 {
		t.Fatalf("focus did not reset on verse change: %d, %v", idx, ok)
	}
}

func TestStrongTagQueryListsVersesWithTheirWords(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("H7225")
	m.rebuild()

	if len(m.sections) == 0 || m.sections[0].title != "Verses" {
		t.Fatalf("first section = %+v, want Verses", m.sections)
	}
	for _, r := range m.flat {
		if r.kind == rowStrongs {
			t.Fatalf("exact tag query produced an entry row: %+v", r)
		}
		if r.kind != rowVerse {
			continue
		}
		if r.matchTag != "H7225" || r.matchWord == "" {
			t.Fatalf("verse row = %+v, want tag H7225 and a matched word", r)
		}
	}
	if m.lastResult.Total == 0 {
		t.Fatal("tag query found no verses")
	}
	if len(m.lastResult.AllMatches) != m.lastResult.Total {
		t.Fatalf("all matches = %d, total = %d", len(m.lastResult.AllMatches), m.lastResult.Total)
	}
	if len(m.lastResult.Hits) != m.lastResult.Total {
		t.Fatalf("hits = %d, total = %d", len(m.lastResult.Hits), m.lastResult.Total)
	}
	if m.resultKind != resultTag || m.resultTag != "H7225" {
		t.Fatalf("result kind = %d, tag = %q", m.resultKind, m.resultTag)
	}
	verses := 0
	for _, r := range m.flat {
		if r.kind == rowVerse {
			verses++
		}
	}
	if verses != m.lastResult.Total {
		t.Fatalf("verse rows = %d, total = %d", verses, m.lastResult.Total)
	}
	if r, ok := m.focusedRow(); !ok || r.kind != rowVerse {
		t.Fatalf("focused row = %+v, %v; want a verse", r, ok)
	}
	if !strings.Contains(m.interpretation, "H7225") {
		t.Fatalf("interpretation = %q", m.interpretation)
	}

	view := ansi.Strip(m.searchView())
	if !strings.Contains(view, "H7225") || !strings.Contains(view, m.flat[0].matchWord) {
		t.Fatalf("banner lost the entry or word: %q", firstLines(view, 8))
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

func TestBareNumberIsNotAStrongsQuery(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("7225")
	m.rebuild()
	for _, r := range m.flat {
		if r.kind == rowStrongs || r.matchTag != "" {
			t.Fatalf("bare number produced a Strong's result: %+v", r)
		}
	}
}

func TestStrongsHeadwordQuery(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("strongs:love")
	m.rebuild()

	entries := 0
	for _, r := range m.flat {
		if r.kind == rowStrongs {
			entries++
			if !strings.HasPrefix(r.key, "H") && !strings.HasPrefix(r.key, "G") {
				t.Fatalf("bad entry key %q", r.key)
			}
		}
	}
	if entries == 0 {
		t.Fatalf("headword query returned no entries: %q", m.interpretation)
	}
	if len(m.lastResult.AllMatches) != 0 {
		t.Fatal("headword query should not claim verse matches")
	}
	if m.resultKind != resultNone {
		t.Fatalf("headword result kind = %d", m.resultKind)
	}
}

func TestStrongsTagRespectsScope(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("G3056")
	m.rebuild()
	if m.lastResult.Total == 0 {
		t.Fatal("G3056 found no verses")
	}

	m.scope = search.ScopeOT
	m.rebuild()
	if m.lastResult.Total != 0 {
		t.Fatalf("G3056 in the Old Testament = %d", m.lastResult.Total)
	}

	m.scope = search.ScopeNT
	m.rebuild()
	if m.lastResult.Total == 0 {
		t.Fatalf("G3056 in the New Testament found no verses")
	}
}

func TestStrongsPaneOpensFromTagResultAndHeatmap(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("G3056")
	m.rebuild()
	m.resultsFocused = true
	if r, ok := m.focusedRow(); !ok || r.kind != rowVerse {
		t.Fatalf("focused row = %+v, %v; want a verse", r, ok)
	}
	m.handleSearchKey(keyMsg("d"))
	if !m.strongs.isOpen() || m.strongs.isPinned() || m.strongs.tag != "G3056" {
		t.Fatalf("pane = %+v, want following mode on G3056", m.strongs)
	}

	cmd, ok := m.handleStrongsPaneKey("H")
	if !ok || cmd != nil {
		t.Fatalf("H returned %v, %v", cmd, ok)
	}
	if m.strongs.isOpen() {
		t.Fatal("heatmap shortcut left the pane open")
	}
	if !m.heat.open || m.heat.report == nil {
		t.Fatal("H did not open the full heatmap")
	}
	if m.heat.report.Total != m.lastResult.Total {
		t.Fatalf("heatmap total = %d, search total = %d", m.heat.report.Total, m.lastResult.Total)
	}
	if m.input.Value() != "G3056" {
		t.Fatalf("heatmap shortcut changed the query to %q", m.input.Value())
	}
}

func TestStrongsPaneShowsAllVerses(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))
	m.handleReaderKey(keyMsg("d"))
	tag := m.strongs.tag
	if tag == "" {
		t.Fatal("pane has no tag")
	}
	cmd, ok := m.handleStrongsPaneKey("a")
	if !ok || cmd != nil {
		t.Fatalf("a returned %v, %v", cmd, ok)
	}
	if m.strongs.isOpen() {
		t.Fatal("a left the pane open")
	}
	if m.scr != screenSearch || !m.resultsFocused {
		t.Fatalf("screen = %v, focused = %v", m.scr, m.resultsFocused)
	}
	if m.input.Value() != tag {
		t.Fatalf("query = %q, want %q", m.input.Value(), tag)
	}
	if len(m.sections) == 0 || m.sections[0].title != "Verses" {
		t.Fatalf("first section = %+v, want Verses", m.sections)
	}
	if m.sel != 0 || m.scroll != 0 {
		t.Fatalf("selection = %d, scroll = %d; want the first verse at the top", m.sel, m.scroll)
	}
	if r, ok := m.focusedRow(); !ok || r.kind != rowVerse || r.matchTag != tag {
		t.Fatalf("focused row = %+v, %v; want a verse tagged %s", r, ok, tag)
	}
	if m.lastResult.Total == 0 || m.lastResult.Total != len(m.lastResult.AllMatches) {
		t.Fatalf("result total = %d, all = %d", m.lastResult.Total, len(m.lastResult.AllMatches))
	}
}

func TestStrongsSidebarSummaryHasNoKeyHints(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))
	_, _, v, ok := m.focusedStrongs()
	if !ok {
		t.Fatal("verse has no tagged words")
	}
	plain := strings.Join(m.strongsSummary(v, 28), "\n")
	if strings.Contains(plain, strongsOpenLabel) || strings.Contains(plain, strongsWordLabel) {
		t.Fatalf("sidebar summary still carries hints: %q", plain)
	}
	for _, line := range m.strongsSummary(v, 28) {
		if w := displayWidth(line); w > 28 {
			t.Fatalf("summary line %q is %d cells", ansi.Strip(line), w)
		}
	}
	hinted := strings.Join(m.strongsSummaryWithHints(v, 80), "\n")
	if !strings.Contains(hinted, strongsOpenLabel) || !strings.Contains(hinted, strongsWordLabel) {
		t.Fatalf("preview summary lost its hints: %q", hinted)
	}
}

func TestStrongsDockLayout(t *testing.T) {
	for _, width := range []int{40, 60, 78, 79, 89, 120, 200} {
		for _, height := range []int{5, 8, 12, 24, 40} {
			d := strongsDock(width, height)
			if d.bodyH < 1 || d.paneH < 1 {
				t.Fatalf("dock(%d,%d) = %+v", width, height, d)
			}
			if d.side {
				if d.bodyW < 40 || d.paneW < 36 || d.paneW > 44 {
					t.Fatalf("side dock(%d,%d) = %+v", width, height, d)
				}
				if d.bodyW+d.paneW+3 != width || d.bodyH != height || d.paneH != height {
					t.Fatalf("side geometry(%d,%d) = %+v", width, height, d)
				}
				continue
			}
			if d.bodyW != width || d.paneW != width || d.bodyH+d.paneH+1 != height {
				t.Fatalf("stacked geometry(%d,%d) = %+v", width, height, d)
			}
			if height >= 12 && d.bodyH < 4 {
				t.Fatalf("stacked body too short(%d,%d) = %+v", width, height, d)
			}
		}
	}
}

func TestStrongsContextKeepsHighlightedWord(t *testing.T) {
	text := "alpha beta gamma delta epsilon zeta eta theta iota kappa"
	start := strings.Index(text, "eta")
	span := corpus.StrongSpan{Start: start, End: start + 3, Number: 1}
	for _, width := range []int{16, 20, 28, 44} {
		line := ansi.Strip(mStrongsContext(text, span, width))
		if !strings.Contains(line, "eta") {
			t.Fatalf("width %d lost the word: %q", width, line)
		}
		if w := displayWidth(line); w > width {
			t.Fatalf("width %d rendered %d cells: %q", width, w, line)
		}
	}
}

func mStrongsContext(text string, span corpus.StrongSpan, width int) string {
	m := &model{}
	return m.strongsContextLine(text, span, width)
}

func TestStrongsPaneScrollsDefinition(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))
	m.handleReaderKey(keyMsg("d"))
	if m.strongs.scroll != 0 {
		t.Fatalf("initial scroll = %d", m.strongs.scroll)
	}
	m.handleStrongsPaneKey("pgdown")
	if m.strongs.scroll == 0 {
		t.Fatal("PgDn did not scroll the entry")
	}
	m.handleStrongsPaneKey("pgup")
	if m.strongs.scroll != 0 {
		t.Fatalf("PgUp did not return to the top: %d", m.strongs.scroll)
	}
	for height := 3; height <= 12; height++ {
		lines := m.strongsPaneLines(40, height)
		if len(lines) != height {
			t.Fatalf("pane height %d produced %d lines", height, len(lines))
		}
		if footer := ansi.Strip(lines[height-1]); !strings.Contains(footer, "Esc Close") {
			t.Fatalf("pane height %d lost its footer: %q", height, footer)
		}
	}
	m.handleStrongsPaneKey("esc")
	if m.strongs.isOpen() {
		t.Fatal("Esc did not close the pane")
	}
}

func TestReaderStrongsPaneFitsAndKeepsWord(t *testing.T) {
	for _, width := range []int{80, 120, 160} {
		m := testModel(t)
		m.width = width
		m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
		m.handleReaderKey(keyMsg("s"))
		m.handleReaderKey(keyMsg("d"))
		if !m.strongs.isOpen() {
			t.Fatalf("width %d: pane did not open", width)
		}
		view := ansi.Strip(m.readerView())
		if !strings.Contains(view, m.strongs.word) {
			t.Fatalf("width %d: pane lost the word %q", width, m.strongs.word)
		}
		if lines := strings.Count(view, "\n") + 1; lines > m.height {
			t.Fatalf("width %d: reader rendered %d lines, height %d", width, lines, m.height)
		}
	}
}

func TestSearchStrongsPaneFitsAndFollowsVerse(t *testing.T) {
	for _, width := range []int{80, 120, 160} {
		m := testModel(t)
		m.width = width
		m.input.SetValue("H7225")
		m.rebuild()
		m.resultsFocused = true
		m.handleSearchKey(keyMsg("d"))
		if !m.strongs.isOpen() || m.strongs.isPinned() {
			t.Fatalf("width %d: d on a verse left pane %+v", width, m.strongs)
		}
		view := ansi.Strip(m.searchView())
		if !strings.Contains(view, m.strongs.tag) {
			t.Fatalf("width %d: pane lost tag %q", width, m.strongs.tag)
		}
		if lines := strings.Count(view, "\n") + 1; lines > m.height {
			t.Fatalf("width %d: search rendered %d lines, height %d", width, lines, m.height)
		}
	}
}

func TestStrongsPaneKeyAlias(t *testing.T) {
	m := testModel(t)
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))

	m.handleReaderKey(keyMsg("K"))
	if !m.strongs.isOpen() {
		t.Fatal("K alias did not open the pane")
	}
	m.handleReaderKey(keyMsg("d"))
	if m.strongs.isOpen() {
		t.Fatal("d did not close an open pane")
	}
	m.handleReaderKey(keyMsg("K"))
	m.handleReaderKey(keyMsg("esc"))
	if m.strongs.isOpen() {
		t.Fatal("Esc did not close the pane")
	}
}

func TestStrongsVerseRowAndPreviewNameTheWord(t *testing.T) {
	m := testModel(t)
	m.input.SetValue("H7225")
	m.rebuild()
	m.resultsFocused = true
	word := m.flat[0].matchWord
	if word == "" {
		t.Fatal("first result has no matched word")
	}

	row := ansi.Strip(m.renderRow(&m.flat[0], 80, true))
	if !strings.Contains(row, "“"+word+"”") {
		t.Fatalf("result row did not name the word: %q", row)
	}
	preview := ansi.Strip(strings.Join(m.previewLines(80, 20), "\n"))
	if !strings.Contains(preview, "Strong's H7225 · “"+word+"”") {
		t.Fatalf("preview did not name the word: %q", firstLines(preview, 8))
	}
}

func TestStrongsHintsAreCanonical(t *testing.T) {
	m := testModel(t)
	m.width = 200
	m.openReference(ref.Reference{BookID: 43, Chapter: 3, Verse: 16})
	m.handleReaderKey(keyMsg("s"))

	reader := ansi.Strip(m.readerView())
	checkNoLegacyStrongsHints(t, reader)
	checkHintLabels(t, reader, strongsOpenLabel, strongsWordLabel)

	m.handleReaderKey(keyMsg("d"))
	reader = ansi.Strip(m.readerView())
	checkNoLegacyStrongsHints(t, reader)
	checkHintLabels(t, reader, strongsPaneKeys)
	pane := ansi.Strip(strings.Join(m.strongsPaneLines(200, 16), "\n"))
	checkNoLegacyStrongsHints(t, pane)
	checkHintLabels(t, pane, strongsPaneKeys)

	m.input.SetValue("H7225")
	m.rebuild()
	m.closeStrongs()
	m.resultsFocused = true
	search := ansi.Strip(m.searchView())
	checkNoLegacyStrongsHints(t, search)
	checkHintLabels(t, search, strongsOpenLabel, "H Heatmap")

	m.handleSearchKey(keyMsg("d"))
	search = ansi.Strip(m.searchView())
	checkNoLegacyStrongsHints(t, search)
	checkHintLabels(t, search, strongsPaneKeys)
}

func checkNoLegacyStrongsHints(t *testing.T, view string) {
	t.Helper()
	for _, legacy := range []string{"K pane", "a verses", "H map", "close pane"} {
		if strings.Contains(view, legacy) {
			t.Fatalf("view still says %q: %s", legacy, firstLines(view, 10))
		}
	}
}

func checkHintLabels(t *testing.T, view string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(view, want) {
			t.Fatalf("view lost %q: %s", want, firstLines(view, 10))
		}
	}
}
