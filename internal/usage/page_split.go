package usage

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	"unique"

	"github.com/yetone/magpie/internal/sessions"
)

// A page's cells of the rows before its last few days are kept as the
// heatmap's days are (heatSplit), in memory and in page-v1.json beside the
// sessions cache. A start's first page of All, the warm-up's, paired the
// whole history for them, every gateway call with its session row: after
// the heatmap's days and Codex's effort were kept, ~85 MB of a ~320 MB
// heap, and the Usage page's own first page paired it again beside it
// (#2278). Only the chunks of the days since cut are paired again, while
// what the cells before were counted of is the same and the page's rows
// are among theirs.

// pageOld is a page's cells of the rows before cut, from a pairing of
// every chunk, named as heatOld is. parts are the recent chunks' cells
// from cut on, as the last pairing of them paired them.
type pageOld struct {
	cut, since time.Time
	settled    []uint64
	before     heatSum
	at         time.Time
	key        string
	cells      *chunkPart
	parts      map[uint64]*chunkPart
	// back is the rows before cut the page showed, when it had some
	back *pageBack
}

// pageSplitting, in tests, is told how many chunks a split page pairs.
var pageSplitting func(chunks int)

// pageSplit is the cells of a page of p at now read through pass, the
// pairing its newest rows are read from and that pairing's cells, in its
// all's order. False: the page can't be split so (p begins after cut or
// ends before it, its chunks can't be named, or fewer than take rows the
// filter keeps are since cut), and nothing was paired for the page.
func pageSplit(p Period, f Filter, now time.Time, take int, pass *cellPass, gateways, chunks, others []*rowChunk, identities map[string]sessions.CodexIdentity, cache *partCache) (cells []*chunkPart, ps *pairedRows, newest []*chunkPart, ok bool) {
	since, until := p.Since(now), p.Until(now)
	cut := time.Date(now.Year(), now.Month(), now.Day()-heatRecent, 0, 0, 0, 0, now.Location())
	if cache.disk.root == "" || !cut.After(since) || !until.IsZero() && !until.After(cut) {
		return nil, nil, nil, false
	}
	sets := [3][]*rowChunk{gateways, chunks, others}
	recent, settled := splitAt(cut, sets)
	serials, named := pairSerials(settled[0], settled[1], settled[2])
	if !named {
		return nil, nil, nil, false
	}
	before := heatBefore(cut, recent)
	old := cache.pageOld
	same := func(o *pageOld) bool {
		return o != nil && o.cut.Equal(cut) && o.since.Equal(since) && o.before == before
	}
	kept := same(old) && slices.Equal(old.settled, serials) && time.Since(old.at) < heatOldFresh
	key := ""
	if !kept {
		k, named := heatSettledKey(cache.disk, cut, since, f, identities, settled, before)
		if !named {
			return nil, nil, nil, false
		}
		key = pageKeyOf(until, pass, k)
		switch {
		case same(old) && old.key == key:
			fresh := *old
			fresh.settled, fresh.at = serials, time.Now()
			old, kept = &fresh, true
		default:
			if c, at, found := pageDiskRead(key); found {
				if at >= pageDiskPages/2 {
					// read again near the end: kept from being the next dropped
					_ = pageDiskWrite(key, cut, since, c)
				}
				old, kept = &pageOld{cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, cells: c}, true
			} else if c, found := pageAdvance(cache.disk, cut, since, until, f, pass, identities, sets, key); found {
				old, kept = &pageOld{cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, cells: c}, true
			} else if c, found := pageDays(cache.disk, cut, since, f, pass, identities, sets, key, effortKeyOf(f, k)); found {
				old, kept = &pageOld{cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, cells: c}, true
			} else if c, found := pageCold(cut, since, pass, identities, sets, key, effortKeyOf(f, k)); found {
				old, kept = &pageOld{cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, cells: c}, true
			}
		}
	}
	if !kept {
		if pageSplitting != nil {
			pageSplitting(len(gateways) + len(chunks) + len(others))
		}
		ps, cache.pairsNext = pairRowsMemo(p, now, gateways, chunks, others, identities, cache.pairs)
		parts := ps.partsOf(pass, cache, identities)
		next := &pageOld{cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, cells: ps.cellsBefore(pass, cut)}
		cache.pageOldNext = next
		// not written, the cells are counted again on the next start
		_ = pageDiskWrite(key, cut, since, next.cells)
		return parts, ps, parts, true
	}
	if pageSplitting != nil {
		pageSplitting(chunksIn(recent))
	}
	next := *old
	next.parts = map[uint64]*chunkPart{}
	near := nearRows(cut, recent)
	ps = pairRowsIn(cut, until, near[0], near[1], near[2], identities)
	counted := ps.partsOf(pass, &partCache{old: old.parts, next: next.parts}, identities)
	newest = counted
	n := 0
	for _, part := range counted {
		n += part.kept
	}
	// the rows before cut the filter keeps are counted in the cells: with
	// none, every row of the page is since cut, and a search that matched
	// nothing older paired every reach back and then every chunk for none
	if n < take && old.cells.kept > 0 {
		// a page of rows older than cut: its cells stand, and its rows are
		// read from a pairing that reaches back as far as they are, which
		// the cells' days say: as many as there are when fewer than take
		need := min(take, n+old.cells.kept)
		if old.back.has(need-n, identities) {
			ps, newest = old.back.with(ps, counted)
		} else {
			back, backParts, found := pageRowsBack(since, cut, until, need, f, sets, identities, pageKeptFrom(old.cells, pass, n, need))
			if !found {
				// older than every reach: every chunk is paired for it
				if pageReaching != nil {
					pageReaching(len(chunks))
				}
				back, cache.pairsNext = pairRowsMemo(p, now, gateways, chunks, others, identities, cache.pairs)
				parts := back.partsOf(pass, cache, identities)
				next.back = keepBack(f, cut, take, back, parts, ps, counted)
				cache.pageOldNext = &next
				return parts, back, parts, true
			}
			next.back = keepBack(f, cut, take, back, backParts, ps, counted)
			ps, newest = back, backParts
		}
	}
	cache.pageOldNext = &next
	// the pairing of every chunk is not this page's, and stays the next's
	cache.pairsNext = cache.pairs
	// the settled chunks' cells stay kept for the next pairing of them all
	for _, set := range settled {
		for _, c := range set {
			if part := cache.old[c.serial]; part != nil {
				cache.next[c.serial] = part
			}
		}
	}
	return append([]*chunkPart{old.cells}, counted...), ps, newest, true
}

