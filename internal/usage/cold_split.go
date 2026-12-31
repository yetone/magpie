package usage

import (
	"encoding/binary"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/klauspost/compress/s2"
)

// A first start, with no sums kept on disk, built the page's cells, the
// heatmap's days and Codex's effort before the cut from one pairing of
// the whole history: every gateway call priced, every session row's
// message id in one set, every call matched in one map, ~210 MB of a
// ~355 MB live heap and a ~500 MB footprint on a year's history (#2278).
// They are built as a day's start advances them (pageAdvance), a few
// days of history at a time: a span's chunks are those with a row a
// pairing of it reaches, and each span's pairing is let go before the
// next.

// coldSpan is the days of history a first build pairs at a time. Zero
// pairs them all at once (tests compare the two). Four days held a
// span's pairing ~25 MB under two weeks' at the same CPU (#2278).
var coldSpan = 4

// coldSpanning, in tests, is told how many chunks each span pairs.
var coldSpanning func(chunks int)

// coldSpans calls fn for each span of days from since, or the day of the
// oldest row of sets, to cut, with the chunks of sets a pairing of that
// span reaches: those with a row from heatReach before it to heatReach
// after, of a chunk reaching past that its rows within it alone
// (within). A gateway block not priced yet is priced for its span alone,
// and let go after it. False: coldSpan is zero, and fn was not called.
func coldSpans(since, cut time.Time, sets [3][]*rowChunk, fn func(from, to time.Time, span [3][]*rowChunk)) bool {
	if coldSpan <= 0 {
		return false
	}
	let := holdGiants()
	first := chunkFirsts(sets)
	oldest := time.Time{}
	for _, set := range sets {
		for _, c := range set {
			if at := first(c); !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
				oldest = at
			}
		}
	}
	from := since
	// the oldest row's day in the cut's zone: a row's time keeps the zone
	// it was written in (a reported call's "t", a session file's, in UTC),
	// and its day there can be the one after, which began after the row
	// (#8000)
	oldest = oldest.In(cut.Location())
	if oldest.IsZero() {
		from = cut
	} else if day := time.Date(oldest.Year(), oldest.Month(), oldest.Day(), 0, 0, 0, 0, cut.Location()); from.Before(day) {
		from = day
	}
	var spans []spanOf
	for from.Before(cut) {
		to := time.Date(from.Year(), from.Month(), from.Day()+coldSpan, 0, 0, 0, 0, cut.Location())
		if to.After(cut) {
			to = cut
		}
		spans = append(spans, spanOf{from: from, to: to, lo: from.Add(-heatReach), hi: to.Add(heatReach)})
		from = to
	}
	parts := giantParts(spans, sets, first)
	let()
	for i, of := range spans {
		lo, hi := of.lo, of.hi
		var span [3][]*rowChunk
		alone := map[*blockPricer]*blockPricer{}
		var scratch foldScratch // the span's alone: no pairing holds it
		for k, set := range sets {
			for _, c := range set {
				at := first(c)
				if at.IsZero() || c.Latest.Before(lo) || !at.Before(hi) {
					continue
				}
				if b := c.lazy; b != nil {
					// priced into a copy: the query's stub stays one, and
					// the span's priced rows go back to the pool after it
					if alone[b] == nil {
						alone[b] = b.alone()
					}
					copy := *c
					copy.lazy = alone[b]
					c = &copy
				} else if of.cuts(c, at) {
					if giant := parts[c]; giant != nil {
						c = giant.open(i, &scratch)
					} else {
						c = c.within(lo, hi)
					}
					if c == nil {
						continue
					}
				}
				span[k] = append(span[k], c)
			}
		}
		if coldSpanning != nil {
			coldSpanning(chunksIn(span))
		}
		fn(of.from, of.to, span)
		for _, b := range alone {
			b.release()
		}
	}
	return true
}

// spanOf is a span of days, and the times of the rows a pairing of it
// reaches: from lo to before hi.
type spanOf struct{ from, to, lo, hi time.Time }

// cuts says whether c, of the oldest row at, is a session's that reaches
// past the span: the span pairs its rows within it alone.
func (s spanOf) cuts(c *rowChunk, at time.Time) bool {
	return c.raw == nil && (at.Before(s.lo) || !c.Latest.Before(s.hi))
}

