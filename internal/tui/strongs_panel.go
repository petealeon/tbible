package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/petealeon/tbible/v2/internal/corpus"
	"github.com/petealeon/tbible/v2/internal/embedded"
	"github.com/petealeon/tbible/v2/internal/ref"
	"github.com/petealeon/tbible/v2/internal/strongs"
)

// strongsMode is the pane's state. Following panes track the focused verse;
// pinned panes stay on the entry opened from a lexicon result row.
type strongsMode uint8

const (
	paneClosed strongsMode = iota
	paneFollowing
	panePinned
)

type strongsPanel struct {
	mode strongsMode
	// followTag keeps a following pane on the number it was opened from, so
	// moving through a tag's verse list does not drift to other words.
	followTag string
	tag       string
	word      string
	ref       ref.Reference
	text      string
	span      corpus.StrongSpan
	scroll    int
	noTags    bool
}

func (p strongsPanel) isOpen() bool   { return p.mode != paneClosed }
func (p strongsPanel) isPinned() bool { return p.mode == panePinned }

// toggleStrongs shows or hides inline Strong's numbers. When enabled it also
// focuses the first tagged word in the current verse.
func (m *model) toggleStrongs() tea.Cmd {
	m.showStrongs = !m.showStrongs
	m.reader.showStrongs = m.showStrongs
	if !m.showStrongs {
		m.closeStrongs()
		m.setStatus("Strong's numbers off", false)
		return m.SaveSettings()
	}
	if spans, _, _, ok := m.focusedStrongs(); ok {
		m.setStatus(fmt.Sprintf("Strong's on · %d tagged words · %s", len(spans), withStrongsHints("")), false)
	} else {
		m.setStatus("Strong's on · "+withStrongsHints(""), false)
	}
	if m.strongsDict == nil {
		return tea.Batch(m.SaveSettings(), loadStrongs())
	}
	return m.SaveSettings()
}

// moveStrongsFocus cycles the highlighted tagged word without moving the verse
// cursor. j/k still move by verse, so word navigation gets its own keys.
func (m *model) moveStrongsFocus(delta int) tea.Cmd {
	if !m.showStrongs {
		m.setStatus("Strong's numbers are off · press s", false)
		return nil
	}
	spans, idx, v, ok := m.focusedStrongs()
	if !ok {
		m.setStatus("No Strong's numbers in this verse or translation", false)
		return nil
	}
	if len(spans) == 1 {
		m.setStatus("Only one tagged word in this verse", false)
		return nil
	}
	next := (idx + delta + len(spans)) % len(spans)
	m.strongsFocus = next
	m.strongsFocusVerse = verseFocusKey(m.translationID, v)
	// An explicit word move changes the pane from following the result's tag
	// to following the word cursor.
	if m.strongs.mode == paneFollowing {
		m.strongs.followTag = ""
	}
	m.setStatus(fmt.Sprintf("Strong's word %d/%d · %s", next+1, len(spans), strongsOpenLabel), false)
	return nil
}

// openStrongs docks the dictionary on the inline-focused word. On a tag result
// the word carrying that number is preferred, even if the word cursor is on a
// different span of the verse.
func (m *model) openStrongs(v *corpus.Verse) tea.Cmd {
	spans, idx, focused, ok := m.focusedStrongs()
	if ok && focused != nil {
		v = focused
	} else {
		if v == nil || len(v.Strongs()) == 0 {
			m.setStatus("No Strong's numbers in this verse", true)
			return nil
		}
		spans, idx = v.Strongs(), 0
	}
	if len(spans) == 0 {
		m.setStatus("No Strong's numbers in this verse", true)
		return nil
	}
	dict, err := embedded.Strongs()
	if err != nil {
		m.setStatus("Dictionary unavailable: "+err.Error(), true)
		return nil
	}
	m.strongsDict = dict
	followTag := ""
	if m.resultKind == resultTag && m.resultTag != "" {
		followTag = m.resultTag
		if i := spanIndexForTag(spans, followTag); i >= 0 {
			idx = i
		}
	}
	idx = min(max(idx, 0), len(spans)-1)
	s := spans[idx]
	m.strongs = strongsPanel{
		mode:      paneFollowing,
		followTag: followTag,
		tag:       s.Tag(),
		word:      strongWord(v, s),
		ref:       ref.Reference{BookID: v.BookID, Chapter: v.Chapter, Verse: v.Number},
		text:      v.Text,
		span:      s,
	}
	// Keep the inline highlight in step with the pane selection.
	m.strongsFocus = idx
	m.strongsFocusVerse = verseFocusKey(m.translationID, v)
	return nil
}