// pageReach is how many days before cut a page of rows older than it
// reaches back for them, each further only when the one before has too
// few: a page of the rows before cut, the newest page of a start after a
// few days away or of a model not used since, paired every chunk of the
// history for them, while its cells were kept (~30 MB of a ~125 MB heap
// on a real history, steady after).
var pageReach = [...]int{7, 30, 120}

// pageReaching, in tests, is told how many chunks each reach pairs.
var pageReaching func(chunks int)

// pageRowsBack is the pairing of the chunks a page's take newest rows f
// keeps are in, reaching back from cut no further than pageReach, and
// each chunk's part of what f keeps (newest reads its rows): no cells
// are counted, the page's are cut's. first, when not zero, is where the
// cells say the rows begin, reached for before pageReach's further
// reaches: a page 40 days back paired 7, 30 and 120 days of chunks one
// after another. False: since is reached first, or fewer rows are kept
// that far back.
func pageRowsBack(since, cut, until time.Time, take int, f Filter, sets [3][]*rowChunk, identities map[string]sessions.CodexIdentity, first time.Time) (*pairedRows, []*chunkPart, bool) {
	var froms []time.Time
	if !first.IsZero() && first.Before(cut) {
		froms = append(froms, first)
	}
	for _, days := range pageReach {
		if from := cut.AddDate(0, 0, -days); len(froms) == 0 || from.Before(froms[0]) {
			froms = append(froms, from)
		}
	}
	for _, from := range froms {
		if !from.After(since) {
			return nil, nil, false
		}
		recent, _ := splitAt(from, sets)
		if pageReaching != nil {
			pageReaching(chunksIn(recent))
		}
		recent = nearRows(from, recent)
		ps := pairRowsIn(from, until, recent[0], recent[1], recent[2], identities)
		parts, n := ps.keptParts(f)
		if n >= take {
			return ps, parts, true
		}
	}
	return nil, nil, false
}

