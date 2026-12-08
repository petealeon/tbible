// Package embedded exposes the compiled-in KJV corpus and search index.
// Data files are produced by cmd/tbgen.
package embedded

import (
	"bytes"
	_ "embed"
	"sync"

	"github.com/petealeon/tbible/v2/internal/corpus"
	"github.com/petealeon/tbible/v2/internal/search"
	"github.com/petealeon/tbible/v2/internal/strongs"
)

//go:embed data/kjv.tbc
var corpusBlob []byte

//go:embed data/kjv.tbi
var indexBlob []byte

//go:embed data/strongs.json.gz
var strongsBlob []byte

var (
	bibleOnce sync.Once
	bible     *corpus.Bible
	bibleErr  error

	indexOnce sync.Once
	index     *search.Index
	indexErr  error

	strongsOnce sync.Once
	dict        *strongs.Dictionary
	strongsErr  error
)

// Bible returns the embedded KJV corpus. The result is shared and read-only.
func Bible() (*corpus.Bible, error) {
	bibleOnce.Do(func() {
		// The embedded blob is static and process-lifetime, so borrowed views
		// avoid copying ~4.3 MB of verse text into the heap.
		bible, bibleErr = corpus.OpenBorrowed(corpusBlob)
	})
	return bible, bibleErr
}

// Index returns the embedded search index. The result is shared and read-only.
func Index() (*search.Index, error) {
	indexOnce.Do(func() {
		index, indexErr = search.OpenBorrowed(indexBlob)
	})
	return index, indexErr
}

// Open returns both embedded artefacts without checking that the index matches
// the corpus. The two decodes are independent, so they run concurrently: the
// corpus takes roughly twice as long as the index, and doing them in sequence
// made the slower of the two idle the core.
func Open() (*corpus.Bible, *search.Index, error) {
	var (
		b    *corpus.Bible
		ix   *search.Index
		berr error
		ierr error
		wg   sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		b, berr = Bible()
	}()
	go func() {
		defer wg.Done()
		ix, ierr = Index()
	}()
	wg.Wait()
	if berr != nil {
		return nil, nil, berr
	}
	if ierr != nil {
		return nil, nil, ierr
	}
	return b, ix, nil
}

// Load returns both embedded artefacts after checking that the index matches
// the corpus. Callers that need both should prefer it to separate calls.
func Load() (*corpus.Bible, *search.Index, error) {
	b, ix, err := Open()
	if err != nil {
		return nil, nil, err
	}
	if err := ix.CheckCorpus(b); err != nil {
		return nil, nil, err
	}
	return b, ix, nil
}

// Strongs returns the embedded STEPBible lexicon. It is decompressed on first
// use and shared for the life of the process.
func Strongs() (*strongs.Dictionary, error) {
	strongsOnce.Do(func() {
		dict, strongsErr = strongs.Parse(bytes.NewReader(strongsBlob))
	})
	return dict, strongsErr
}

// CorpusBytes exposes the raw embedded corpus for verification tools.
func CorpusBytes() []byte { return corpusBlob }

// IndexBytes exposes the raw embedded index for verification tools.
func IndexBytes() []byte { return indexBlob }

// StrongsBytes exposes the compressed lexicon for verification tools.
func StrongsBytes() []byte { return strongsBlob }
