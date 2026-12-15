package tui

import "strings"

// strongsPaneDock chooses between the right-hand pane and the pane stacked
// below the body. width and height are the body area, already excluding the
// reader sidebar.
type strongsPaneDock struct {
	side         bool
	bodyW, bodyH int
	paneW, paneH int
}

func strongsDock(width, height int) strongsPaneDock {
	width, height = max(1, width), max(1, height)
	// Aim for a 40-44 cell pane while keeping about 46 cells of scripture.
	paneW := min(44, max(36, width-49))
	if width-paneW-3 >= 40 {
		return strongsPaneDock{
			side: true, bodyW: width - paneW - 3, bodyH: height,
			paneW: paneW, paneH: height,
		}
	}
	paneH := min(16, max(4, (height*40)/100))
	// Keep the scripture body at four lines when the terminal allows it. On a
	// very short terminal the pane still shrinks rather than replacing the
	// screen, down to the one line plus separator the layout needs.
	if height-paneH-1 < 4 {
		paneH = height - 5
	}
	paneH = max(1, min(paneH, height-2))
	return strongsPaneDock{
		bodyW: width, bodyH: max(1, height-paneH-1),
		paneW: width, paneH: paneH,
	}
}

// joinDockText places the docked pane beside an already rendered body. Both
// halves are fit to the same height before this is called, so the rule lines
// up on every row.
func joinDockText(body string, bodyW int, pane []string) string {
	lines := strings.Split(body, "\n")
	rule := readerRule.Render("│")
	out := make([]string, len(lines))
	for i, line := range lines {
		right := ""
		if i < len(pane) {
			right = pane[i]
		}
		out[i] = padTo(line, bodyW) + " " + rule + " " + right
	}
	return strings.Join(out, "\n")
}

// stackedDockText puts the docked pane under the body with a horizontal rule.
func stackedDockText(body string, pane []string, width int) string {
	rule := readerRule.Render(strings.Repeat("─", max(1, width)))
	return body + "\n" + rule + "\n" + strings.Join(pane, "\n")
}