// pageKeptFrom is when the newest rows before cut a page of need rows
// reaches back for begin, have of them being since cut, as old's cells,
// counted through pass, say by the day (or hour) of their rows; the
// oldest such day when they fall short, zero when they have none. A row
// turned away has no day in a cell: past its rows the reach goes on.
func pageKeptFrom(old *chunkPart, pass *cellPass, have, need int) time.Time {
	by := map[int32]int{}
	for i := range old.cells {
		c := &old.cells[i]
		if c.bits&cellKeep == 0 || c.bits&cellUncounted != 0 || c.bits&cellCharted == 0 {
			continue
		}
		by[c.bucket] += c.n
	}
	if len(by) == 0 {
		return time.Time{}
	}
	buckets := slices.Sorted(maps.Keys(by))
	b := buckets[0]
	for i := len(buckets) - 1; i >= 0; i-- {
		if have += by[buckets[i]]; have >= need {
			b = buckets[i]
			break
		}
	}
	if pass.hours {
		if b < 0 {
			return time.Time{}
		}
		return pass.since.Add(time.Duration(b) * time.Hour)
	}
	y, m, d := time.Unix(int64(b)*86400, 0).UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, pass.loc)
}

// keptParts is a part of each of ps's chunks, in all's order, with only
// the rows f keeps counted (kept), and how many in all.
func (ps *pairedRows) keptParts(f Filter) ([]*chunkPart, int) {
	parts := make([]*chunkPart, len(ps.all))
	rows := lentRows()
	defer rows.release()
	var r Row
	n := 0
	for i, c := range ps.all {
		part := &chunkPart{}
		ps.visitChunk(&rows, c, &r, func(_ timedRef, r *Row) {
			if f.keepsRow(r) {
				part.kept++
			}
		})
		n += part.kept
		parts[i] = part
	}
	return parts, n
}

// pageKeyOf is the key of a page's cells until, read through pass, of
// the settled chunks heatSettledKey names k.
func pageKeyOf(until time.Time, pass *cellPass, k string) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "page-v2\x00%d\x00%t\x00%t\x00%s", until.UnixNano(), pass.names, pass.hours, k)))
}

// pageAdvance is a page's cells before cut, from a page of the file's
// cells before an earlier cut counted under the same key there and the
// cells of a pairing of the chunks of the days between, written under
// key; or false.
func pageAdvance(d heatDiskRef, cut, since, until time.Time, f Filter, pass *cellPass, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key string) (*chunkPart, bool) {
	keys := map[int64]string{}
	var cells *chunkPart
	pageDiskOlder(cut, since, func(h pageDiskHead, entry func() (pageDiskEntry, bool)) bool {
		at := h.Cut.In(cut.Location())
		k, seen := keys[at.UnixNano()]
		var recent [3][]*rowChunk
		if !seen {
			var named bool
			if recent, k, named = settledAt(d, at, since, f, identities, sets); named {
				k = pageKeyOf(until, pass, k)
			}
			keys[at.UnixNano()] = k
		}
		if k == "" || k != h.Key {
			return false
		}
		e, ok := entry()
		if !ok {
			return false
		}
		if seen {
			recent, _ = splitAt(at, sets)
		}
		if pageSplitting != nil {
			pageSplitting(chunksIn(recent))
		}
		between := pairRowsIn(at, until, recent[0], recent[1], recent[2], identities).cellsBefore(pass, cut)
		cells = addCells(pageDiskPart(e), between)
		_ = pageDiskWrite(key, cut, since, cells)
		return true
	})
	if cells != nil {
		return cells, true
	}
	return nil, false
}

