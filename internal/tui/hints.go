package tui

// actionHints spells out the verse actions instead of relying on the cryptic
// y/b/n shorthand. Narrow terminals keep the actions first and shorten only
// the bookmark label.
func actionHints(width int) string {
	if width >= 100 {
		return "y copy · b bookmark · n note"
	}
	return "y copy · b mark · n note"
}

// Strong's wording lives here so the status line, screen footers, preview,
// pane footer, and banner all name the same keys the same way. In particular
// the pane is always called by its name, never just "pane", and `d` and `K`
// are shown together with the word they stand for.
const (
	strongsOpenLabel = "d/K Strong's Pane"
	strongsWordLabel = "w/W Word"
	strongsPaneKeys  = "Esc Close · PgUp/PgDn Scroll · w/W Word · a All Verses · H Heatmap"
)

// strongsPaneHints prefixes the keys owned by the docked pane to a screen's
// normal tail. The pane keys come first because the footer truncates from the
// right on narrow terminals.
func strongsPaneHints(tail string) string {
	if tail == "" {
		return strongsPaneKeys
	}
	return strongsPaneKeys + " · " + tail
}

// withStrongsHints adds the word cursor and pane keys to a screen footer while
// Strong's is on but its pane is closed.
func withStrongsHints(hints string) string {
	if hints == "" {
		return strongsWordLabel + " · " + strongsOpenLabel
	}
	return strongsWordLabel + " · " + strongsOpenLabel + " · " + hints
}