// within says whether p is a row the span's pairing reaches, or one of no
// time.
func (s spanOf) within(p *packedRow) bool {
	t := p.Time()
	return t.IsZero() || !t.Before(s.lo) && t.Before(s.hi)
}

// giantParts is each giant session that spans cut, folded. Each is opened
// once, before the first span is paired: opened again for every span it
// reached, the buffer it was opened in, 37 MB for the largest of a real
// history, was held through every pairing of a first start, with the
// parts of the span's sessions open beside it (#2278).
func giantParts(spans []spanOf, sets [3][]*rowChunk, first func(*rowChunk) time.Time) map[*rowChunk]*foldedGiant {
	parts := map[*rowChunk]*foldedGiant{}
	var scratch foldScratch
	for _, set := range sets {
		for _, c := range set {
			at := first(c)
			if parts[c] != nil || !isGiant(c) || c.lazy != nil || at.IsZero() {
				continue
			}
			reaches := func(s spanOf) bool { return !c.Latest.Before(s.lo) && at.Before(s.hi) && s.cuts(c, at) }
			if !slices.ContainsFunc(spans, reaches) {
				continue
			}
			openedIn(nil, c, func(open *rowChunk) { parts[c] = foldGiant(c, open, spans, reaches, &scratch) })
		}
	}
	return parts
}

// foldedGiant is a giant session's rows and strings, compressed a block at
// a time, each until the last span that reads it. A row is in the reach of
// two spans or three: folded for each apart, as they are in memory, a real
// history's giants were 79 MB, and held 43 MB halfway through a first
// start. Once, a block's rows turned (turnRows), they are 26 MB.
type foldedGiant struct {
	c      *rowChunk // the session
	shapes [][rowTexts]uint32
	rows   []foldedBlock // foldRows rows each
	texts  []foldedBlock // foldStrings strings each, their lengths first
	count  int           // rows
	strs   int           // strings
	spans  []spanOf
	reach  []rowReach // by the span's place
}

// foldedBlock is some rows or strings compressed, let go after the span
// last; none reads it when it is below zero.
type foldedBlock struct {
	data []byte
	size int // opened
	lens int // of it, the strings' lengths, uvarints
	last int
}

// rowReach is where the rows within a span are, from the first of them to
// after the last, and how many.
type rowReach struct{ from, to, n int }

const (
	foldRows    = 1 << 12
	foldStrings = 1 << 13
)

// foldScratch is what giants are folded and opened in.
type foldScratch struct {
	packed, plain, turned []byte
	rows                  []packedRow
	ids                   []uint32 // zeros between two uses
}

// foldGiant folds c, opened as open, for the spans that reach it.
func foldGiant(c, open *rowChunk, spans []spanOf, reaches func(spanOf) bool, s *foldScratch) *foldedGiant {
	f := &foldedGiant{c: c, shapes: slices.Clone(open.Shapes), count: len(open.Rows), strs: len(open.Strings), spans: spans, reach: make([]rowReach, len(spans))}
	f.rows = unread((f.count + foldRows - 1) / foldRows)
	f.texts = unread((f.strs + foldStrings - 1) / foldStrings)
	for i, span := range spans {
		if !reaches(span) {
			continue
		}
		r := &f.reach[i]
		for j := range open.Rows {
			p := &open.Rows[j]
			if !span.within(p) {
				continue
			}
			if r.n == 0 {
				r.from = j
			}
			r.to, r.n = j+1, r.n+1
			for _, id := range open.texts(p) {
				f.texts[id/foldStrings].last = i
			}
		}
		for k := r.from / foldRows; k*foldRows < r.to; k++ {
			f.rows[k].last = i
		}
	}
	for k := range f.rows {
		if b := &f.rows[k]; b.last >= 0 {
			rows := rowBytes(open.Rows[k*foldRows : min((k+1)*foldRows, f.count)])
			b.size = len(rows)
			s.turned = grown(s.turned, b.size)
			turnRows(s.turned, rows)
			b.data = s.fold(s.turned)
		}
	}
	for k := range f.texts {
		if b := &f.texts[k]; b.last >= 0 {
			strs := open.Strings[k*foldStrings : min((k+1)*foldStrings, f.strs)]
			s.plain = s.plain[:0]
			for _, str := range strs {
				s.plain = binary.AppendUvarint(s.plain, uint64(len(str)))
			}
			b.lens = len(s.plain)
			for _, str := range strs {
				s.plain = append(s.plain, str...)
			}
			b.size = len(s.plain)
			b.data = s.fold(s.plain)
		}
	}
	return f
}