// openStrongsTag docks a pinned lexicon entry, used by headword search rows.
// Its context comes from the first tagged verse in the current translation.
func (m *model) openStrongsTag(tag string) tea.Cmd {
	greek, n, ok := strongs.ParseTag(tag)
	if !ok {
		m.setStatus("Not a Strong's number", true)
		return nil
	}
	p := strongsPanel{mode: panePinned, tag: strongs.FormatTag(greek, n)}
	occ := m.concordance().Lookup(greek, n)
	if len(occ.Verses) > 0 {
		v := &m.bible.Verses[occ.Verses[0]]
		p.ref = ref.Reference{BookID: v.BookID, Chapter: v.Chapter, Verse: v.Number}
		p.text = v.Text
		for i, s := range v.Strongs() {
			if s.Greek == greek && s.Number == n {
				p.span, p.word = s, strongWord(v, s)
				m.strongsFocus = i
				m.strongsFocusVerse = verseFocusKey(m.translationID, v)
				break
			}
		}
	}
	m.strongs = p
	return nil
}

func (m *model) closeStrongs() {
	m.strongs = strongsPanel{}
}

// syncStrongsPanel makes a following pane track the focused verse and inline
// word. On a verse without tags it keeps the last entry and flags the reason,
// so moving through untagged text does not flash an empty pane. Called from
// Update, never from View.
func (m *model) syncStrongsPanel() {
	if !m.strongs.isOpen() || m.strongs.isPinned() {
		return
	}
	spans, idx, v, ok := m.focusedStrongs()
	if !ok || spans == nil {
		return
	}
	if len(spans) == 0 {
		m.strongs.noTags = true
		return
	}
	if tag := m.strongs.followTag; tag != "" {
		if i := spanIndexForTag(spans, tag); i >= 0 {
			idx = i
			// Keep the inline highlight on the same word as the pane.
			m.strongsFocus, m.strongsFocusVerse = i, verseFocusKey(m.translationID, v)
		}
	}
	idx = min(max(idx, 0), len(spans)-1)
	s := spans[idx]
	if s.Tag() != m.strongs.tag {
		m.strongs.scroll = 0
	}
	m.strongs.tag = s.Tag()
	m.strongs.word = strongWord(v, s)
	m.strongs.ref = ref.Reference{BookID: v.BookID, Chapter: v.Chapter, Verse: v.Number}
	m.strongs.text = v.Text
	m.strongs.span = s
	m.strongs.noTags = false
}

// handleStrongsPaneKey consumes the keys the docked pane owns. Everything else
// falls through to the reader or search screen, so reading continues while the
// dictionary is open.
func (m *model) handleStrongsPaneKey(key string) (tea.Cmd, bool) {
	if !m.strongs.isOpen() {
		return nil, false
	}
	switch key {
	case "esc", "d", "K":
		m.closeStrongs()
		return nil, true
	case "pgdown", "ctrl+d":
		m.strongs.scroll += 6
		return nil, true
	case "pgup", "ctrl+u":
		m.strongs.scroll = max(0, m.strongs.scroll-6)
		return nil, true
	case "a":
		return m.showTagVerses(m.strongs.tag), true
	case "H":
		return m.openStrongsHeatmap(), true
	}
	return nil, false
}

// showTagVerses turns the pane's tag into a verse search. The result list opens
// on the first verse, with the entry reduced to a banner above it, so `a`
// answers with the tagged verses rather than one selectable entry row.
func (m *model) showTagVerses(tag string) tea.Cmd {
	if tag == "" {
		return nil
	}
	m.closeStrongs()
	m.scr = screenSearch
	m.resultsFocused = true
	m.input.SetValue(tag)
	m.input.Blur()
	m.rebuild()
	m.sel = 0
	m.scroll = 0
	return nil
}

// openStrongsHeatmap builds the tag's full result set and opens the existing
// full-screen heatmap. Closing the map leaves the tag's verse list behind.
func (m *model) openStrongsHeatmap() tea.Cmd {
	if m.strongs.tag == "" {
		return nil
	}
	m.showTagVerses(m.strongs.tag)
	m.heatReturnFocus = false
	return m.openHeatmap()
}