// pageCold is a page's cells before cut from since, of a pairing a few
// days at a time (coldSpans), written under key; or false. With
// effortKey, Codex's effort before cut is counted of the same pairing and
// kept under it, when the file doesn't have it: a first start paired the
// whole history for the warm-up's page and again for the effort of the
// same period, ~65 and ~105 MB of its live heap one after the other, and
// seconds of CPU each (#2278).
func pageCold(cut, since time.Time, pass *cellPass, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key, effortKey string) (*chunkPart, bool) {
	cells := &chunkPart{}
	var effort effortSums
	if effortKey != "" {
		if !effortDiskHas(effortKey) {
			effort = effortSums{}
		}
	}
	if !coldSpans(since, cut, sets, func(from, to time.Time, span [3][]*rowChunk) {
		ps := pairRowsIn(from, to, span[0], span[1], span[2], identities)
		cells = addCells(cells, ps.cellsBefore(pass, to))
		if effort != nil {
			ps.visitActors(effort.add)
		}
	}) {
		return nil, false
	}
	_ = pageDiskWrite(key, cut, since, cells)
	if effort != nil {
		_ = effortDiskWrite(effortKey, cut, since, effort.values())
	}
	return cells, true
}

// effortKeyOf is the key Codex's effort before the cut is kept under, of
// the settled chunks heatSettledKey names k for f; "" when f filters
// anything, as the effort is of every row.
func effortKeyOf(f Filter, k string) string {
	if f != (Filter{}) {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("effort-v1\x00"+k)))
}

// addCells is the cells of a and of b, the later, as one part: a cell of
// the same names, bits and bucket added up, in the order of their last.
func addCells(a, b *chunkPart) *chunkPart {
	out := &chunkPart{kept: a.kept + b.kept, first: a.first}
	out.keepBig(a.bigWrite())
	out.keepBig(b.bigWrite())
	if a.speeds != nil || b.speeds != nil {
		out.speeds = speedRank{}
		out.speeds.merge(a.speeds)
		out.speeds.merge(b.speeds)
	}
	if !b.first.IsZero() && (out.first.IsZero() || b.first.Before(out.first)) {
		out.first = b.first
	}
	key := func(c pageCell) pageCell {
		c.n, c.d = 0, Totals{}
		return c
	}
	later := make(map[pageCell]int, len(b.cells))
	for i, c := range b.cells {
		later[key(c)] = i
	}
	cells := slices.Clone(b.cells)
	out.cells = make([]pageCell, 0, len(a.cells)+len(b.cells))
	for _, c := range a.cells {
		if i, ok := later[key(c)]; ok {
			cells[i].n += c.n
			cells[i].d.plus(&c.d)
			continue
		}
		out.cells = append(out.cells, c)
	}
	out.cells = append(out.cells, cells...)
	return out
}

// cellsBefore is the cells of ps's rows before cut as one part: each
// chunk's, in all's order, a cell of the same names, bits and bucket
// added up, in the order of their last.
func (ps *pairedRows) cellsBefore(pass *cellPass, cut time.Time) *chunkPart {
	before := *ps
	before.until = cut
	rows := lentRows() // part keeps unique's handles
	defer rows.release()
	var r Row
	var sum cellSum
	for _, c := range ps.all {
		sum.add(pass.part(&before, &rows, c, &r))
	}
	return sum.done()
}

// cellSum adds chunks' cells up, in the order they are given.
type cellSum struct {
	out  chunkPart
	at   map[pageCell]int
	last []int // by cell, the newest place it was seen in
	seq  int
}

