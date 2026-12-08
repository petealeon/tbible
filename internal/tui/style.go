package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#0f766e", Dark: "#5eead4"}
	colMuted  = lipgloss.AdaptiveColor{Light: "#6b7280", Dark: "#94a3b8"}
	colText   = lipgloss.AdaptiveColor{Light: "#111827", Dark: "#e2e8f0"}
	colRed    = lipgloss.AdaptiveColor{Light: "#b91c1c", Dark: "#f87171"}
	colGold   = lipgloss.AdaptiveColor{Light: "#a16207", Dark: "#facc15"}
	colErr    = lipgloss.AdaptiveColor{Light: "#b91c1c", Dark: "#fb7185"}
	colPanel  = lipgloss.AdaptiveColor{Light: "#e5e7eb", Dark: "#334155"}
	colHeat1  = lipgloss.AdaptiveColor{Light: "#99f6e4", Dark: "#115e59"}
	colHeat2  = lipgloss.AdaptiveColor{Light: "#2dd4bf", Dark: "#0f766e"}
	colHeat3  = lipgloss.AdaptiveColor{Light: "#f59e0b", Dark: "#facc15"}
	colHeat4  = lipgloss.AdaptiveColor{Light: "#dc2626", Dark: "#fb7185"}
)

var (
	appTitle    = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	appSubtitle = lipgloss.NewStyle().Foreground(colMuted)
	headerRule  = lipgloss.NewStyle().Foreground(colPanel)
	promptStyle = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	chipStyle   = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	chipDim     = lipgloss.NewStyle().Foreground(colMuted)

	sectionStyle = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	mutedStyle   = lipgloss.NewStyle().Foreground(colMuted)
	textStyle    = lipgloss.NewStyle().Foreground(colText)
	labelStyle   = lipgloss.NewStyle().Bold(true).Foreground(colText)
	selStyle     = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	snipStyle    = lipgloss.NewStyle().Foreground(colText)
	hitStyle     = lipgloss.NewStyle().Bold(true).Foreground(colGold)

	italicStyle          = lipgloss.NewStyle().Italic(true).Foreground(colText)
	redStyle             = lipgloss.NewStyle().Foreground(colRed)
	redItalic            = lipgloss.NewStyle().Italic(true).Foreground(colRed)
	titleStyle           = lipgloss.NewStyle().Bold(true).Foreground(colText)
	sectionHead          = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	noteStyle            = lipgloss.NewStyle().Foreground(colMuted).Italic(true)
	userNoteStyle        = lipgloss.NewStyle().Bold(true).Foreground(colGold)
	strongTagStyle       = lipgloss.NewStyle().Bold(true).Foreground(colGold)
	strongActiveTagStyle = lipgloss.NewStyle().Bold(true).Reverse(true).Foreground(colGold)
	parallelLabelStyle   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	calNoteStyle         = lipgloss.NewStyle().Foreground(colAccent)
	calBookmarkStyle     = lipgloss.NewStyle().Foreground(colGold)
	calHistoryStyle      = lipgloss.NewStyle().Foreground(colRed)
	statusOK             = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	statusErr            = lipgloss.NewStyle().Bold(true).Foreground(colErr)
	footerStyle          = lipgloss.NewStyle().Foreground(colMuted)
	readerRule           = lipgloss.NewStyle().Foreground(colPanel)
	cursorMarker         = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	verseNumStyle        = lipgloss.NewStyle().Foreground(colMuted)
	cursorNum            = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	panelStyle           = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colPanel).
				Padding(0, 1)

	heatStyles = []lipgloss.Style{
		lipgloss.NewStyle().Foreground(colMuted),
		lipgloss.NewStyle().Foreground(colHeat1),
		lipgloss.NewStyle().Foreground(colHeat2),
		lipgloss.NewStyle().Foreground(colHeat3),
		lipgloss.NewStyle().Foreground(colHeat4).Bold(true),
	}
)

// styled is a lipgloss style precompiled into the escape sequences it wraps
// text with. lipgloss.Style.Render re-derives those sequences on every call —
// re-checking the colour profile, borders, and padding, and measuring the text
// in grapheme clusters — which made it 45% of a search-screen keystroke across
// the hundred-odd segments one screen renders. For a style whose decoration
// does not depend on the text, Render always returns prefix+text+suffix, so the
// sequences are extracted once and concatenated directly.
//
// compileStyle verifies that on several probe strings and falls back to
// rendering through lipgloss when they disagree, so a style with width- or
// content-dependent decoration stays correct. The terminal profile is compared
// on every render as well: tests and callers may switch it after init.
type styled struct {
	style   lipgloss.Style
	prefix  string
	suffix  string
	profile termenv.Profile
	dark    bool
	exact   bool
}