// unread is n blocks no span reads.
func unread(n int) []foldedBlock {
	blocks := make([]foldedBlock, n)
	for i := range blocks {
		blocks[i].last = -1
	}
	return blocks
}

// open is the session's rows within the span at i, as within gives them;
// nil for none. What no later span reads is let go: the spans are opened
// in order, each once.
func (f *foldedGiant) open(i int, s *foldScratch) *rowChunk {
	r := f.reach[i]
	if r.n == 0 {
		return nil
	}
	s.ids = grown(s.ids, f.strs)
	part := rowsPartOf(f.c, s.ids, r.n)
	open := &rowChunk{Shapes: f.shapes}
	for k := r.from / foldRows; k*foldRows < r.to; k++ {
		n := min(foldRows, f.count-k*foldRows)
		s.rows = grown(s.rows, n)
		s.unfold(&f.rows[k], i)
		unturnRows(rowBytes(s.rows), s.plain)
		for j := range s.rows {
			if p := &s.rows[j]; f.spans[i].within(p) {
				part.add(open, p, k*foldRows+j)
			}
		}
	}
	read := make([]bool, len(f.texts))
	for _, id := range part.order {
		read[id/foldStrings] = true
	}
	strs := make([]string, len(part.order))
	for k := range f.texts {
		if read[k] {
			b := &f.texts[k]
			s.unfold(b, i)
			ids := s.ids[k*foldStrings : min((k+1)*foldStrings, f.strs)]
			namedStrings(strs, ids, s.plain[:b.lens], s.plain[b.lens:])
		}
	}
	clear(s.ids)
	return part.end(strs)
}

// namedStrings puts the strings of a block that ids names, each its place
// in strs plus one, in one block of their own: lens are the block's
// strings' lengths, text the strings.
func namedStrings(strs []string, ids []uint32, lens, text []byte) {
	size := 0
	for rest, k := lens, 0; k < len(ids); k++ {
		n, w := binary.Uvarint(rest)
		if rest = rest[w:]; ids[k] != 0 {
			size += int(n)
		}
	}
	buf := make([]byte, 0, size)
	for _, id := range ids {
		n, w := binary.Uvarint(lens)
		if id != 0 {
			at := len(buf)
			buf = append(buf, text[:n]...)
			strs[id-1] = unsafe.String(unsafe.SliceData(buf[at:]), int(n))
		}
		lens, text = lens[w:], text[n:]
	}
}

// fold is b compressed, by way of s.
func (s *foldScratch) fold(b []byte) []byte {
	s.packed = grown(s.packed, s2.MaxEncodedLen(len(b)))
	return slices.Clone(s2.Encode(s.packed, b))
}

// unfold opens b, which fold made in this process, into s.plain for the
// span at i, and lets it go after its last.
func (s *foldScratch) unfold(b *foldedBlock, i int) {
	s.plain = grown(s.plain, b.size)
	if _, err := s2.Decode(s.plain, b.data); err != nil {
		panic(err)
	}
	if b.last <= i {
		b.data = nil
	}
}

// grown is b of n values, what they are left to the caller.
func grown[T any](b []T, n int) []T {
	if cap(b) < n {
		return make([]T, n)
	}
	return b[:n]
}

// rowBytes is rows' memory: a row holds no pointer.
func rowBytes(rows []packedRow) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(rows))), len(rows)*rowSize)
}

const rowSize = int(unsafe.Sizeof(packedRow{}))

// turnRows writes the rows' memory in rows to turned by the byte: every
// row's first, every row's second, and so on. A session's rows differ in a
// few of their bytes, so most of these runs are one value over and over,
// and the rows come to a quarter of what they compress to as they are.
func turnRows(turned, rows []byte) {
	n := len(rows) / rowSize
	for k := range rowSize {
		for i, column := 0, turned[k*n:(k+1)*n]; i < n; i++ {
			column[i] = rows[i*rowSize+k]
		}
	}
}

