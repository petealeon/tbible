package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// TestStyledMatchesRender checks that composing the precompiled sequences is
// byte-identical to lipgloss.Style.Render across colour profiles and terminal
// backgrounds, including ones the process did not start with. Rendering through
// a precompiled style is far cheaper than calling Render per segment, but only
// if the sequences are exactly what Render would have produced.
func TestStyledMatchesRender(t *testing.T) {
	texts := []string{
		"",
		"a",
		"verse text",
		"  padded; ünïcode  ",
		"In the beginning God created the heaven and the earth.",
		"▌ ",
		"·░▒▓█",
	}

	styles := map[string]lipgloss.Style{
		"text":      textStyle,
		"hit":       hitStyle,
		"muted":     mutedStyle,
		"section":   sectionStyle,
		"label":     labelStyle,
		"sel":       selStyle,
		"note":      noteStyle,
		"head":      sectionHead,
		"userNote":  userNoteStyle,
		"cursor":    cursorMarker,
		"footer":    footerStyle,
		"statusOK":  statusOK,
		"statusErr": statusErr,
		"appTitle":  appTitle,
		"chip":      chipStyle,
	}
	for i := range heatStyles {
		styles["heat"+string(rune('0'+i))] = heatStyles[i]
	}

	oldProfile := lipgloss.ColorProfile()
	oldDark := lipgloss.HasDarkBackground()
	defer func() {
		lipgloss.SetColorProfile(oldProfile)
		lipgloss.SetHasDarkBackground(oldDark)
	}()

	for _, tc := range []struct {
		name string
		prof termenv.Profile
	}{
		{"truecolor", termenv.TrueColor},
		{"ansi256", termenv.ANSI256},
		{"ansi", termenv.ANSI},
		{"ascii", termenv.Ascii},
	} {
		for _, dark := range []bool{true, false} {
			lipgloss.SetColorProfile(tc.prof)
			lipgloss.SetHasDarkBackground(dark)
			for name, style := range styles {
				st := compileStyle(style)
				if !st.exact {
					t.Fatalf("%s/%s/%v: style was not compilable", tc.name, name, dark)
				}
				for _, text := range texts {
					if got, want := st.render(text), style.Render(text); got != want {
						t.Fatalf("%s/%s/%v/%q:\n got %q\nwant %q", tc.name, name, dark, text, got, want)
					}
				}
			}
			// A profile change must also be honoured by the package-wide vars,
			// which fall back to rendering rather than reusing stale sequences.
			for _, text := range texts {
				if got, want := styledText.render(text), textStyle.Render(text); got != want {
					t.Fatalf("%s/%v package var: got %q want %q", tc.name, dark, got, want)
				}
			}
			for level := range heatGlyphs {
				if got, want := heatCell(level, false), heatStyles[level].Render(heatGlyphs[level]); got != want {
					t.Fatalf("%s/%v heat %d: got %q want %q", tc.name, dark, level, got, want)
				}
				if got, want := heatCell(level, true), mutedStyle.Render(heatGlyphs[level]); got != want {
					t.Fatalf("%s/%v dim heat %d: got %q want %q", tc.name, dark, level, got, want)
				}
			}
			if got, want := cursorGlyph(), cursorMarker.Render("▌ "); got != want {
				t.Fatalf("%s/%v cursor: got %q want %q", tc.name, dark, got, want)
			}
		}
	}
}
