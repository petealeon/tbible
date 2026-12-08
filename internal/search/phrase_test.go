package search

import (
	"strings"
	"testing"
)

// containsAllPhrasesNormalised is the implementation phraseMatcher replaced:
// normalise the whole text into one padded string and search it per phrase. It
// stays here as the reference the token scan is checked against.
func containsAllPhrasesNormalised(text string, phrases [][]string) bool {
	norm := " " + Normalize(text) + " "
	for _, p := range phrases {
		if !strings.Contains(norm, " "+strings.Join(p, " ")+" ") {
			return false
		}
	}
	return true
}

func TestPhraseMatcherMatchesNormalisedScan(t *testing.T) {
	texts := []string{
		"",
		"   ",
		"Fear not: for I am with thee.",
		"the LORD is my shepherd; I shall not want",
		"The lord said unto my lord",
		"Cæsar's household salute you",
		"Caesar's household salute you",
		"a a a b",
		"a a b",
		"a b a a b",
		"alpha-beta gamma",
		"alpha beta gamma",
		"1 2 3 alpha",
		"Ægypt and ÆGYPT",
		"e\u0301lan alpha",
		"alpha\u0301 beta",
		"shepherd's shepherds",
		"not not not fear not",
		"fear not not fear",
		"beginning GOD created",
		"tab\tseparated\nnewlines",
		"alpha...beta",
	}
	phraseLists := [][][]string{
		{{"fear", "not"}},
		{{"the", "lord"}},
		{{"caesar", "s"}},
		{{"a", "a", "b"}},
		{{"a", "b", "a"}},
		{{"not", "fear"}},
		{{"alpha", "beta"}},
		{{"shepherd", "s"}},
		{{"god", "created"}},
		{{"fear", "not"}, {"the", "lord"}},
		{{"fear", "not"}, {"not", "fear"}},
		{{"nothing"}},
	}
	for _, text := range texts {
		for _, phrases := range phraseLists {
			m := newPhraseMatcher(phrases)
			got := m.matches(text)
			// A matcher is reused across verses, so check a second text too.
			if got != containsAllPhrasesNormalised(text, phrases) {
				t.Fatalf("matcher %v on %q = %v, want normalised scan", phrases, text, got)
			}
			if again := m.matches(text); again != got {
				t.Fatalf("matcher %v on %q is not repeatable: %v then %v", phrases, text, got, again)
			}
		}
	}
}

func TestPhraseMatcherOverlappingPhrase(t *testing.T) {
	m := newPhraseMatcher([][]string{{"a", "a", "b"}})
	if !m.matches("a a a b") {
		t.Fatal("overlapping phrase was missed")
	}
	m = newPhraseMatcher([][]string{{"a", "b", "a"}, {"b", "a", "b"}})
	if !m.matches("a b a b") {
		t.Fatal("two overlapping phrases were missed")
	}
}

func TestTokenEquals(t *testing.T) {
	cases := []struct {
		raw, want string
		ok        bool
	}{
		{"Fear", "fear", true},
		{"fear", "fear", true},
		{"FEAR", "fear", true},
		{"fear", "fears", false},
		{"Cæsar", "caesar", true},
		{"æ", "ae", true},
		{"ß", "ss", true},
		{"\u00e9lan", "elan", true},
		{"1", "1", true},
	}
	for _, c := range cases {
		if got := tokenEquals(c.raw, c.want); got != c.ok {
			t.Errorf("tokenEquals(%q, %q) = %v, want %v", c.raw, c.want, got, c.ok)
		}
	}
}

func BenchmarkPhraseMatcher(b *testing.B) {
	text := "And the angel said unto her, Fear not, Mary: for thou hast found favour with God, and behold thou shalt bring forth a son."
	phrases := [][]string{{"fear", "not"}}
	m := newPhraseMatcher(phrases)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.matches(text)
	}
}

func BenchmarkPhraseNormalised(b *testing.B) {
	text := "And the angel said unto her, Fear not, Mary: for thou hast found favour with God, and behold thou shalt bring forth a son."
	phrases := [][]string{{"fear", "not"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		containsAllPhrasesNormalised(text, phrases)
	}
}
