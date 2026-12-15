package strongs

import (
	"sort"
	"strings"
)

// searchEntry is the folded form of one lexicon entry, built once so headword
// searches do not lowercase the whole dictionary on every keystroke.
type searchEntry struct {
	entry    Entry
	lemma    string
	translit string
	hay      string
}

// Search returns lexicon entries whose lemma, transliteration, or gloss
// contains term, best matches first. Exact headwords rank above prefixes, which
// rank above substrings.
func (d *Dictionary) Search(term string, limit int) []Entry {
	if d == nil || d.m == nil || limit <= 0 {
		return nil
	}
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return nil
	}
	entries := d.searchEntries()
	type scored struct {
		entry searchEntry
		rank  int
	}
	var hits []scored
	for _, e := range entries {
		rank := -1
		switch {
		case e.lemma == term || e.translit == term:
			rank = 0
		case strings.HasPrefix(e.lemma, term) || strings.HasPrefix(e.translit, term):
			rank = 1
		case strings.Contains(e.hay, term):
			rank = 2
		}
		if rank >= 0 {
			hits = append(hits, scored{entry: e, rank: rank})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		a, b := hits[i].entry.entry, hits[j].entry.entry
		if a.Greek != b.Greek {
			return !a.Greek
		}
		return a.Number < b.Number
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Entry, len(hits))
	for i := range hits {
		out[i] = hits[i].entry.entry
	}
	return out
}

func (d *Dictionary) searchEntries() []searchEntry {
	d.once.Do(func() {
		entries := make([]searchEntry, 0, len(d.m))
		for _, e := range d.m {
			entries = append(entries, searchEntry{
				entry:    e,
				lemma:    strings.ToLower(e.Lemma),
				translit: strings.ToLower(e.Translit),
				hay:      strings.ToLower(e.Lemma + " " + e.Translit + " " + e.Gloss),
			})
		}
		sort.Slice(entries, func(i, j int) bool {
			a, b := entries[i].entry, entries[j].entry
			if a.Greek != b.Greek {
				return !a.Greek
			}
			return a.Number < b.Number
		})
		d.folded = entries
	})
	return d.folded
}
