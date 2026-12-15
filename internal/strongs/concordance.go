package strongs

import "github.com/petealeon/tbible/v2/internal/corpus"

// Occurrence lists the verses in one translation that carry a Strong's number.
// Verses are indexes into corpus.Bible.Verses, in canonical order. Count is the
// number of tagged words, so a verse that repeats the same number counts more
// than once.
type Occurrence struct {
	Verses []uint32
	Count  int
}

// Concordance maps every Strong's number in a corpus to the verses that carry
// it. It is derived from the corpus's span table, so it works for the embedded
// KJV and for installed packs without changing any on-disk format.
//
// Building is lazy: the first lookup scans the corpus once. A Concordance is
// read-only after construction.
type Concordance struct {
	entries []Occurrence
	at      map[uint32]int
}

// NewConcordance scans b and builds the occurrence table. A nil corpus yields
// an empty concordance.
func NewConcordance(b *corpus.Bible) *Concordance {
	c := &Concordance{}
	if b == nil || len(b.Verses) == 0 {
		return c
	}
	c.at = make(map[uint32]int, 14000)
	for i := range b.Verses {
		spans := b.Verses[i].Strongs()
		for _, span := range spans {
			k := key(span.Greek, span.Number)
			idx, ok := c.at[k]
			if !ok {
				idx = len(c.entries)
				c.at[k] = idx
				c.entries = append(c.entries, Occurrence{})
			}
			occ := &c.entries[idx]
			verse := uint32(i)
			if n := len(occ.Verses); n == 0 || occ.Verses[n-1] != verse {
				occ.Verses = append(occ.Verses, verse)
			}
			occ.Count++
		}
	}
	return c
}

// Lookup returns the occurrences for a number. The returned slice is owned by
// the concordance and must not be modified.
func (c *Concordance) Lookup(greek bool, n uint16) Occurrence {
	if c == nil || c.at == nil {
		return Occurrence{}
	}
	idx, ok := c.at[key(greek, n)]
	if !ok {
		return Occurrence{}
	}
	return c.entries[idx]
}

// Len reports how many distinct numbers occur in the corpus.
func (c *Concordance) Len() int {
	if c == nil {
		return 0
	}
	return len(c.entries)
}
