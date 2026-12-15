package strongs

import (
	"slices"
	"testing"

	"github.com/petealeon/tbible/v2/internal/corpus"
)

func TestConcordanceFromCorpusSpans(t *testing.T) {
	b := &corpus.Bible{Verses: []corpus.Verse{
		{BookID: 1, Chapter: 1, Number: 1, Text: "alpha beta"},
		{BookID: 1, Chapter: 1, Number: 2, Text: "gamma alpha"},
		{BookID: 43, Chapter: 3, Number: 16, Text: "delta"},
	}}
	b.SetVerseDecorations(0, corpus.VerseDecorations{Strongs: []corpus.StrongSpan{
		{Start: 0, End: 5, Number: 7225},
		{Start: 6, End: 10, Number: 7225},
	}})
	b.SetVerseDecorations(1, corpus.VerseDecorations{Strongs: []corpus.StrongSpan{
		{Start: 0, End: 5, Number: 7225},
		{Start: 6, End: 11, Number: 3056, Greek: true},
	}})
	b.SetVerseDecorations(2, corpus.VerseDecorations{Strongs: []corpus.StrongSpan{
		{Start: 0, End: 5, Number: 3056, Greek: true},
		{Start: 0, End: 5, Number: 7225},
	}})
	b.Prepare()

	c := NewConcordance(b)
	if got, want := c.Len(), 2; got != want {
		t.Fatalf("Len = %d, want %d", got, want)
	}

	heb := c.Lookup(false, 7225)
	if !slices.Equal(heb.Verses, []uint32{0, 1, 2}) {
		t.Fatalf("Hebrew verses = %v", heb.Verses)
	}
	if heb.Count != 4 {
		t.Fatalf("Hebrew count = %d, want 4", heb.Count)
	}

	grk := c.Lookup(true, 3056)
	if !slices.Equal(grk.Verses, []uint32{1, 2}) {
		t.Fatalf("Greek verses = %v", grk.Verses)
	}
	if grk.Count != 2 {
		t.Fatalf("Greek count = %d, want 2", grk.Count)
	}

	if missing := c.Lookup(false, 1); len(missing.Verses) != 0 || missing.Count != 0 {
		t.Fatalf("missing tag = %+v", missing)
	}
	if empty := NewConcordance(nil); empty.Len() != 0 || len(empty.Lookup(false, 7225).Verses) != 0 {
		t.Fatal("nil corpus was not empty")
	}
}
