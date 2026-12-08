// Package heatmap aggregates search matches into per-book and per-chapter
// concentrations. It is intentionally pure: callers decide how to render the
// resulting scores.
package heatmap

import (
	"github.com/petealeon/tbible/v2/internal/corpus"
	"github.com/petealeon/tbible/v2/internal/search"
)

// Mode controls how strength is normalised.
type Mode uint8

const (
	// ModeDensity normalises by verse count, so a small book with many local
	// matches can stand out as strongly as a large book with many total hits.
	ModeDensity Mode = iota
	// ModeCount normalises by the largest book or chapter total.
	ModeCount
)

// Label returns a user-facing name for the mode.
func (m Mode) Label() string {
	if m == ModeCount {
		return "Count"
	}
	return "Density"
}

// Options controls aggregation.
type Options struct {
	Mode   Mode
	Scope  search.Scope
	BookID uint16
}

// Chapter is one chapter's contribution to a heatmap.
type Chapter struct {
	Number   uint16
	Matches  int
	Verses   int
	Density  float64
	Score    float64 // 0..1, relative to the strongest chapter in this book.
	TopVerse uint16
	TopScore float64
}

// Book is one book's contribution to a heatmap.
type Book struct {
	ID        uint16
	Name      string
	Abbrev    string
	Testament uint8
	Matches   int
	Verses    int
	Density   float64
	Score     float64 // 0..1, relative to the strongest book in the report.
	InScope   bool
	Chapters  []Chapter
}

// Report is a complete heatmap for one search result set.
type Report struct {
	Mode       Mode
	Total      int
	Books      []Book
	MaxMatches int
}

// noVerse marks a verse index that no book/chapter covers.
const noVerse = ^uint64(0)

// Builder caches the corpus-shaped skeleton of a report: the book list, the
// chapter lists, and a verse→(book, chapter, verse number) index. Aggregating a
// result set then costs one pass over the hits instead of re-walking every
// chapter in the canon and rebuilding the book lookup for each search, which
// was a fixed ~0.08 ms plus a map lookup per hit.
//
// A Builder is not safe for concurrent use, and the reports it returns are
// independent: each owns its own books and chapters.
type Builder struct {
	books    []Book
	chapters [][]Chapter
	count    int
	loc      []uint64
}

// NewBuilder prepares the skeleton for b. A nil corpus yields a builder whose
// reports are empty.
func NewBuilder(b *corpus.Bible) *Builder {
	bl := &Builder{}
	if b == nil {
		return bl
	}

	bl.books = make([]Book, len(b.Books))
	bl.chapters = make([][]Chapter, len(b.Books))
	bookAt := make(map[uint16]int, len(b.Books))
	for i := range b.Books {
		bk := &b.Books[i]
		bookAt[bk.ID] = i
		bl.books[i] = Book{ID: bk.ID, Name: bk.Name, Abbrev: bk.Abbrev, Testament: bk.Testament}
		if n := int(bk.ChapterCount); n > 0 {
			chapters := make([]Chapter, n)
			for ch := range chapters {
				verses := 0
				if c := b.ChapterAt(bk.ID, uint16(ch+1)); c != nil {
					verses = int(c.VerseCount)
				}
				chapters[ch] = Chapter{Number: uint16(ch + 1), Verses: verses}
			}
			bl.chapters[i] = chapters
			bl.books[i].Verses = sumVerses(chapters)
			bl.count += n
		}
	}

	bl.loc = make([]uint64, len(b.Verses))
	for i := range bl.loc {
		bl.loc[i] = noVerse
	}
	for i := range b.Verses {
		v := &b.Verses[i]
		bi, ok := bookAt[v.BookID]
		if !ok || v.Chapter == 0 {
			continue
		}
		ci := int(v.Chapter) - 1
		if ci >= len(bl.chapters[bi]) {
			continue
		}
		bl.loc[i] = uint64(bi)<<32 | uint64(ci)<<16 | uint64(v.Number)
	}
	return bl
}

