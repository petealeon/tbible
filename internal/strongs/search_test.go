package strongs

import "testing"

func TestSearchHeadwords(t *testing.T) {
	d := &Dictionary{m: map[uint32]Entry{
		key(false, 1): {Number: 1, Lemma: "love", Translit: "ahav", Gloss: "to love"},
		key(false, 2): {Number: 2, Lemma: "beloved", Translit: "dod", Gloss: "love"},
		key(true, 3):  {Number: 3, Lemma: "agape", Translit: "agape", Gloss: "love feast"},
		key(false, 4): {Number: 4, Lemma: "stone", Translit: "even", Gloss: "rock"},
	}}
	got := d.Search("love", 10)
	if len(got) != 3 {
		t.Fatalf("Search(love) = %v", got)
	}
	if got[0].Number != 1 {
		t.Fatalf("exact lemma did not rank first: %+v", got)
	}
	if got[1].Number != 2 || got[2].Number != 3 {
		t.Fatalf("ranking = %+v", got)
	}

	if got := d.Search("AGAPE", 10); len(got) != 1 || got[0].Number != 3 {
		t.Fatalf("case-insensitive search = %+v", got)
	}
	if got := d.Search("agap", 10); len(got) != 1 || got[0].Number != 3 {
		t.Fatalf("prefix search = %+v", got)
	}
	if got := d.Search("rock", 1); len(got) != 1 || got[0].Number != 4 {
		t.Fatalf("limit/gloss search = %+v", got)
	}
	if got := d.Search("", 10); got != nil {
		t.Fatalf("empty search = %+v", got)
	}
	if got := d.Search("love", 0); got != nil {
		t.Fatalf("zero limit = %+v", got)
	}
	var nilDict *Dictionary
	if got := nilDict.Search("love", 10); got != nil {
		t.Fatalf("nil dictionary = %+v", got)
	}
}