// unturnRows is turnRows back.
func unturnRows(rows, turned []byte) {
	n := len(rows) / rowSize
	for k := range rowSize {
		for i, v := range turned[k*n : (k+1)*n] {
			rows[i*rowSize+k] = v
		}
	}
}

// isGiant says whether c is opened in the buffer giants share.
func isGiant(c *rowChunk) bool { return len(c.Archive) > 0 && c.Count >= giantRows }

// within is c's rows from lo to before hi, and those of no time, as a
// chunk of its own; nil for none. A session written over weeks was
// paired whole in each span it reached: the last spans of a long
// history paired ~340k rows each, ~230k of them a few hundred such
// files' (#2278). Its rows past a span's reach pair with none of it.
// It has the strings its rows name alone, copied into one block of its
// own: a copy of the whole table held the whole file's decoded strings
// through each span it reached, 5–12 MB of a first start's most live
// heap (241–245 MB from 250–253).
func (c *rowChunk) within(lo, hi time.Time) (out *rowChunk) {
	rows := lentRows() // every string kept is copied below
	defer rows.release()
	openedIn(&rows, c, func(open *rowChunk) { out = c.withinOf(open, lo, hi) })
	return out
}

// withinOf is within of c, opened as open.
func (c *rowChunk) withinOf(open *rowChunk, lo, hi time.Time) *rowChunk {
	span := spanOf{lo: lo, hi: hi}
	// the rows counted first: grown by append, out's rows were 245 MB of
	// what a real history's start allocated, twice what they needed
	n := 0
	for i := range open.Rows {
		if span.within(&open.Rows[i]) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	part := rowsPartOf(c, make([]uint32, len(open.Strings)), n)
	for i := range open.Rows {
		if p := &open.Rows[i]; span.within(p) {
			part.add(open, p, i)
		}
	}
	size := 0
	for _, id := range part.order {
		size += len(open.Strings[id])
	}
	var b strings.Builder
	b.Grow(size)
	for _, id := range part.order {
		b.WriteString(open.Strings[id])
	}
	text := b.String()
	strs := make([]string, len(part.order))
	for i, id := range part.order {
		n := len(open.Strings[id])
		strs[i], text = text[:n], text[n:]
	}
	return part.end(strs)
}

// rowsPart is some rows of a session's chunk made a chunk of their own,
// with the strings they name alone.
type rowsPart struct {
	c, out *rowChunk
	actors codexActors
	ids    []uint32 // each of the session's strings' id in out, plus one
	order  []uint32 // out's strings by their id in the session, "" first
}

// rowsPartOf is a part of c for n rows; ids is a zero for each of its strings.
func rowsPartOf(c *rowChunk, ids []uint32, n int) *rowsPart {
	b := &rowsPart{c: c, out: &rowChunk{Source: c.Source, Computer: c.Computer}, ids: ids, order: []uint32{}}
	if len(ids) > 0 {
		ids[0], b.order = 1, append(b.order, 0)
	}
	b.out.Rows = make([]packedRow, 0, n)
	return b
}

// add adds p, the session's row at i, whose shape open has.
func (b *rowsPart) add(open *rowChunk, p *packedRow, i int) {
	t := open.texts(p)
	for k, id := range t {
		if b.ids[id] == 0 {
			b.order = append(b.order, id)
			b.ids[id] = uint32(len(b.order))
		}
		t[k] = b.ids[id] - 1
	}
	row := *p
	b.out.setTexts(&row, t)
	b.out.Rows = append(b.out.Rows, row)
	if b.c.codexActors.ids != nil {
		b.actors.add(b.c.codexActors.at(i))
	}
	if t := p.Time(); t.After(b.out.Latest) {
		b.out.Latest = t
	}
}

// end is the part, strs its strings in order.
func (b *rowsPart) end(strs []string) *rowChunk {
	out := b.out
	out.Strings = strs
	out.shapeIDs, out.codexActors = nil, b.actors
	out.Count = len(out.Rows)
	out.Bytes = int64(len(out.Rows)) * int64(rowSize)
	return out
}

// giantRows is the rows of a session opened in the buffer all such share.
// A real history's 23,000 sessions held 1.2 M rows, a third of them in six
// sessions of 23,000 to 114,000: the largest is 33 MB opened. Each pass
// over them grew a buffer of its own to that, and a first start's most
// live heap had ~110 MB of such buffers (#2278).
var giantRows = 1 << 14

// giants is the buffer giant sessions are opened in, one at a time.
var giants struct {
	sync.Mutex
	b *rowBuffer
	// kept says that b is one of keptRows', which goes back there.
	kept bool
	// holds are the passes that open them again and again: the buffer is
	// kept until none is left.
	holds int
}

// holdGiants keeps the giants' buffer between openings, until let.
func holdGiants() (let func()) {
	giants.Lock()
	giants.holds++
	giants.Unlock()
	return func() {
		giants.Lock()
		if giants.holds--; giants.holds == 0 {
			dropGiantBuffer()
		}
		giants.Unlock()
	}
}

// giantBufferFor is a buffer for a giant of n rows: a kept one with the room
// where a pass before left one, as a new one beside it would hold both.
func giantBufferFor(n int) (b *rowBuffer, kept bool) {
	for i := range keptRows {
		if b := keptRows[i].Load(); b != nil && cap(b.rows) >= n && keptRows[i].CompareAndSwap(b, nil) {
			return b, true
		}
	}
	return new(rowBuffer), false
}

// dropGiantBuffer lets go of the giants' buffer, a kept one back to where it
// was. giants is locked.
func dropGiantBuffer() {
	if giants.b != nil && giants.kept {
		keepRows(giants.b)
	}
	giants.b, giants.kept = nil, false
}

// openedIn has fn read c, opened: in rows' buffer, or a giant in the one
// they share. What it is given is good until it returns, its strings too,
// and it opens nothing itself.
func openedIn(rows *chunkRows, c *rowChunk, fn func(open *rowChunk)) {
	if !isGiant(c) {
		fn(rows.of(c))
		return
	}
	giants.Lock()
	defer giants.Unlock()
	if giants.b == nil {
		giants.b, giants.kept = giantBufferFor(c.Count)
	}
	b := giants.b
	giant := chunkRows{lent: true, b: b}
	fn(giant.of(c))
	b.open = rowChunk{}
	clear(b.strs[:cap(b.strs)])
	if giants.holds == 0 {
		dropGiantBuffer()
	}
}

// alone is a pricer of b's prices that keeps the blocks it prices to
// itself, until release.
func (b *blockPricer) alone() *blockPricer {
	o := *b
	o.shared, o.held, o.pooled = false, nil, nil
	return &o
}

// chunkFirsts is the time of each chunk's oldest row, zero for one with
// none. A named chunk's is kept by its serial: the page, the heatmap and
// Codex's effort each ask it of every chunk.
func chunkFirsts(sets [3][]*rowChunk) func(*rowChunk) time.Time {
	derivedUsed()
	firsts.Lock()
	firsts.turn++
	turn := firsts.turn
	if firsts.by == nil {
		firsts.by = map[uint64]chunkFirst{}
	}
	for k, kept := range firsts.by {
		if kept.turn+hintsKept < turn {
			delete(firsts.by, k)
		}
	}
	firsts.Unlock()
	rows := lentRows()
	known := map[*rowChunk]time.Time{}
	for _, set := range sets {
		for _, c := range set {
			if c.Latest.IsZero() {
				continue
			}
			if c.serial != 0 {
				firsts.Lock()
				kept, ok := firsts.by[c.serial]
				if ok {
					kept.turn = turn
					firsts.by[c.serial] = kept
				}
				firsts.Unlock()
				if ok {
					known[c] = kept.at
					continue
				}
			}
			read := c
			if c.lazy != nil {
				read = c.raw // the block's times are its priced copy's
			}
			var at time.Time
			openedIn(&rows, read, func(open *rowChunk) {
				for i := range open.Rows {
					if t := open.Rows[i].Time(); at.IsZero() || t.Before(at) {
						at = t
					}
				}
			})
			known[c] = at
			if c.serial != 0 {
				firsts.Lock()
				firsts.by[c.serial] = chunkFirst{at: at, turn: turn}
				firsts.Unlock()
			}
		}
	}
	rows.release()
	return func(c *rowChunk) time.Time { return known[c] }
}

type chunkFirst struct {
	at   time.Time
	turn uint64
}

var firsts struct {
	sync.Mutex
	by   map[uint64]chunkFirst
	turn uint64
}
