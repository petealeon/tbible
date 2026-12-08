package search

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"runtime"
	"sort"
	"sync"
	"unsafe"

	"github.com/petealeon/tbible/v2/internal/corpus"
)

const (
	indexMagic = "TBI2"
	// indexVersion 2 adds a positions section, so a phrase query is answered
	// from token positions instead of re-reading and tokenising verse text.
	indexVersion = 2
	// versionWithoutPositions is the version written before token positions
	// existed: smaller dictionary records and no positions section. Such
	// indexes stay readable, and their phrase queries fall back to scanning
	// verse text, so installed packs keep working.
	versionWithoutPositions = 1
	indexHeader             = 64
	dictRecord              = 24
	dictRecordV1            = 20
	// Postings are varint pairs: delta verse id, term frequency. Positions are
	// written after the postings, in the same token order, as a delta per
	// occurrence: the first occurrence in a verse is stored as position+1 and
	// every later one as the gap to the previous occurrence, so no delta is
	// ever zero.
)

type posting struct {
	verse uint32
	tf    uint16
}

// tokenEntry is kept deliberately small. Postings live either in parallel
// arrays (for freshly built indexes) or as byte ranges into postBytes (for
// indexes read from disk/embedded data). postLen is a count for arrays and a
// byte length for postBytes; docFreq is always the posting count. posOff is a
// byte offset into posBytes, where this token's positions begin.
type tokenEntry struct {
	token   string
	docFreq uint32
	postOff uint32
	postLen uint32
	posOff  uint32
}

// Index is an immutable searched index.
type Index struct {
	tokens      []tokenEntry
	postBytes   []byte
	posBytes    []byte
	docLen      []uint16
	verseBook   []uint16
	totalTokens uint64
	avgLen      float64
	verseCount  int
}

// forEachPosting visits every posting for e in verse order. The compact varint
// section is decoded on demand instead of materialising parallel arrays at
// startup.
func (ix *Index) forEachPosting(e *tokenEntry, fn func(posting)) {
	forEachPostingBytes(ix.postBytes[e.postOff:e.postOff+e.postLen], fn)
}

// positionIter walks one token's postings and their token positions in verse
// order. Only postings are decoded as it advances; positions are skipped a
// varint at a time and decoded for the posting in hand, so walking past a
// common word costs a byte per occurrence.
type positionIter struct {
	post  []byte
	pos   []byte
	pi    int
	qi    int
	verse uint32
	tf    int
	start int
	end   int
	valid bool
}

// positionIter prepares an iterator over e's postings and positions.
func (ix *Index) positionIter(e *tokenEntry) positionIter {
	return positionIter{
		post: ix.postBytes[e.postOff : e.postOff+e.postLen],
		pos:  ix.posBytes[e.posOff:],
	}
}

// seek advances to verse and reports whether the iterator stopped exactly on
// it. Callers walk verses in ascending order, so this only ever moves forward.
func (it *positionIter) seek(verse uint32) bool {
	for {
		if it.valid && it.verse == verse {
			return true
		}
		if it.valid && it.verse > verse {
			return false
		}
		if !it.advance() {
			return false
		}
	}
}

// advance moves to the next posting.
func (it *positionIter) advance() bool {
	if it.pi >= len(it.post) {
		return false
	}
	delta, n := binary.Uvarint(it.post[it.pi:])
	if n <= 0 {
		it.pi = len(it.post)
		return false
	}
	it.pi += n
	tf, n := binary.Uvarint(it.post[it.pi:])
	if n <= 0 || tf == 0 {
		it.pi = len(it.post)
		return false
	}
	it.pi += n
	if it.valid {
		it.verse += uint32(delta)
	} else {
		it.verse = uint32(delta)
	}
	it.tf = int(tf)
	it.start = it.qi
	// Skipping a posting's positions only needs their byte length, so walk the
	// continuation bits instead of decoding values we are about to step over.
	// This is what makes walking a common word cheap.
	for k := 0; k < it.tf; k++ {
		for it.qi < len(it.pos) && it.pos[it.qi] >= 0x80 {
			it.qi++
		}
		if it.qi < len(it.pos) {
			it.qi++
		}
	}
	it.end = it.qi
	it.valid = true
	return true
}