func (s *cellSum) add(part *chunkPart) {
	s.out.kept += part.kept
	s.out.keepBig(part.bigWrite())
	if part.speeds != nil {
		if s.out.speeds == nil {
			s.out.speeds = speedRank{}
		}
		s.out.speeds.merge(part.speeds)
	}
	if !part.first.IsZero() && (s.out.first.IsZero() || part.first.Before(s.out.first)) {
		s.out.first = part.first
	}
	if s.at == nil {
		s.at = map[pageCell]int{}
	}
	for _, cell := range part.cells {
		s.seq++
		k := cell
		k.n, k.d = 0, Totals{}
		i, ok := s.at[k]
		if !ok {
			i = len(s.out.cells)
			s.at[k] = i
			s.out.cells = append(s.out.cells, k)
			s.last = append(s.last, 0)
		}
		s.out.cells[i].n += cell.n
		s.out.cells[i].d.plus(&cell.d)
		s.last[i] = s.seq
	}
}

// done is the sum, its cells in the order each was last seen in.
func (s *cellSum) done() *chunkPart {
	order := make([]int, len(s.out.cells))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(s.last[a], s.last[b]) })
	cells := make([]pageCell, len(order))
	for i, j := range order {
		cells[i] = s.out.cells[j]
	}
	s.out.cells = cells
	return &s.out
}

func pageDiskPath() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "page-v1.json")
}

// pageDiskCell is a pageCell as the file holds it.
type pageDiskCell struct {
	Provider   string `json:"p,omitempty"`
	Agent      string `json:"a,omitempty"`
	Model      string `json:"m,omitempty"`
	Kind       string `json:"k,omitempty"`
	CallerID   string `json:"ci,omitempty"`
	CallerName string `json:"cn,omitempty"`
	Account    string `json:"ac,omitempty"`
	Computer   string `json:"co,omitempty"`
	Source     uint8  `json:"s,omitempty"`
	Bits       uint16 `json:"b,omitempty"`
	Bucket     int32  `json:"u,omitempty"`
	N          int    `json:"n"`
	D          Totals `json:"d"`
}

// pageDiskEntry is one page's cells, under the key they were counted
// under.
type pageDiskEntry struct {
	Key   string         `json:"key"`
	Cut   time.Time      `json:"cut,omitzero"`
	Since time.Time      `json:"since,omitzero"`
	At    time.Time      `json:"at"`
	Kept  int            `json:"kept"`
	First time.Time      `json:"first"`
	Cells []pageDiskCell `json:"cells"`
	// Speeds are the model speed ranking's counts, by model and provider
	// (speed_rank.go)
	Speeds speedRank `json:"speeds,omitempty"`
	// Big is the largest cache write (BigWrite); settledCountVersion 3
	// keys the entries that hold one
	Big BigWrite `json:"big,omitzero"`
}

// pageDiskPages bounds the pages the file holds, the last written or read
// again first: the warm-up's All, the Usage page's period, the tray's
// periods and the filters a reader picks. Four let a reader's few filters
// drop the warm-up's, and every start after paired the whole history again.
const pageDiskPages = 8

// pageDiskIndex is where each page in page-v1.json is, for the file of
// one size and time. A new filter, search or range read the whole file
// into structs to look for its page (~190 ms over an 8 MB file, 2M
// allocations) and, its cells counted, again to write them beside the
// rest: twice for each word a reader typed into the Requests page's
// search (yyhhyyyyyy and xuanwo on X). The file is now scanned once for
// where its pages are, and only the page asked for is read; a write
// copies the other pages' bytes as they are, and knows where it put each.
var pageDiskIndex struct {
	sync.Mutex
	path  string
	size  int64
	mod   time.Time
	heads []pageDiskHead
}

// pageDiskHead is a page of the file without its cells: its key, cut and
// since, and its bytes' place in the file.
type pageDiskHead struct {
	Key      string    `json:"key"`
	Cut      time.Time `json:"cut,omitzero"`
	Since    time.Time `json:"since,omitzero"`
	from, to int64
	// cells is how many cells the page holds, so reading them makes
	// their slice once
	cells int
}

