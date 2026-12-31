package usage

import (
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// pageBack is the rows before cut of a page with fewer than it shows since
// cut, as pageRowsBack read them, the newest first: it paired the chunks of
// up to 120 days for them on each ask, every 5s the Requests tab was open,
// while the cells that count them stood. It is of its pageOld, and goes with
// it: the settled chunks' rows, the filter and the sum of what the recent
// ones hold from before cut are the same, or the rows are read again. They
// are every heatOldFresh too, for a row that changed where its sum didn't.
type pageBack struct {
	at time.Time // when the rows were read
	// chunks name where the rows are from, for newest to order them by: no
	// chunk of the history is held by its rows
	chunks []*rowChunk
	parts  []*chunkPart
	rows   int
}

// pageBackMost is how many rows a page reaches for that are kept: ten pages
// of the Requests tab. Past it they are read on each ask.
const pageBackMost = 1000

// has is whether b holds the newest need rows before cut, each still of the
// Codex thread it was: what a thread is can be learned after its rows.
func (b *pageBack) has(need int, identities map[string]sessions.CodexIdentity) bool {
	if b == nil || b.rows < need || time.Since(b.at) >= heatOldFresh {
		return false
	}
	for _, part := range b.parts {
		for i := range part.newest.Load().rows {
			was := &part.newest.Load().rows[i].row
			is := codexIdentityRow(*was, was.codexActor, identities)
			if is.SessionRole != was.SessionRole || is.Session != was.Session || is.ParentAgent != was.ParentAgent {
				return false
			}
		}
	}
	return true
}

// with is what newest reads a page's rows from: ps's, the pairing of the
// rows since cut counted in parts, and b's.
func (b *pageBack) with(ps *pairedRows, parts []*chunkPart) (*pairedRows, []*chunkPart) {
	joined := *ps
	joined.all = append(slices.Clone(ps.all), b.chunks...)
	return &joined, append(slices.Clone(parts), b.parts...)
}

// keepBack is the rows before cut among the newest take f keeps of back, a
// pairing that reaches them. Nil, so that the next ask reads them again,
// when they are too many to hold, or when they and the rows since cut
// (recent, counted in parts) aren't back's page: a call at cut with its two
// halves on its two sides is one row paired whole, and two paired apart.
func keepBack(f Filter, cut time.Time, take int, back *pairedRows, backParts []*chunkPart, recent *pairedRows, parts []*chunkPart) *pageBack {
	if take > pageBackMost {
		return nil
	}
	page, read := back.newest(f, backParts, take)
	b := &pageBack{at: time.Now()}
	at := map[*rowChunk]int{}
	for _, ref := range page {
		if !ref.at.Before(cut) {
			continue
		}
		i, ok := at[ref.Chunk]
		if !ok {
			i = len(b.chunks)
			at[ref.Chunk] = i
			c, part := &rowChunk{}, &chunkPart{}
			c.Source.Path = strings.Clone(ref.Chunk.Source.Path)
			part.newest.Store(&chunkNewest{all: true})
			b.chunks, b.parts = append(b.chunks, c), append(b.parts, part)
		}
		part := b.parts[i]
		part.kept++
		kept := part.newest.Load()
		kept.rows = append(kept.rows, newestRow{i: int32(ref.Index), at: ref.at, order: ref.order, row: read[ref.rowRef]})
		b.rows++
	}
	ps, joined := b.with(recent, parts)
	again, readAgain := ps.newest(f, joined, take)
	if !samePage(page, again, read, readAgain) {
		return nil
	}
	return b
}

// samePage is whether two reads of a page's newest rows are of the same
// rows, each saying the same.
func samePage(a, b newestHeap, ofA, ofB map[rowRef]Row) bool {
	if len(a) != len(b) {
		return false
	}
	for _, page := range []newestHeap{a, b} {
		slices.SortFunc(page, func(x, y timedRef) int {
			if x.newer(y) {
				return -1
			}
			if y.newer(x) {
				return 1
			}
			return 0
		})
	}
	for i := range a {
		if !reflect.DeepEqual(ofA[a[i].rowRef], ofB[b[i].rowRef]) {
			return false
		}
	}
	return true
}