// strongsSummary renders a short dictionary note for the focused tagged word
// in v. The reader sidebar uses the hint-free form; the search preview uses the
// variant that can afford a key reminder.
func (m *model) strongsSummary(v *corpus.Verse, width int) []string {
	return m.strongsSummaryLines(v, width, false)
}

func (m *model) strongsSummaryWithHints(v *corpus.Verse, width int) []string {
	return m.strongsSummaryLines(v, width, true)
}

func (m *model) strongsSummaryLines(v *corpus.Verse, width int, hints bool) []string {
	if v == nil {
		return nil
	}
	width = max(1, width)
	spans := v.Strongs()
	if len(spans) == 0 {
		return nil
	}
	// Only verses that carry tags need the lexicon, and asking for it loads the
	// whole dictionary when it has not landed yet.
	dict := m.dictionary()
	if dict == nil {
		return nil
	}
	idx := m.activeStrongsIndex(v)
	span := spans[idx]
	e, ok := dict.Lookup(span.Greek, span.Number)
	if !ok {
		return nil
	}
	lines := []string{sectionStyle.Render("STRONG'S")}
	head := strongTagStyle.Render(e.Tag())
	if word := strongWord(v, span); word != "" {
		head = labelStyle.Render(word+" ") + head
	}
	if e.Lemma != "" {
		head += "  " + mutedStyle.Render(e.Lemma)
	}
	lines = append(lines, truncateANSI(head, width))
	if e.Gloss != "" {
		lines = append(lines, truncateANSI(e.Gloss, width))
	}
	count := fmt.Sprintf("%d/%d tagged", idx+1, len(spans))
	if hints {
		count += " · " + withStrongsHints("")
	}
	lines = append(lines, mutedStyle.Render(truncateANSI(count, width)))
	for i := range lines {
		lines[i] = truncateANSI(lines[i], width)
	}
	return lines
}

// strongsPaneLines renders the docked dictionary at an exact width and height.
func (m *model) strongsPaneLines(width, height int) []string {
	width, height = max(12, width), max(1, height)
	tag := m.strongs.tag
	if tag == "" {
		return fitLineSlice([]string{
			sectionStyle.Render("STRONG'S"),
			"",
			mutedStyle.Render("No entry selected."),
		}, width, height)
	}
	dict := m.dictionary()
	e, hasEntry := strongs.Entry{}, false
	if dict != nil {
		e, hasEntry = dict.LookupTag(tag)
	}

	title := sectionStyle.Render("STRONG'S")
	if m.strongs.ref.BookID != 0 {
		title += mutedStyle.Render("  " + m.strongs.ref.Label(m.bible))
	}
	lines := []string{truncateANSI(title, width)}
	head := strongTagStyle.Render(tag)
	if hasEntry && e.Lemma != "" {
		head += "  " + titleStyle.Render(e.Lemma)
	}
	if hasEntry && e.Translit != "" {
		head += "  " + mutedStyle.Render("/"+e.Translit+"/")
	}
	lines = append(lines, truncateANSI(head, width))
	if m.strongs.noTags {
		lines = append(lines, mutedStyle.Render("no tagged words in this verse"))
	}
	if ctx := m.strongsContextLine(m.strongs.text, m.strongs.span, width); ctx != "" {
		lines = append(lines, ctx)
	}
	if hasEntry && e.Gloss != "" {
		lines = append(lines, strongTagStyle.Render(truncateANSI(e.Gloss, width)))
	}
	// Short stacked panes trade the labelled stat block for one dense line so
	// the definition and the key hints still fit.
	st := m.strongsStats(tag)
	if height < 16 {
		lines = append(lines, strongsStatsCompact(st, width))
	} else {
		lines = append(lines, m.strongsStatsLines(st, width)...)
	}

	def := []string(nil)
	if hasEntry && e.Definition != "" {
		def = wrapTextLines(e.Definition, width)
	}
	footer := footerStyle.Render(truncateANSI(strongsPaneKeys, width))
	room := height - len(lines) - 1
	if len(def) > 0 && room >= 3 {
		lines = append(lines, "")
		room--
		scroll := min(max(m.strongs.scroll, 0), max(0, len(def)-room))
		end := min(len(def), scroll+room)
		for _, line := range def[scroll:end] {
			lines = append(lines, textStyle.Render(truncateANSI(line, width)))
		}
		if end < len(def) && len(lines) > 0 {
			lines[len(lines)-1] = textStyle.Render(truncateANSI("…", width))
		}
	}
	// The footer is the pane's only key map, so it keeps the last line even
	// when the entry above it has to be clipped on a very short terminal.
	if len(lines) > height-1 {
		lines = lines[:max(0, height-1)]
	}
	for len(lines) < height-1 {
		lines = append(lines, "")
	}
	lines = append(lines, footer)
	return fitLineSlice(lines, width, height)
}