// pageDiskScanning, in tests, is told each time the file is scanned for
// where its pages are.
var pageDiskScanning func()

// pageDiskHeads is the file's pages in order, and the file's bytes when
// whole is set or the file had to be scanned; the index's lock is held.
func pageDiskHeads(whole bool) ([]pageDiskHead, []byte) {
	idx := &pageDiskIndex
	path := pageDiskPath()
	st, err := os.Stat(path)
	if err != nil {
		idx.path, idx.heads = "", nil
		return nil, nil
	}
	if idx.path == path && idx.size == st.Size() && idx.mod.Equal(st.ModTime()) {
		if !whole {
			return idx.heads, nil
		}
		if b, err := os.ReadFile(path); err == nil && int64(len(b)) == idx.size {
			return idx.heads, b
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		idx.path, idx.heads = "", nil
		return nil, nil
	}
	if st, err = os.Stat(path); err != nil {
		idx.path, idx.heads = "", nil
		return nil, nil
	}
	heads := scanPageDisk(b)
	if int64(len(b)) == st.Size() {
		idx.path, idx.size, idx.mod, idx.heads = path, st.Size(), st.ModTime(), heads
	} else { // written over meanwhile: scanned again next time
		idx.path, idx.heads = "", nil
	}
	return heads, b
}

// scanPageDisk is where each page of b, the file's bytes, is; none when b
// is not a list of pages, as a file that doesn't parse holds none. A
// json.Decoder copied the whole file into a buffer of its own, grown by
// doubling (~17 MB for an 11 MB file), and parsed every page's cells
// twice for their key: each page's bytes are now found by their brackets,
// its cells counted on the way, and only the rest of the page is parsed.
// Its cells are parsed when the page is read (pageDiskEntryAt).
func scanPageDisk(b []byte) []pageDiskHead {
	if pageDiskScanning != nil {
		pageDiskScanning()
	}
	i := jsonSpace(b, 0)
	if i >= len(b) || b[i] != '[' {
		return nil
	}
	var heads []pageDiskHead
	var rest []byte
	i = jsonSpace(b, i+1)
	if i < len(b) && b[i] == ']' {
		i++
	} else {
		for {
			if i >= len(b) || b[i] != '{' {
				return nil
			}
			h, ok := pageDiskHeadAt(b, i, &rest)
			if !ok {
				return nil
			}
			heads = append(heads, h)
			i = jsonSpace(b, int(h.to))
			if i < len(b) && b[i] == ',' {
				i = jsonSpace(b, i+1)
				continue
			}
			if i >= len(b) || b[i] != ']' {
				return nil
			}
			i++
			break
		}
	}
	if jsonSpace(b, i) != len(b) {
		return nil
	}
	return heads
}

// pageDiskHeadAt is the head of the page whose object opens at b[from],
// parsed from the object less its cells member, which is only counted;
// rest is room to put the object less its cells in.
func pageDiskHeadAt(b []byte, from int, rest *[]byte) (pageDiskHead, bool) {
	h := pageDiskHead{from: int64(from)}
	cellsAt, cellsEnd := -1, -1
	i := from + 1
	for {
		i = jsonSpace(b, i)
		if i >= len(b) {
			return h, false
		}
		if b[i] == '}' {
			i++
			break
		}
		if b[i] == ',' {
			i++
			continue
		}
		if b[i] != '"' {
			return h, false
		}
		k := i
		i = jsonEnd(b, i, nil)
		if i < 0 {
			return h, false
		}
		key := b[k:i]
		if i = jsonSpace(b, i); i >= len(b) || b[i] != ':' {
			return h, false
		}
		var n *int
		if cellsAt < 0 && string(key) == `"cells"` {
			n = &h.cells
		}
		if i = jsonEnd(b, jsonSpace(b, i+1), n); i < 0 {
			return h, false
		}
		if n != nil {
			cellsAt, cellsEnd = k, i
		}
	}
	h.to = int64(i)
	obj := b[from:i]
	if cellsAt >= 0 {
		head := bytes.TrimRight(b[from:cellsAt], " \t\r\n")
		tail := bytes.TrimLeft(b[cellsEnd:i], " \t\r\n")
		if len(head) > 1 {
			if head[len(head)-1] != ',' {
				return h, false
			}
			head = head[:len(head)-1] // its comma: tail has its own, or closes
		} else if len(tail) > 0 && tail[0] == ',' {
			tail = tail[1:]
		}
		*rest = append(append((*rest)[:0], head...), tail...)
		obj = *rest
	}
	if json.Unmarshal(obj, &h) != nil {
		return h, false
	}
	return h, true
}

// jsonSpace is the first byte from i of b that isn't JSON's whitespace.
func jsonSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') {
		i++
	}
	return i
}

