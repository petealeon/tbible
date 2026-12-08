package tui

import (
	"strings"
	"testing"
)

// The preview pane is memoised, so every input that changes what it shows must
// change its cache key. A missed dependency would leave the previous verse,
// note or toggle state on screen until something else forced a redraw.
func TestPreviewRefreshesWhenItsInputsChange(t *testing.T) {
	m := testModel(t)
	const width, height = 46, 30
	preview := func() string { return strings.Join(m.previewLines(width, height), "\n") }

	m.input.SetValue("John 3:16")
	m.rebuild()
	base := preview()
	if !strings.Contains(base, "PREVIEW") || !strings.Contains(base, "John 3:16") {
		t.Fatalf("preview = %q", base)
	}
	if again := preview(); again != base {
		t.Fatalf("unchanged state rendered differently:\n%q\n%q", base, again)
	}

	// The Strong's toggle adds the dictionary summary.
	m.showStrongs = true
	if got := preview(); got == base || !strings.Contains(got, "STRONG'S") {
		t.Fatalf("Strong's toggle did not refresh the preview:\n%q", got)
	}
	m.showStrongs = false

	// A note on the focused verse shows up without any other input.
	base = preview()
	r, _, ok := m.focusedVerse()
	if !ok {
		t.Fatal("no focused verse")
	}
	if err := m.store.SetNote(r.Key(), r.Label(m.bible), "Preview memo test note"); err != nil {
		t.Fatal(err)
	}
	if got := preview(); got == base || !strings.Contains(got, "Preview memo test note") {
		t.Fatalf("note did not refresh the preview:\n%q", got)
	}

	// Moving the cursor previews a different verse.
	m.input.SetValue("God")
	m.rebuild()
	base = preview()
	m.sel++
	if got := preview(); got == base {
		t.Fatalf("selection change did not refresh the preview:\n%q", got)
	}

	// A different column width rewraps the verse.
	m.input.SetValue("John 3:16")
	m.rebuild()
	m.sel = 0
	narrow := preview()
	if wide := strings.Join(m.previewLines(width+20, height), "\n"); wide == narrow {
		t.Fatalf("width change did not refresh the preview:\n%q", narrow)
	}
}
