package search

import (
	"math/rand"
	"testing"
)

// topHits keeps only the best limit rows, so it must agree exactly with ranking
// everything and truncating: same rows, same order, same scores. Queries with
// many ties are the interesting case, because the tie-break by verse is what
// keeps results stable between keystrokes.
func TestTopHitsMatchesFullRanking(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, n := range []int{0, 1, 5, 49, 50, 51, 200, 5000} {
		for trial := 0; trial < 5; trial++ {
			hits := make([]weighted, n)
			for i := range hits {
				// Only a handful of distinct scores, so ties dominate.
				hits[i] = weighted{verse: uint32(i), weight: float64(rng.Intn(7)) + 0.5}
			}
			for _, limit := range []int{1, 3, 50, n + 10} {
				got := topHits(hits, limit)
				want := rankHits(hits)
				if len(want) > limit {
					want = want[:limit]
				}
				if len(got) != len(want) {
					t.Fatalf("n=%d limit=%d: %d hits, want %d", n, limit, len(got), len(want))
				}
				for i := range got {
					if got[i] != want[i] {
						t.Fatalf("n=%d limit=%d: hit %d = %+v, want %+v", n, limit, i, got[i], want[i])
					}
				}
			}
		}
	}
}
