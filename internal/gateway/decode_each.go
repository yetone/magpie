package gateway

import (
	"encoding/json"
	"reflect"
	"sync"
)

// elemList is where a list's elements lie, for a reader that goes over
// them and keeps no list. A conversation of two thousand messages is read
// several times on its way, and each reader grew a list of its own to the
// size: half as much again as the list it ended with, dropped as soon as
// the last message was read.
type elemList struct{ els [][]byte }

var elemLists = sync.Pool{New: func() any { return new(elemList) }}

// elemListMost is the most elements an elemList put back may have room for:
// 1.5 MB of them. The pool lets go of what isn't used between two
// collections.
const elemListMost = 64 << 10

// listElements is the elements of raw, a valid JSON array, each a capped
// slice of raw. The caller says done when it has read them.
func listElements(raw []byte) *elemList {
	l := elemLists.Get().(*elemList)
	eachElement(raw, func(el []byte) bool {
		l.els = append(l.els, el)
		return true
	})
	return l
}

// done gives the list back, holding on to nothing of what it listed.
func (l *elemList) done() {
	if cap(l.els) > elemListMost {
		return
	}
	clear(l.els)
	l.els = l.els[:0]
	elemLists.Put(l)
}

// eachDecoded decodes els one after another into the same T, as decoding
// the array they are of into a []T would each, and calls f with it, until f
// returns false. f keeps no pointer to the T, nor to an array in it that
// reuse empties for the next: it is what the reader of a whole []T had, less
// the array, which for a long conversation's messages was a third of the
// size of the conversation itself. The error is encoding/json's.
func eachDecoded[T any](els [][]byte, share jsonShare, reuse func(*T), f func(*T) bool) error {
	m := new(T)
	v := reflect.ValueOf(m).Elem()
	for _, el := range els {
		reuse(m)
		if fillJSON(el, v, share) != nil {
			v.SetZero()
			if err := json.Unmarshal(el, m); err != nil {
				return err
			}
		}
		if !f(m) {
			return nil
		}
	}
	return nil
}

// emptied is s with its elements cleared and its room kept, for the next
// value decoded where it is (fillJSONIn).
func emptied[T any](s []T) []T {
	clear(s)
	return s[:0]
}

// partSlab gives a request's messages the arrays of their parts: each
// message's its own, capped, so an append to one can't write over the next.
// A Part is ~390 bytes, and an array for each message was an allocation, a
// large one, for every turn of the conversation.
type partSlab struct {
	free []Part
	left int // the messages not read yet, the one being read among them
}

// slabParts is the most parts a partSlab allocates at once (~25 KB): what
// it may leave unused.
const slabParts = 64

// take is room for n parts, empty.
func (s *partSlab) take(n int) []Part {
	if n > cap(s.free)-len(s.free) {
		most := min(slabParts, max(s.left, 1))
		if n > most {
			return make([]Part, 0, n)
		}
		s.free = make([]Part, 0, most)
	}
	at := len(s.free)
	s.free = s.free[:at+n]
	return s.free[at : at : at+n]
}

// of is parts in an array of the slab's, nil for none.
func (s *partSlab) of(parts ...Part) []Part {
	if len(parts) == 0 {
		return nil
	}
	return append(s.take(len(parts)), parts...)
}