var styleProbes = [...]string{"a", "verse text", "  ünïcode, spaced  "}

// styleEpoch identifies the colour profile that rendered text's escape
// sequences were built for. Anything cached as rendered output must be
// discarded when the epoch changes: the theme follows the desktop live, and
// tests switch the profile after init.
type styleEpoch struct {
	profile termenv.Profile
	dark    bool
}

func currentStyleEpoch() styleEpoch {
	return styleEpoch{profile: lipgloss.ColorProfile(), dark: lipgloss.HasDarkBackground()}
}

func compileStyle(s lipgloss.Style) styled {
	st := styled{style: s, profile: lipgloss.ColorProfile(), dark: lipgloss.HasDarkBackground()}
	for i, probe := range styleProbes {
		out := s.Render(probe)
		at := strings.Index(out, probe)
		if at < 0 {
			return styled{style: s}
		}
		prefix, suffix := out[:at], out[at+len(probe):]
		if i > 0 && (prefix != st.prefix || suffix != st.suffix) {
			return styled{style: s}
		}
		st.prefix, st.suffix = prefix, suffix
	}
	st.exact = true
	return st
}

// render styles text exactly as the lipgloss style would.
func (s styled) render(text string) string {
	if !s.exact || text == "" || strings.IndexByte(text, '\n') >= 0 ||
		lipgloss.ColorProfile() != s.profile || lipgloss.HasDarkBackground() != s.dark {
		return s.style.Render(text)
	}
	return s.prefix + text + s.suffix
}

var (
	styledText     = compileStyle(textStyle)
	styledHit      = compileStyle(hitStyle)
	styledMuted    = compileStyle(mutedStyle)
	styledSection  = compileStyle(sectionStyle)
	styledLabel    = compileStyle(labelStyle)
	styledSel      = compileStyle(selStyle)
	styledNote     = compileStyle(noteStyle)
	styledHead     = compileStyle(sectionHead)
	styledUserNote = compileStyle(userNoteStyle)
	styledCursor   = compileStyle(cursorMarker)
)

// styledHeat holds the heatmap glyph styles, so a heatmap bar costs one
// concatenation per cell instead of one lipgloss render per cell.
var styledHeat = buildStyledHeat()

func buildStyledHeat() []styled {
	out := make([]styled, len(heatGlyphs))
	for i := range heatGlyphs {
		out[i] = compileStyle(heatStyles[min(i, len(heatStyles)-1)])
	}
	return out
}

// heatCell renders one heatmap glyph at level. Cells outside the search scope
// are dimmed but keep their shape so the distribution stays visible.
func heatCell(level int, dim bool) string {
	level = min(max(level, 0), len(heatGlyphs)-1)
	if dim {
		return styledMuted.render(heatGlyphs[level])
	}
	return styledHeat[level].render(heatGlyphs[level])
}

// fillHeatGlyphs renders every heatmap level into dst. A heatmap row asks for
// one glyph per cell, and checking the colour profile for each of the sixty
// cells in a row cost more than rendering the whole row did, so the row renders
// its five possible cells once and indexes them.
func fillHeatGlyphs(dst *[len(heatGlyphs)]string, dim bool) {
	for i := range dst {
		if dim {
			dst[i] = styledMuted.render(heatGlyphs[i])
			continue
		}
		dst[i] = styledHeat[i].render(heatGlyphs[i])
	}
}

// cursorGlyph is the rendered selection marker.
func cursorGlyph() string { return styledCursor.render("▌ ") }

// heatLevel maps a normalised score to one of the five heatmap glyph levels.
func heatLevel(score float64) int {
	switch {
	case score <= 0:
		return 0
	case score <= 0.25:
		return 1
	case score <= 0.5:
		return 2
	case score <= 0.75:
		return 3
	default:
		return 4
	}
}

// heatStyle returns the style for a heatmap cell. Out-of-scope cells are
// dimmed but keep their shape so the overall distribution remains visible.
func heatStyle(level int, dim bool) lipgloss.Style {
	level = min(max(level, 0), len(heatStyles)-1)
	if dim {
		return mutedStyle
	}
	return heatStyles[level]
}
