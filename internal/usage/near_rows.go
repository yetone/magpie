package usage

import (
	"sync"
	"time"
)

// nearKept is how many cuts a session's rows outlive the last that used
// them. A poll of the page cuts for its recent rows and for each reach
// back, and one that reaches back comes every few polls.
const nearKept = 24

// nearKey is a session's rows from lo, its file's as it last was.
type nearKey struct {
	path, computer string
	lo             int64
}

type nearCut struct {
	serial uint64    // of the session the rows were read from
	c      *rowChunk // nil for none
	whole  bool      // most of the session is near: it is read as it is
	turn   uint64
}

var nears struct {
	sync.Mutex
	by   map[nearKey]nearCut
	turn uint64
	// most is the rows of the largest session paired since letGiantRows
	most int
}

// nearForever is past every row: a cut ends where its session does.
var nearForever = time.Unix(1<<40, 0)

// nearCutting, in tests, is told each session cut.
var nearCutting func(c *rowChunk)

// giantLetting, in tests, is told each buffer let go of, by its rows.
var giantLetting func(rows int)

// nearRows is sets with each giant session cut to its rows from
// heatReach before from on, the ones a pairing of the rows since from
// can reach. The page polls every few seconds, and a pairing passes over
// its sessions six times: one session of 114,000 rows, written to within
// the days the page's rows reached back over, was opened whole in every
// pass, and the buffer it was opened in, 33 MB, was most of what the page
// held (#2278). A cut is kept packed, with a serial of its own, while its
// session is as it was: what is kept of a chunk by its serial (ids,
// hints, counted parts) stands for it too.
func nearRows(from time.Time, sets [3][]*rowChunk) [3][]*rowChunk {
	lo := from.Add(-heatReach)
	derivedUsed()
	nears.Lock()
	nears.turn++
	turn := nears.turn
	for k, kept := range nears.by {
		if kept.turn+nearKept < turn {
			delete(nears.by, k)
		}
	}
	nears.Unlock()
	defer func() {
		nears.Lock()
		defer nears.Unlock()
		for _, set := range sets {
			for _, c := range set {
				nears.most = max(nears.most, c.Count)
			}
		}
	}()
	defer holdGiants()() // cut one after another, in one buffer
	for k, set := range sets {
		copied := false
		for i, c := range set {
			if !cutsNear(c) {
				continue
			}
			cut := nearOf(c, lo, turn)
			if cut == c {
				continue
			}
			if !copied {
				// the caller's own set stays as it is
				set, copied = append([]*rowChunk(nil), set...), true
			}
			set[i] = cut
		}
		if !copied {
			continue
		}
		kept := set[:0]
		for _, c := range set {
			if c != nil {
				kept = append(kept, c)
			}
		}
		sets[k] = kept
	}
	return sets
}

// cutsNear says whether c is cut: a giant, and one whose rows are all
// that is read of it.
func cutsNear(c *rowChunk) bool {
	return isGiant(c) && c.serial != 0 && c.raw == nil && c.lazy == nil && !c.probes &&
		c.codexCompactions == nil && c.codexIdentities == nil
}

// nearOf is c's rows from lo on, nil for none, or c when most of them are.
func nearOf(c *rowChunk, lo time.Time, turn uint64) *rowChunk {
	key := nearKey{path: c.Source.Path, computer: c.Computer, lo: lo.UnixNano()}
	nears.Lock()
	kept, ok := nears.by[key]
	if ok = ok && kept.serial == c.serial; ok {
		kept.turn = turn
		nears.by[key] = kept
	}
	nears.Unlock()
	if !ok {
		if nearCutting != nil {
			nearCutting(c)
		}
		kept = nearCut{serial: c.serial, turn: turn}
		rows := lentRows() // every string kept is copied
		openedIn(&rows, c, func(open *rowChunk) {
			span, n := spanOf{lo: lo, hi: nearForever}, 0
			for i := range open.Rows {
				if span.within(&open.Rows[i]) {
					n++
				}
			}
			if kept.whole = 2*n > len(open.Rows); !kept.whole {
				kept.c = c.withinOf(open, lo, nearForever)
			}
		})
		rows.release()
		if kept.c != nil {
			kept.c = kept.c.pack()
			kept.c.serial = nextChunkSerial()
		}
		nears.Lock()
		if nears.by == nil {
			nears.by = map[nearKey]nearCut{}
		}
		nears.by[key] = kept
		nears.Unlock()
	}
	if kept.whole {
		return c
	}
	return kept.c
}

// dropNears lets go of every cut, and says how many were kept.
func dropNears() int {
	nears.Lock()
	defer nears.Unlock()
	n := len(nears.by)
	nears.by = nil
	return n
}

// letGiantRows lets go of the kept buffers a giant session was opened in, but
// for the ones the page's next pairing fills again. They are kept for the
// next pass, and a page polled every few seconds kept one as long as it was
// open, with nothing left to open in it.
func letGiantRows() {
	nears.Lock()
	least := max(giantRows, 2*nears.most+1)
	nears.most = 0
	nears.Unlock()
	for i := range keptRows {
		b := keptRows[i].Load()
		if b != nil && cap(b.rows) >= least && keptRows[i].CompareAndSwap(b, nil) && giantLetting != nil {
			giantLetting(cap(b.rows))
		}
	}
}