// positions appends the token positions of the current posting to dst.
func (it *positionIter) positions(dst []uint16) []uint16 {
	dst = dst[:0]
	q := it.start
	pos := 0
	for k := 0; k < it.tf; k++ {
		v, n := binary.Uvarint(it.pos[q:])
		if n <= 0 {
			return dst
		}
		q += n
		if k == 0 {
			pos = int(v) - 1
		} else {
			pos += int(v)
		}
		dst = append(dst, uint16(pos))
	}
	return dst
}

// Build indexes every verse of b, including token positions.
func Build(b *corpus.Bible) *Index {
	ix := &Index{
		docLen:     make([]uint16, len(b.Verses)),
		verseBook:  make([]uint16, len(b.Verses)),
		verseCount: len(b.Verses),
	}
	// A token can occur several times in a verse, so a posting owns a list of
	// positions. Build-time only: the result is encoded below.
	type buildPosting struct {
		verse uint32
		pos   []uint16
	}
	byToken := make(map[string][]buildPosting, 20000)
	totalPostings := 0
	for i := range b.Verses {
		v := &b.Verses[i]
		toks := Tokenize(v.Text)
		if len(toks) > math.MaxUint16 {
			toks = toks[:math.MaxUint16]
		}
		ix.docLen[i] = uint16(len(toks))
		ix.verseBook[i] = v.BookID
		ix.totalTokens += uint64(len(toks))
		if len(toks) == 0 {
			continue
		}
		first := make(map[string]int, len(toks))
		for p, t := range toks {
			at, seen := first[t]
			if seen {
				ps := byToken[t]
				ps[at].pos = append(ps[at].pos, uint16(p))
				continue
			}
			first[t] = len(byToken[t])
			byToken[t] = append(byToken[t], buildPosting{verse: uint32(i), pos: []uint16{uint16(p)}})
			totalPostings++
		}
	}
	keys := make([]string, 0, len(byToken))
	for k := range byToken {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ix.tokens = make([]tokenEntry, len(keys))
	postings := make([]byte, 0, totalPostings*2)
	positions := make([]byte, 0, int(ix.totalTokens)+int(ix.totalTokens)/8)
	var tmp [binary.MaxVarintLen64]byte
	for i, k := range keys {
		ps := byToken[k]
		off := uint32(len(postings))
		ix.tokens[i] = tokenEntry{
			token:   k,
			docFreq: uint32(len(ps)),
			postOff: off,
			posOff:  uint32(len(positions)),
		}
		prevVerse := uint32(0)
		for _, p := range ps {
			n := binary.PutUvarint(tmp[:], uint64(p.verse-prevVerse))
			postings = append(postings, tmp[:n]...)
			prevVerse = p.verse
			n = binary.PutUvarint(tmp[:], uint64(len(p.pos)))
			postings = append(postings, tmp[:n]...)
			prev := -1
			for _, at := range p.pos {
				var d uint64
				if prev < 0 {
					d = uint64(at) + 1
				} else {
					d = uint64(at) - uint64(prev)
				}
				n = binary.PutUvarint(tmp[:], d)
				positions = append(positions, tmp[:n]...)
				prev = int(at)
			}
		}
		ix.tokens[i].postLen = uint32(len(postings)) - off
	}
	ix.postBytes = postings
	ix.posBytes = positions
	if ix.verseCount > 0 {
		ix.avgLen = float64(ix.totalTokens) / float64(ix.verseCount)
	}
	return ix
}

// Tokens returns the number of distinct indexed terms.
func (ix *Index) Tokens() int { return len(ix.tokens) }

// Verses returns the number of indexed verses.
func (ix *Index) Verses() int { return ix.verseCount }

// CheckCorpus verifies that the index describes b verse for verse. It guards
// against an executable whose embedded corpus and index were built from
// different sources.
func (ix *Index) CheckCorpus(b *corpus.Bible) error {
	if b == nil {
		return fmt.Errorf("index: nil corpus")
	}
	if len(b.Verses) != ix.verseCount {
		return fmt.Errorf("index: %d verses, corpus has %d", ix.verseCount, len(b.Verses))
	}
	for i := range b.Verses {
		if ix.verseBook[i] != b.Verses[i].BookID {
			return fmt.Errorf("index: verse %d is in book %d, corpus says %d", i, ix.verseBook[i], b.Verses[i].BookID)
		}
	}
	return nil
}

// Write serialises the index. Only indexes that carry token positions can be
// written; an index opened from a version 1 blob cannot be rewritten, because
// the positions it never had cannot be invented.
func (ix *Index) Write(w io.Writer) (int64, error) {
	if ix.posBytes == nil {
		return 0, fmt.Errorf("index: cannot write an index without token positions")
	}

	// Token string blob and dictionary.
	var tokenBlob []byte
	dict := make([]byte, 0, len(ix.tokens)*dictRecord)
	for _, t := range ix.tokens {
		off := uint32(len(tokenBlob))
		tokenBlob = append(tokenBlob, t.token...)
		var r [dictRecord]byte
		binary.LittleEndian.PutUint32(r[0:4], off)
		binary.LittleEndian.PutUint32(r[4:8], uint32(len(t.token)))
		binary.LittleEndian.PutUint32(r[8:12], t.docFreq)
		binary.LittleEndian.PutUint32(r[12:16], t.postOff)
		binary.LittleEndian.PutUint32(r[16:20], t.postLen)
		binary.LittleEndian.PutUint32(r[20:24], t.posOff)
		dict = append(dict, r[:]...)
	}

	postings := ix.postBytes
	positions := ix.posBytes

	docLen := make([]byte, len(ix.docLen)*2)
	for i, n := range ix.docLen {
		binary.LittleEndian.PutUint16(docLen[i*2:i*2+2], n)
	}
	books := make([]byte, len(ix.verseBook)*2)
	for i, id := range ix.verseBook {
		binary.LittleEndian.PutUint16(books[i*2:i*2+2], id)
	}

	off := uint32(indexHeader)
	next := func(n int) uint32 {
		o := off
		off += uint32(n)
		off = (off + 7) &^ 7
		return o
	}
	tokenOff := next(len(tokenBlob))
	dictOff := next(len(dict))
	postOff := next(len(postings))
	docOff := next(len(docLen))
	bookOff := next(len(books))
	// The positions section runs to the end of the blob, unpadded, so its
	// length is unambiguous.
	posOff := off
	total := posOff + uint32(len(positions))

	hdr := make([]byte, indexHeader)
	copy(hdr[0:4], indexMagic)
	binary.LittleEndian.PutUint16(hdr[4:6], indexVersion)
	binary.LittleEndian.PutUint16(hdr[6:8], indexHeader)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(ix.tokens)))
	binary.LittleEndian.PutUint32(hdr[12:16], uint32(len(postings)))
	binary.LittleEndian.PutUint32(hdr[16:20], uint32(ix.verseCount))
	binary.LittleEndian.PutUint32(hdr[20:24], uint32(len(tokenBlob)))
	binary.LittleEndian.PutUint32(hdr[24:28], dictOff)
	binary.LittleEndian.PutUint32(hdr[28:32], uint32(len(dict)))
	binary.LittleEndian.PutUint32(hdr[32:36], postOff)
	binary.LittleEndian.PutUint32(hdr[36:40], uint32(len(postings)))
	binary.LittleEndian.PutUint32(hdr[40:44], docOff)
	binary.LittleEndian.PutUint32(hdr[44:48], uint32(len(docLen)))
	binary.LittleEndian.PutUint32(hdr[48:52], bookOff)
	binary.LittleEndian.PutUint32(hdr[52:56], uint32(len(books)))
	binary.LittleEndian.PutUint64(hdr[56:64], ix.totalTokens)

	wb := bufio.NewWriterSize(w, 256*1024)
	sections := [][]byte{hdr, tokenBlob, dict, postings, docLen, books, positions}
	offsets := []uint32{0, tokenOff, dictOff, postOff, docOff, bookOff, posOff}
	written := uint32(0)
	for i, sec := range sections {
		if pad := offsets[i] - written; pad > 0 {
			if _, err := wb.Write(make([]byte, pad)); err != nil {
				return 0, err
			}
			written += pad
		}
		if _, err := wb.Write(sec); err != nil {
			return 0, err
		}
		written += uint32(len(sec))
	}
	if pad := total - written; pad > 0 {
		if _, err := wb.Write(make([]byte, pad)); err != nil {
			return 0, err
		}
	}
	if err := wb.Flush(); err != nil {
		return 0, err
	}
	return int64(total), nil
}

