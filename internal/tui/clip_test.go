package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// clipCells is ansi.Truncate that also reports the width it kept, so the
// two-column layout does not have to measure the clipped line again. That is
// only worth it if it clips exactly like ansi.Truncate, including wide glyphs,
// emoji and escape sequences that must survive the cut to close their style.
func TestClipCellsMatchesTruncate(t *testing.T) {
	const (
		bold  = "\x1b[1m"
		under = "\x1b[4m"
		rev   = "\x1b[7m"
		fg    = "\x1b[38;5;208m"
		reset = "\x1b[0m"
	)
	cases := []string{
		"",
		"plain ascii snippet",
		"→ arrows ← and dashes — here",
		"日本語のテキストです",
		"🙂🙂🙂 emoji clusters",
		"e\u0301 combining accent",
		bold + "bold start and more text" + reset,
		fg + "colour that runs past the width" + reset,
		fg + "日本語 красный " + bold + "混合" + reset + " tail",
		"a" + bold + "b" + reset + "c" + under + "d" + reset + "e",
		rev + "selected label" + reset + "  body text after it",
	}
	widths := []int{0, 1, 2, 3, 5, 8, 13, 20, 40, 200}
	for _, s := range cases {
		for _, w := range widths {
			got, gotW := clipCells(s, w)
			want := ansi.Truncate(s, w, "")
			if got != want {
				t.Fatalf("clipCells(%q, %d) = %q, want %q", s, w, got, want)
			}
			if wantW := ansi.StringWidth(want); gotW != wantW {
				t.Fatalf("clipCells(%q, %d) width = %d, want %d", s, w, gotW, wantW)
			}
			if gotW > w {
				t.Fatalf("clipCells(%q, %d) width = %d, wider than the limit", s, w, gotW)
			}
		}
	}
}
