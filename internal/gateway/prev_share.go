package gateway

import (
	"bytes"
	"container/list"
	"encoding/json"
	"hash/maphash"
	"math/bits"
	"time"
)

// markSeed is this process's own: a mark never leaves it.
var markSeed = maphash.MakeSeed()

// firstMark is the mark of a conversation of scope with nothing in it yet.
func firstMark(scope string) uint64 { return maphash.String(markSeed, scope) }

// nextMark is the mark of a conversation once items follow what at marks:
// one number for its scope and every byte of its items in their order. Two
// conversations of one mark are held against each other before anything of
// one is taken for the other's (kept).
func nextMark(at uint64, items []json.RawMessage) uint64 {
	for _, it := range items {
		hi, lo := bits.Mul64(at^0x9e3779b97f4a7c15, maphash.Bytes(markSeed, it)^0xd6e8feb86659fd93)
		at = hi ^ lo
	}
	return at
}

// index has t found by where its input ends, not by where its reply does:
// a client may send the reply back in its own words, and one that sends it
// as it was is held against all of t (kept). Two turns of one mark were
// asked the same: the newer is found, being the last of them to go.
func (s *prevStore) index(t *prevTurn) {
	if t.asked != 0 {
		s.marks[t.asked] = t
	}
}

// unindex is index undone, for a turn that goes.
func (s *prevStore) unindex(t *prevTurn) {
	if s.marks[t.asked] == t {
		delete(s.marks, t.asked)
	}
}

// prevShareLook is how many of the newest kept turns of a scope a new
// conversation is held against for a beginning to share.
const prevShareLook = 4

// marksOf are the marks of the conversation fresh is, up to and with each of
// its items.
func marksOf(scope string, fresh []json.RawMessage) []uint64 {
	marks := make([]uint64, len(fresh))
	at := firstMark(scope)
	for i := range fresh {
		at = nextMark(at, fresh[i:i+1])
		marks[i] = at
	}
	return marks
}

// nearest are the kept turns of scope a conversation may share its beginning
// with: first the one that goes furthest into it, whichever other
// conversations went on since, then the newest few, which may hold more of
// one whose end was written again, or the same instructions as a new one.
func (s *prevStore) nearest(scope string, marks []uint64) []*prevTurn {
	near := make([]*prevTurn, 0, prevShareLook+1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(marks) - 1; i >= 0; i-- {
		if t := s.marks[marks[i]]; t != nil && t.key.scope == scope {
			near = append(near, t)
			break
		}
	}
	for e, newest, seen := s.order.Front(), 0, 0; e != nil && newest < prevShareLook && seen < 64; e, seen = e.Next(), seen+1 {
		if t := e.Value.(*prevTurn); t.key.scope == scope && len(t.items) > 0 {
			near = append(near, t)
			newest++
		}
	}
	return near
}

// kept is the turn fresh is kept as, after prior's items when the
// request named that earlier turn. Otherwise the leading items a kept turn
// of scope holds the same bytes of (nearest) share that turn's, and the
// rest are copied out of the body into one new chunk. A client that sends
// its whole conversation each turn and names no earlier response (one
// not saying store false, as AI SDK clients) had each turn kept as a
// whole copy: a 2 MB conversation filled the 256 MB cap in ~128 turns and
// held it for prevTTL, and copied 2 MB a request to do it. Held against the
// newest four turns only, so did five conversations taking turns.
func (s *prevStore) kept(scope string, prior *prevTurn, fresh []json.RawMessage) *prevTurn {
	t, rest := s.shared(scope, prior, fresh)
	t.add(ownItems(rest))
	return t
}

// shared is the turn fresh is kept as with only what it shares, and the
// rest of fresh, still the body's bytes: what is left to copy.
func (s *prevStore) shared(scope string, prior *prevTurn, fresh []json.RawMessage) (*prevTurn, []json.RawMessage) {
	t := &prevTurn{mark: firstMark(scope)}
	share, n := prior, 0
	var marks []uint64
	if prior != nil {
		n = len(prior.items)
	} else if len(fresh) > 0 {
		// what a kept turn holds is never written, so it is read
		// unlocked; one dropped meanwhile is counted again by put
		marks = marksOf(scope, fresh)
		for _, k := range s.nearest(scope, marks) {
			// it holds more of fresh only with the item after the n found
			if n >= len(fresh) || n >= len(k.items) || !bytes.Equal(k.items[n], fresh[n]) {
				continue
			}
			m := 0
			for m < len(k.items) && m < len(fresh) && bytes.Equal(k.items[m], fresh[m]) {
				m++
			}
			if m > n {
				share, n = k, m
			}
		}
	}
	if n > 0 {
		t.items = share.items[:n:n]
		for j, c := range share.chunks {
			if j > 0 && share.ends[j-1] >= n {
				break
			}
			t.chunks, t.ends = append(t.chunks, c), append(t.ends, min(share.ends[j], n))
		}
		if prior != nil {
			t.mark = prior.mark
		} else {
			t.mark = marks[n-1]
			fresh = fresh[n:]
		}
	}
	return t, fresh
}

// mostOf reports whether items are at least half of a body of n bytes.
func mostOf(items []json.RawMessage, n int) bool {
	for _, it := range items {
		n -= 2 * len(it)
	}
	return n <= 0
}

// sweepLater has the turns that outlive their time dropped though no
// request comes to do it (put): the last of a day's work was held all
// night. s.mu is held.
func (s *prevStore) sweepLater(d time.Duration) {
	if s.due == nil {
		s.due = time.AfterFunc(d, s.sweep)
	}
}

// sweep drops what has outlived its time and comes back for the rest.
func (s *prevStore) sweep() {
	defer contained("dropping the kept responses past their time")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.due = nil
	now, next := s.now(), s.ttl
	var after *list.Element
	for e := s.order.Front(); e != nil; e = after {
		after = e.Next()
		if left := s.ttl - now.Sub(e.Value.(*prevTurn).at); left < 0 {
			s.drop(e)
		} else {
			next = min(next, left)
		}
	}
	if s.order.Len() > 0 {
		s.sweepLater(next + s.ttl/24)
	}
}