// strongsBannerLine is the compact entry header above an exact-tag result list.
// The entry supplies context; the verses below it are the actual results.
func (m *model) strongsBannerLine(tag string, width int) string {
	head := sectionStyle.Render("STRONG'S") + " " + strongTagStyle.Render(tag)
	dict := m.dictionary()
	if dict != nil {
		if e, ok := dict.LookupTag(tag); ok {
			if e.Lemma != "" {
				head += " " + titleStyle.Render(e.Lemma)
			}
			if e.Translit != "" {
				head += " " + mutedStyle.Render("/"+e.Translit+"/")
			}
			if e.Gloss != "" {
				head += " " + labelStyle.Render(`"`+e.Gloss+`"`)
			}
		}
	}
	st := m.strongsStats(tag)
	if st.verses > 0 {
		head += "  " + mutedStyle.Render(fmt.Sprintf("%s · %d occurrences", verseCount(st.verses), st.occurrences))
	}
	head += "  " + mutedStyle.Render(strongsOpenLabel)
	return truncateANSI(head, max(1, width))
}

// renderStrongsPreview is the search preview for a STRONG'S headword row.
func (m *model) renderStrongsPreview(tag string, width, height int) []string {
	width, height = max(12, width), max(1, height)
	dict := m.dictionary()
	e, hasEntry := strongs.Entry{}, false
	if dict != nil {
		e, hasEntry = dict.LookupTag(tag)
	}
	lines := []string{styledSection.render("STRONG'S ENTRY"), ""}
	head := strongTagStyle.Render(tag)
	if hasEntry && e.Lemma != "" {
		head += "  " + styledLabel.render(e.Lemma)
	}
	if hasEntry && e.Translit != "" {
		head += "  " + styledMuted.render("/"+e.Translit+"/")
	}
	lines = append(lines, truncateANSI(head, width))
	if hasEntry && e.Gloss != "" {
		lines = append(lines, "", strongTagStyle.Render(truncateANSI(e.Gloss, width)))
	}
	lines = append(lines, m.strongsStatsLines(m.strongsStats(tag), width)...)
	if hasEntry && e.Definition != "" {
		lines = append(lines, "")
		room := max(0, height-len(lines)-1)
		def := wrapTextLines(e.Definition, width)
		if len(def) > room {
			if room <= 1 {
				def = def[:room]
			} else {
				def = append(def[:room-1], mutedStyle.Render("…"))
			}
		}
		for _, line := range def {
			lines = append(lines, styledText.render(line))
		}
	}
	lines = append(lines, "", mutedStyle.Render(strongsOpenLabel+" opens this entry"))
	return fitLineSlice(lines, width, height)
}

// strongsContextLine cuts a one-line window around the active word and
// reverse-highlights it, so the word stays visible even when the reader body
// cannot show its line.
func (m *model) strongsContextLine(text string, s corpus.StrongSpan, width int) string {
	if text == "" || s.Start < 0 || s.End <= s.Start || s.End > len(text) {
		return ""
	}
	width = max(10, width)
	half := max(6, (width-3)/2)
	start := s.Start
	cells := 0
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		w := displayWidth(string(r))
		if cells+w > half {
			break
		}
		cells += w
		start -= size
	}
	if start > 0 {
		if i := strings.IndexByte(text[start:s.Start], ' '); i >= 0 {
			start += i + 1
		}
	}
	end := s.End
	cells = displayWidth(text[start:end])
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		w := displayWidth(string(r))
		if cells+w > width-1 {
			break
		}
		cells += w
		end += size
	}
	if end < len(text) {
		if i := strings.LastIndexByte(text[s.End:end], ' '); i > 0 {
			end = s.End + i
		}
	}
	prefix, suffix := "", ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(text) {
		suffix = "…"
	}
	before := text[start:s.Start]
	word := text[s.Start:s.End]
	after := text[s.End:end]
	styled := mutedStyle.Render(prefix+before) +
		textStyle.Bold(true).Reverse(true).Render(word) +
		mutedStyle.Render(after+suffix)
	return truncateANSI(styled, width)
}