// jsonEnd is where the JSON value at b[i] ends, by its quotes and
// brackets, or -1 when b ends first; n, when given, is told how many
// values an array or object at b[i] holds. What is between the brackets
// is checked when it is parsed.
func jsonEnd(b []byte, i int, n *int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		for i++; i < len(b); i++ {
			switch b[i] {
			case '\\':
				i++
			case '"':
				return i + 1
			}
		}
		return -1
	case '{', '[':
	default:
		for i < len(b) && b[i] != ',' && b[i] != '}' && b[i] != ']' && b[i] != ' ' && b[i] != '\n' && b[i] != '\r' && b[i] != '\t' {
			i++
		}
		return i
	}
	depth, commas, any := 0, 0, false
	for ; i < len(b); i++ {
		switch c := b[i]; c {
		case '"':
			any = any || depth == 1
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
		case '{', '[':
			any = any || depth == 1
			depth++
		case '}', ']':
			if depth--; depth == 0 {
				if n != nil && any {
					*n = commas + 1
				}
				return i + 1
			}
		case ',':
			if depth == 1 {
				commas++
			}
		case ' ', '\n', '\r', '\t':
		default:
			any = any || depth == 1
		}
	}
	return -1
}

// pageDiskEntryAt is the page of the file's bytes b that h names.
func pageDiskEntryAt(b []byte, h pageDiskHead) (pageDiskEntry, bool) {
	var e pageDiskEntry
	if h.cells > 0 && h.to <= int64(len(b)) && h.cells <= int(h.to-h.from)/2 {
		e.Cells = make([]pageDiskCell, 0, h.cells) // grown by doubling, ~2× the cells' room went
	}
	if h.to > int64(len(b)) || json.Unmarshal(b[h.from:h.to], &e) != nil || e.Key != h.Key {
		return pageDiskEntry{}, false
	}
	return e, true
}

// pageDiskFind is where in the file the page of key is, or false.
func pageDiskFind(key string) (int, bool) {
	pageDiskIndex.Lock()
	defer pageDiskIndex.Unlock()
	heads, _ := pageDiskHeads(false)
	for at, h := range heads {
		if h.Key == key {
			return at, true
		}
	}
	return 0, false
}

// pageDiskRead is the cells the file holds under key and where in the file
// they are, or false.
func pageDiskRead(key string) (*chunkPart, int, bool) {
	pageDiskIndex.Lock()
	defer pageDiskIndex.Unlock()
	heads, b := pageDiskHeads(false)
	for at, h := range heads {
		if h.Key != key {
			continue
		}
		if b == nil {
			_, b = pageDiskHeads(true)
		}
		if e, ok := pageDiskEntryAt(b, h); ok {
			return pageDiskPart(e), at, true
		}
		pageDiskIndex.path = "" // not where the index said: scanned again
		return nil, 0, false
	}
	return nil, 0, false
}

