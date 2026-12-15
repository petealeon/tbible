package tui

import (
	"testing"

	"github.com/petealeon/tbible/v2/internal/embedded"
	"github.com/petealeon/tbible/v2/internal/strongs"
)

func BenchmarkConcordanceBuild(b *testing.B) {
	bible, err := embedded.Bible()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		strongs.NewConcordance(bible)
	}
}