// Open parses an index blob. The returned Index owns copies of its strings.
func Open(data []byte) (*Index, error) {
	return open(data, false)
}

// OpenBorrowed parses an index blob without copying dictionary strings. data
// must remain alive and unmodified for as long as the Index is used.
func OpenBorrowed(data []byte) (*Index, error) {
	return open(data, true)
}

func open(data []byte, borrow bool) (*Index, error) {
	if len(data) < indexHeader {
		return nil, fmt.Errorf("index: truncated header")
	}
	if string(data[0:4]) != indexMagic {
		return nil, fmt.Errorf("index: bad magic")
	}
	version := binary.LittleEndian.Uint16(data[4:6])
	if version != versionWithoutPositions && version != indexVersion {
		return nil, fmt.Errorf("index: unsupported version %d", version)
	}
	if h := binary.LittleEndian.Uint16(data[6:8]); h != indexHeader {
		return nil, fmt.Errorf("index: unsupported header size %d", h)
	}
	rec := dictRecord
	if version == versionWithoutPositions {
		rec = dictRecordV1
	}
	tokenCount64 := int64(binary.LittleEndian.Uint32(data[8:12]))
	postingsLen64 := int64(binary.LittleEndian.Uint32(data[12:16]))
	verseCount64 := int64(binary.LittleEndian.Uint32(data[16:20]))
	tokenBlobLen64 := int64(binary.LittleEndian.Uint32(data[20:24]))
	dictOff64 := int64(binary.LittleEndian.Uint32(data[24:28]))
	dictLen64 := int64(binary.LittleEndian.Uint32(data[28:32]))
	postOff64 := int64(binary.LittleEndian.Uint32(data[32:36]))
	docOff64 := int64(binary.LittleEndian.Uint32(data[40:44]))
	docLen64 := int64(binary.LittleEndian.Uint32(data[44:48]))
	bookOff64 := int64(binary.LittleEndian.Uint32(data[48:52]))
	bookLen64 := int64(binary.LittleEndian.Uint32(data[52:56]))
	totalTokens := binary.LittleEndian.Uint64(data[56:64])

	check := func(name string, off, size int64) error {
		if off < indexHeader || size < 0 || off > int64(len(data)) || size > int64(len(data))-off || off%8 != 0 {
			return fmt.Errorf("index: %s section out of range", name)
		}
		return nil
	}
	for _, s := range []struct {
		name     string
		off, len int64
	}{
		{"tokens", indexHeader, tokenBlobLen64},
		{"dictionary", dictOff64, dictLen64},
		{"postings", postOff64, postingsLen64},
		{"doc lengths", docOff64, docLen64},
		{"books", bookOff64, bookLen64},
	} {
		if err := check(s.name, s.off, s.len); err != nil {
			return nil, err
		}
	}
	if dictLen64 != tokenCount64*int64(rec) {
		return nil, fmt.Errorf("index: dictionary size mismatch")
	}
	if docLen64 != verseCount64*2 || bookLen64 != verseCount64*2 {
		return nil, fmt.Errorf("index: verse table size mismatch")
	}
	if verseCount64 == 0 {
		return nil, fmt.Errorf("index: no verses")
	}

	tokenCount := int(tokenCount64)
	verseCount := int(verseCount64)
	tokenBlobLen := int(tokenBlobLen64)
	dictOff := int(dictOff64)
	dictLen := int(dictLen64)
	postOff := int(postOff64)
	docOff := int(docOff64)
	bookOff := int(bookOff64)

	tokenBlob := data[indexHeader : indexHeader+tokenBlobLen]
	dict := data[dictOff : dictOff+dictLen]
	postSec := data[postOff : postOff+int(postingsLen64)]
	var posSec []byte
	if version >= indexVersion {
		// The positions section follows the books, aligned, and runs to the end
		// of the blob.
		start := (bookOff64 + bookLen64 + 7) &^ 7
		if start < indexHeader || start > int64(len(data)) || len(data)-int(start) == 0 {
			return nil, fmt.Errorf("index: positions section out of range")
		}
		posSec = data[start:]
	}

	ix := &Index{
		tokens:      make([]tokenEntry, tokenCount),
		docLen:      make([]uint16, verseCount),
		verseBook:   make([]uint16, verseCount),
		verseCount:  verseCount,
		totalTokens: totalTokens,
	}
	ix.avgLen = float64(totalTokens) / float64(verseCount)
	str := func(off, n int) (string, error) {
		if off < 0 || n < 0 || off > len(tokenBlob) || n > len(tokenBlob)-off {
			return "", fmt.Errorf("index: token out of range")
		}
		if n == 0 {
			return "", nil
		}
		raw := tokenBlob[off : off+n]
		if borrow {
			return unsafe.String(unsafe.SliceData(raw), len(raw)), nil
		}
		return string(raw), nil
	}

	if borrow {
		// The embedded blob is process-lifetime, so borrow its sections too.
		ix.postBytes = postSec
		ix.posBytes = posSec
	} else {
		ix.postBytes = append([]byte(nil), postSec...)
		if posSec != nil {
			ix.posBytes = append([]byte(nil), posSec...)
		}
	}

	// Validate the dictionary and every posting and position range eagerly.
	// Keeping this pass at startup preserves corruption detection without
	// retaining decoded posting arrays.
	prevToken := ""
	prevPos := 0
	for i := 0; i < tokenCount; i++ {
		// prevPos keeps the dictionary's position offsets monotonic: each
		// token's positions run to the next token's offset, and the last
		// token's run to the end of the section.
		r := dict[i*rec:]
		tok, err := str(int(binary.LittleEndian.Uint32(r[0:4])), int(binary.LittleEndian.Uint32(r[4:8])))
		if err != nil {
			return nil, err
		}
		if tok == "" {
			return nil, fmt.Errorf("index: empty token")
		}
		if i > 0 && tok <= prevToken {
			return nil, fmt.Errorf("index: dictionary is not sorted at %q", tok)
		}
		prevToken = tok
		df := int(binary.LittleEndian.Uint32(r[8:12]))
		poff := int(binary.LittleEndian.Uint32(r[12:16]))
		plen := int(binary.LittleEndian.Uint32(r[16:20]))
		if df <= 0 || df > verseCount {
			return nil, fmt.Errorf("index: document frequency out of range")
		}
		if poff > len(postSec) || plen > len(postSec)-poff {
			return nil, fmt.Errorf("index: postings out of range")
		}
		e := tokenEntry{
			token:   tok,
			docFreq: uint32(df),
			postOff: uint32(poff),
			postLen: uint32(plen),
		}
		if version >= indexVersion {
			pos := int(binary.LittleEndian.Uint32(r[20:24]))
			if pos < prevPos || pos > len(posSec) {
				return nil, fmt.Errorf("index: positions out of range")
			}
			prevPos = pos
			e.posOff = uint32(pos)
		}
		ix.tokens[i] = e
	}
	var tokenSum uint64
	for i := 0; i < verseCount; i++ {
		n := binary.LittleEndian.Uint16(data[docOff+i*2:])
		ix.docLen[i] = n
		tokenSum += uint64(n)
		book := binary.LittleEndian.Uint16(data[bookOff+i*2:])
		if book == 0 {
			return nil, fmt.Errorf("index: verse %d has no book", i)
		}
		ix.verseBook[i] = book
	}
	if tokenSum != totalTokens {
		return nil, fmt.Errorf("index: token total mismatch")
	}

	// Postings, and the positions that go with them, in one pass over each
	// token. Positions are validated eagerly so a corrupt pack is rejected at
	// open rather than producing phrase results from nonsense.
	if err := ix.validateSections(posSec == nil, verseCount); err != nil {
		return nil, err
	}
	return ix, nil
}

