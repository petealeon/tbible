package strongs

import "testing"

func TestParseQuery(t *testing.T) {
	cases := []struct {
		raw  string
		ok   bool
		kind QueryKind
		tag  string
		term string
	}{
		{"H7225", true, QueryTag, "H7225", ""},
		{"g3056", true, QueryTag, "G3056", ""},
		{" strongs:H7225 ", true, QueryTag, "H7225", ""},
		{"strongs:H7225G", true, QueryTag, "H7225", ""},
		{"strongs:love", true, QueryHeadword, "", "love"},
		{"STRONGS:Love", true, QueryHeadword, "", "Love"},
		{"7225", false, 0, "", ""},
		{"H", false, 0, "", ""},
		{"H72a25", false, 0, "", ""},
		{"John 3:16", false, 0, "", ""},
		{"strongs:", false, 0, "", ""},
		{"", false, 0, "", ""},
	}
	for _, tc := range cases {
		q, ok := ParseQuery(tc.raw)
		if ok != tc.ok {
			t.Errorf("ParseQuery(%q) ok = %v, want %v", tc.raw, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if q.Kind != tc.kind || q.Tag != tc.tag || q.Term != tc.term {
			t.Errorf("ParseQuery(%q) = %+v, want kind=%v tag=%q term=%q", tc.raw, q, tc.kind, tc.tag, tc.term)
		}
	}
}
