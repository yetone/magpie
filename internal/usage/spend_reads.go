package usage

import (
	"sync"
	"time"
)

// spendBook is what a memo of what was spent (spendMemo,
// providerSpendMemo) has besides its sums: which log they are of, and the
// reads of it under way, one an id (a key's or a provider's). Every request
// for a key or a provider with a cap or a budget asks such a memo before it
// is routed, so a cold one is asked by all the requests in flight at once,
// and each read the same month of calls for itself (#11204): now one reads
// them and the others wait for it. One reader a key is ggbdpq's (#9343).
type spendBook struct {
	sync.Mutex
	path  string
	loads map[string]*spendLoad
	// writes counts an id's calls that Append is writing, whose lines may be
	// in the log though no sum has them yet
	writes map[string]int
}

// spendLoad is the read of one id's calls under way.
type spendLoad struct {
	done  chan struct{} // closed when it is over
	want  any           // what of the id it reads: spendAsk.want
	reads int           // the reads begun, more than one when Append wrote meanwhile
	// Append wrote a call of the id since the last read began, or was
	// writing one when it ended: that read counted it, or not
	dirty bool
	// what the last read came to, nil after a panic
	v  any
	ok bool
}

// spendTries is how many times the log is read for one answer while Append
// keeps writing calls of its id. The first alone reads all of them (tally).
const spendTries = 3

// spendAsk is one question to a spendBook. forget, hit and keep run with
// the book held; read never does.
type spendAsk[T any] struct {
	id   string
	want any // comparable: another ask with the same one has the same answer
	// forget drops what the memo keeps, which is of another log
	forget func()
	// hit is the answer kept, false when there is none fresh
	hit func() (T, bool)
	// read reads the log, and goes on from where it was when called again;
	// false when the log can't be read
	read func() (T, bool)
	// keep keeps what a read begun at at came to
	keep func(v T, at time.Time)
}

// get is a's answer: the one kept, else read from the log, once for all who
// ask it meanwhile. A call Append writes during the read may be in it or
// not, so it is read again then, and past spendTries it is answered with
// and not kept. false when the log couldn't be read: unknown, never none.
func (a spendAsk[T]) get(b *spendBook) (T, bool) {
	var before *spendLoad // the read waited for
	var begun int         // its reads begun when the wait did
	for {
		path := Path()
		b.Lock()
		if b.path != path {
			b.path, b.loads = path, nil
			a.forget()
		}
		if v, ok := a.hit(); ok {
			b.Unlock()
			return v, true
		}
		// One that wasn't kept answers those who asked the same before it
		// began, as a read of their own would, and one that found the log
		// unreadable all of them. Anyone else reads for itself.
		if before != nil && before.want == a.want && before.v != nil && (!before.ok || before.reads > begun) {
			b.Unlock()
			return before.v.(T), before.ok
		}
		load := b.loads[a.id]
		if load == nil {
			load = &spendLoad{done: make(chan struct{}), want: a.want, reads: 1}
			if b.loads == nil {
				b.loads = map[string]*spendLoad{}
			}
			b.loads[a.id] = load
			b.Unlock()
			return a.lead(b, load)
		}
		before, begun = load, load.reads
		b.Unlock()
		<-load.done
	}
}

// lead does load's reads and keeps what they came to.
func (a spendAsk[T]) lead(b *spendBook, load *spendLoad) (T, bool) {
	defer func() { // after a panic too: those waiting then read for themselves
		b.Lock()
		if b.loads[a.id] == load {
			delete(b.loads, a.id)
		}
		b.Unlock()
		close(load.done)
	}()
	for {
		at := time.Now()
		v, ok := a.read()
		b.Lock()
		// a call being written may be in it or not too: kept, the sum would
		// have the call added once more when Append is done with it
		load.dirty = load.dirty || b.writes[a.id] > 0
		if ok && load.dirty && load.reads < spendTries {
			load.reads++
			load.dirty = false
			b.Unlock()
			continue
		}
		load.v, load.ok = v, ok
		// the book may be another log's by now
		if ok && !load.dirty && b.loads[a.id] == load {
			a.keep(v, at)
		}
		b.Unlock()
		return v, ok
	}
}

// writing tells b that Append is about to write a call of id.
func (b *spendBook) writing(id string) {
	b.Lock()
	defer b.Unlock()
	if b.writes == nil {
		b.writes = map[string]int{}
	}
	b.writes[id]++
}

// wrote tells b that Append is done with a call of id, and the read of it
// under way that it may have missed the call. Called with b held.
func (b *spendBook) wrote(id string) {
	if n := b.writes[id]; n > 1 {
		b.writes[id] = n - 1
	} else {
		delete(b.writes, id)
	}
	if load := b.loads[id]; load != nil {
		load.dirty = true
	}
}

// visitLog is VisitFrom; a var for a test to count the reads and hold them
var visitLog = VisitFrom

// SpendReadsForTest has then run each time a read of the log for a sum has
// the log's calls, before anyone is answered with them: a gateway's test
// has a call written, or requests sent, right there.
func SpendReadsForTest(then func()) (restore func()) {
	visit := visitLog
	visitLog = func(since time.Time, cur Cursor, reset func(), settled, tail func(Record)) Cursor {
		next := visit(since, cur, reset, settled, tail)
		then()
		return next
	}
	return func() { visitLog = visit }
}

// tally is a read of the log's calls from start on into a T, which add adds
// a call to and clone copies. Called again it goes on from the full blocks
// it has counted: the last block, of 512 calls at most, and what was
// written since are all it reads, so that a key in use has an answer soon,
// not a month of calls read again for each one written meanwhile.
func tally[T any](start time.Time, add func(*T, Record), clone func(T) T) func() T {
	var cur Cursor
	var full T
	return func() T {
		var all T
		tail := false
		cur = visitLog(start, cur,
			func() { full = *new(T) },
			func(r Record) { add(&full, r) },
			func(r Record) {
				if !tail {
					all, tail = clone(full), true
				}
				add(&all, r)
			})
		if !tail {
			return clone(full)
		}
		return all
	}
}

// asIs is tally's clone for a T with nothing shared between its copies.
func asIs[T any](v T) T { return v }

// dropStale lets go the sums of id read spendFresh ago or longer, which are
// read again if asked at all: those of a start nothing counts from now (a
// day gone by, a cap since changed). Others stay beside the one read now:
// a key's cap, its typed balance and each grant that expires count from
// starts of their own, and one evicting the others had each of them read
// the log on every request.
func dropStale[V any](sums map[spendSlot]V, id string, at func(V) time.Time) {
	for s, v := range sums {
		if s.key == id && time.Since(at(v)) >= spendFresh {
			delete(sums, s)
		}
	}
}