// validateSections checks every token's postings against its positions. The
// work is split across cores because it is a pure read of the blob, and opening
// the index is part of the time to first frame: the KJV's 650k postings and
// 790k positions take ~4 ms on one core.
func (ix *Index) validateSections(withoutPositions bool, verseCount int) error {
	workers := runtime.GOMAXPROCS(0)
	if workers > len(ix.tokens) {
		workers = len(ix.tokens)
	}
	if workers < 2 || len(ix.tokens) < 1024 {
		return ix.validateTokens(withoutPositions, verseCount, 0, len(ix.tokens))
	}
	if workers > 4 {
		workers = 4
	}
	errs := make([]error, workers)
	var wg sync.WaitGroup
	chunk := (len(ix.tokens) + workers - 1) / workers
	for w := 0; w < workers; w++ {
		lo := w * chunk
		hi := min(lo+chunk, len(ix.tokens))
		if lo >= hi {
			continue
		}
		wg.Add(1)
		go func(w, lo, hi int) {
			defer wg.Done()
			errs[w] = ix.validateTokens(withoutPositions, verseCount, lo, hi)
		}(w, lo, hi)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// validateTokens checks tokens [lo, hi).
func (ix *Index) validateTokens(withoutPositions bool, verseCount, lo, hi int) error {
	for i := lo; i < hi; i++ {
		e := &ix.tokens[i]
		post := ix.postBytes[e.postOff : e.postOff+e.postLen]
		if withoutPositions {
			if err := validatePostings(post, nil, int(e.docFreq), verseCount, ix.docLen); err != nil {
				return err
			}
			continue
		}
		start := int(e.posOff)
		end := len(ix.posBytes)
		if i+1 < len(ix.tokens) {
			end = int(ix.tokens[i+1].posOff)
		}
		if err := validatePostings(post, ix.posBytes[start:end], int(e.docFreq), verseCount, ix.docLen); err != nil {
			return err
		}
	}
	return nil
}

// validatePostings checks one token's posting byte range without materialising
// it, and the positions that belong to it when pos is not nil. Every posting
// must own exactly tf ascending positions inside its verse. One pass covers
// both, so opening an index with positions stays close to the cost of opening
// one without.
func validatePostings(post, pos []byte, count, verseCount int, docLen []uint16) error {
	p, q := 0, 0
	prev := uint32(0)
	for i := 0; i < count; i++ {
		delta, n := binary.Uvarint(post[p:])
		if n <= 0 || delta > math.MaxUint32 {
			return fmt.Errorf("index: bad posting delta")
		}
		p += n
		tf, n := binary.Uvarint(post[p:])
		if n <= 0 || tf == 0 || tf > math.MaxUint16 {
			return fmt.Errorf("index: bad posting frequency")
		}
		p += n
		if i == 0 {
			prev = uint32(delta)
		} else {
			if delta == 0 || uint64(prev)+delta > math.MaxUint32 {
				return fmt.Errorf("index: postings are not increasing")
			}
			prev += uint32(delta)
		}
		if int(prev) >= verseCount {
			return fmt.Errorf("index: posting verse out of range")
		}
		if pos == nil {
			continue
		}
		limit := int(docLen[prev])
		at := 0
		for k := 0; k < int(tf); k++ {
			v, n := binary.Uvarint(pos[q:])
			if n <= 0 {
				return fmt.Errorf("index: positions are short")
			}
			q += n
			if v == 0 || v > math.MaxUint16 {
				if k == 0 {
					return fmt.Errorf("index: zero position")
				}
				return fmt.Errorf("index: repeated position")
			}
			if k == 0 {
				at = int(v) - 1
			} else {
				at += int(v)
			}
			if at >= limit {
				return fmt.Errorf("index: position past the end of verse %d", prev)
			}
		}
	}
	if p != len(post) {
		return fmt.Errorf("index: trailing posting bytes")
	}
	if pos != nil && q != len(pos) {
		return fmt.Errorf("index: trailing position bytes")
	}
	return nil
}

// forEachPostingBytes scans a validated varint posting range.
func forEachPostingBytes(b []byte, fn func(posting)) {
	pos := 0
	prev := uint32(0)
	first := true
	for pos < len(b) {
		delta, n := binary.Uvarint(b[pos:])
		if n <= 0 {
			return
		}
		pos += n
		tf, n := binary.Uvarint(b[pos:])
		if n <= 0 {
			return
		}
		pos += n
		if first {
			prev = uint32(delta)
			first = false
		} else {
			prev += uint32(delta)
		}
		fn(posting{verse: prev, tf: uint16(tf)})
	}
}

func (ix *Index) findToken(tok string) int {
	i := sort.Search(len(ix.tokens), func(i int) bool { return ix.tokens[i].token >= tok })
	if i < len(ix.tokens) && ix.tokens[i].token == tok {
		return i
	}
	return -1
}

func (ix *Index) prefixRange(prefix string) (int, int) {
	lo := sort.Search(len(ix.tokens), func(i int) bool { return ix.tokens[i].token >= prefix })
	hi := lo
	for hi < len(ix.tokens) && len(ix.tokens[hi].token) >= len(prefix) && ix.tokens[hi].token[:len(prefix)] == prefix {
		hi++
	}
	return lo, hi
}