// Build aggregates hits into a fresh report. Books are returned in canonical
// order even when they have no matches, and hits outside the corpus are
// ignored.
func (bl *Builder) Build(hits []search.Hit, opts Options) *Report {
	r := &Report{Mode: opts.Mode}
	if bl == nil || len(bl.books) == 0 {
		return r
	}

	// One chapter allocation for the whole report; each book gets a slice of it.
	flat := make([]Chapter, bl.count)
	r.Books = make([]Book, len(bl.books))
	at := 0
	for i := range bl.books {
		book := bl.books[i]
		chapters := flat[at : at+len(bl.chapters[i]) : at+len(bl.chapters[i])]
		copy(chapters, bl.chapters[i])
		at += len(chapters)
		book.Chapters = chapters
		book.InScope = inScope(book.Testament, book.ID, opts)
		r.Books[i] = book
	}

	for _, h := range hits {
		if h.Verse < 0 || h.Verse >= len(bl.loc) {
			continue
		}
		loc := bl.loc[h.Verse]
		if loc == noVerse {
			continue
		}
		book := &r.Books[loc>>32]
		ch := &book.Chapters[(loc>>16)&0xffff]
		number := uint16(loc & 0xffff)
		book.Matches++
		ch.Matches++
		if h.Score > ch.TopScore || (h.Score == ch.TopScore && (ch.TopVerse == 0 || number < ch.TopVerse)) {
			ch.TopScore = h.Score
			ch.TopVerse = number
		}
		r.Total++
	}

	maxBook := 0.0
	for i := range r.Books {
		book := &r.Books[i]
		book.Density = density(book.Matches, book.Verses)
		maxChapter := 0.0
		for j := range book.Chapters {
			ch := &book.Chapters[j]
			ch.Density = density(ch.Matches, ch.Verses)
			if opts.Mode == ModeCount {
				maxChapter = max(maxChapter, float64(ch.Matches))
			} else {
				maxChapter = max(maxChapter, ch.Density)
			}
		}
		for j := range book.Chapters {
			ch := &book.Chapters[j]
			if maxChapter > 0 {
				if opts.Mode == ModeCount {
					ch.Score = float64(ch.Matches) / maxChapter
				} else {
					ch.Score = ch.Density / maxChapter
				}
			}
		}
		r.MaxMatches = max(r.MaxMatches, book.Matches)
		switch opts.Mode {
		case ModeCount:
			maxBook = max(maxBook, float64(book.Matches))
		default:
			maxBook = max(maxBook, book.Density)
		}
	}
	if maxBook > 0 {
		for i := range r.Books {
			book := &r.Books[i]
			if opts.Mode == ModeCount {
				book.Score = float64(book.Matches) / maxBook
			} else {
				book.Score = book.Density / maxBook
			}
		}
	}
	return r
}

// Build aggregates every hit in hits across b. It is the one-shot form of
// Builder; callers that rebuild reports for the same corpus should keep a
// Builder instead of rebuilding the skeleton every time.
func Build(b *corpus.Bible, hits []search.Hit, opts Options) *Report {
	return NewBuilder(b).Build(hits, opts)
}

// Bucket resamples chapter scores into cells buckets for fixed-width
// sparklines. Wide buckets keep their strongest chapter; when there are more
// cells than chapters, each chapter is repeated so short books do not appear
// artificially sparse.
func Bucket(chapters []Chapter, cells int) []float64 {
	if cells <= 0 || len(chapters) == 0 {
		return nil
	}
	out := make([]float64, cells)
	n := len(chapters)
	if cells >= n {
		for cell := 0; cell < cells; cell++ {
			out[cell] = chapters[cell*n/cells].Score
		}
		return out
	}
	for cell := 0; cell < cells; cell++ {
		start := cell * n / cells
		end := (cell + 1) * n / cells
		for i := start; i < end; i++ {
			out[cell] = max(out[cell], chapters[i].Score)
		}
	}
	return out
}

func inScope(testament uint8, id uint16, opts Options) bool {
	switch opts.Scope {
	case search.ScopeOT:
		return testament == 0
	case search.ScopeNT:
		return testament == 1
	case search.ScopeBook:
		return id == opts.BookID
	default:
		return true
	}
}

func sumVerses(chapters []Chapter) int {
	n := 0
	for i := range chapters {
		n += chapters[i].Verses
	}
	return n
}

func density(matches, verses int) float64 {
	if verses <= 0 {
		return 0
	}
	return float64(matches) / float64(verses)
}