// pageDiskOlder is each page of the file with a cut before cut and since's
// since, in the file's order; read stops at the first one it takes.
func pageDiskOlder(cut, since time.Time, read func(pageDiskHead, func() (pageDiskEntry, bool)) bool) {
	pageDiskIndex.Lock()
	heads, b := pageDiskHeads(true)
	pageDiskIndex.Unlock()
	for _, h := range heads {
		if h.Cut.IsZero() || !h.Cut.Before(cut) || !h.Since.Equal(since) {
			continue
		}
		if read(h, func() (pageDiskEntry, bool) { return pageDiskEntryAt(b, h) }) {
			return
		}
	}
}

// pageDiskOf is a part as the file keeps it: what pageDiskPart reads back.
func pageDiskOf(key string, cut, since time.Time, part *chunkPart) pageDiskEntry {
	e := pageDiskEntry{Key: key, Cut: cut, Since: since, At: time.Now(), Kept: part.kept, First: part.first, Cells: make([]pageDiskCell, len(part.cells)), Speeds: part.speeds, Big: part.bigWrite()}
	for i := range part.cells {
		c := &part.cells[i]
		e.Cells[i] = pageDiskCell{
			Provider: c.provider.Value(), Agent: c.agent.Value(), Model: c.model.Value(), Kind: c.kind.Value(),
			CallerID: c.callerID.Value(), CallerName: c.callerName.Value(), Account: c.account.Value(), Computer: c.computer.Value(),
			Source: c.source, Bits: c.bits, Bucket: c.bucket, N: c.n, D: c.d,
		}
	}
	return e
}

// pageDiskPart is e's cells as one part.
func pageDiskPart(e pageDiskEntry) *chunkPart {
	part := &chunkPart{kept: e.Kept, cells: make([]pageCell, len(e.Cells)), speeds: e.Speeds}
	part.keepBig(e.Big)
	if !e.First.IsZero() {
		part.first = e.First.In(time.Local)
	}
	for i, c := range e.Cells {
		part.cells[i] = pageCell{
			provider: unique.Make(c.Provider), agent: unique.Make(c.Agent), model: unique.Make(c.Model), kind: unique.Make(c.Kind),
			callerID: unique.Make(c.CallerID), callerName: unique.Make(c.CallerName), account: unique.Make(c.Account), computer: unique.Make(c.Computer),
			source: c.Source, bits: c.Bits, bucket: c.Bucket, n: c.N, d: c.D,
		}
	}
	return part
}

// pageDiskWrite keeps part, a page's cells before cut from since, under
// key with the pages written last, through a file renamed over the last.
func pageDiskWrite(key string, cut, since time.Time, part *chunkPart) error {
	saveAsks() // the asks its rows were made of first (catalogBase)
	e := pageDiskOf(key, cut, since, part)
	first, err := json.Marshal(e)
	if err != nil {
		return err
	}
	pageDiskIndex.Lock()
	defer pageDiskIndex.Unlock()
	heads, old := pageDiskHeads(true)
	// the other pages' bytes as the file has them, after this one
	b := make([]byte, 0, len(first)+len(old)+2)
	b = append(append(b, '['), first...)
	kept := []pageDiskHead{{Key: e.Key, Cut: e.Cut, Since: e.Since, from: 1, to: int64(len(b)), cells: len(e.Cells)}}
	for _, h := range heads {
		if h.Key == key || len(kept) >= pageDiskPages {
			continue
		}
		b = append(b, ',')
		from := int64(len(b))
		b = append(b, old[h.from:h.to]...)
		h.from, h.to = from, int64(len(b))
		kept = append(kept, h)
	}
	b = append(b, ']')
	path := pageDiskPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".page-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = out.Write(b)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(out.Name(), path); err != nil {
		return err
	}
	// what was written is where kept says, unless the file was written
	// over since: its time and size are another's then, scanned next time
	pageDiskIndex.path = ""
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(b)) {
		pageDiskIndex.path, pageDiskIndex.size, pageDiskIndex.mod, pageDiskIndex.heads = path, st.Size(), st.ModTime(), kept
	}
	return nil
}
