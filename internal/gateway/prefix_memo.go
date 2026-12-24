package gateway

import (
	"hash/maphash"
	"slices"
	"sync"
)

// An agent sends its whole conversation with every request, a thousand
// messages the gateway read a moment ago and one or two new ones, and each
// reader went over all of them again. What a reader made of the first part
// of a conversation is the same while those bytes are: a prefixMemo keeps
// it, by them, and the reader goes on from there.
//
// The last few messages are left out of what is kept, as they aren't the
// same the next time: Claude Code moves its cache_control marks along with
// the end of the conversation.

const (
	// prefixMin is how long a conversation is before it is remembered: a
	// shorter one is read in no time.
	prefixMin = 32 << 10
	// prefixRest is how many of the last messages are read every time.
	prefixRest = 6
	// prefixMore is how many messages, and prefixStep how many bytes of
	// them, there are to add to what is kept before it is made anew.
	prefixMore = 6
	prefixStep = 32 << 10
	// prefixMost is how many are kept: two of a conversation (keep).
	prefixMost = 32
	// prefixEdge is how many of its last bytes tell one that isn't this
	// conversation's before it is hashed whole.
	prefixEdge = 64
)

var prefixSeed = maphash.MakeSeed()

// prefixMemo is what a reader made of the first part of each conversation
// asked about lately. What it holds is shared by all who go on from it, and
// never written again.
type prefixMemo[T any] struct {
	mu   sync.Mutex
	kept []prefixRead[T] // the one used last is the last
}

// prefixRead is what was read of the first n bytes of a list.
type prefixRead[T any] struct {
	prefixKey
	from prefixKey // the one it went on from
	read T
}

// prefixKey is the first n bytes of a list, up to the end of an element,
// and what they were read under (of).
type prefixKey struct {
	of        uint64
	n         int
	edge, sum uint64
}

func prefixKeyOf(of uint64, list []byte) prefixKey {
	return prefixKey{of: of, n: len(list), edge: prefixEdgeOf(list), sum: maphash.Bytes(prefixSeed, list)}
}

func prefixEdgeOf(list []byte) uint64 {
	return maphash.Bytes(prefixSeed, list[max(0, len(list)-prefixEdge):])
}

// find is the longest part of list, a JSON array, that is known, and what
// was made of it; the key's n is 0 when none is.
func (m *prefixMemo[T]) find(of uint64, list []byte) (key prefixKey, read T) {
	m.mu.Lock()
	var like []prefixRead[T]
	for _, e := range m.kept {
		if e.of == of && e.n < len(list) && e.edge == prefixEdgeOf(list[:e.n]) {
			like = append(like, e)
		}
	}
	m.mu.Unlock()
	slices.SortFunc(like, func(a, b prefixRead[T]) int { return b.n - a.n })
	for _, e := range like {
		if maphash.Bytes(prefixSeed, list[:e.n]) != e.sum {
			continue
		}
		m.mu.Lock()
		if i := m.at(e.prefixKey); i >= 0 {
			m.kept = append(slices.Delete(m.kept, i, i+1), e)
		}
		m.mu.Unlock()
		return e.prefixKey, e.read
	}
	return key, read
}

// at is where key is kept, or -1; m is locked.
func (m *prefixMemo[T]) at(key prefixKey) int {
	return slices.IndexFunc(m.kept, func(e prefixRead[T]) bool { return e.prefixKey == key })
}

// keep remembers what was made of key's bytes, having gone on from from.
// That one is kept beside it, for a conversation that branches off there
// or whose end was changed further back than prefixRest, and the one
// before that is let go.
func (m *prefixMemo[T]) keep(key, from prefixKey, read T) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at(key) >= 0 {
		return
	}
	if i := m.at(from); i >= 0 {
		if j := m.at(m.kept[i].from); j >= 0 {
			m.kept = slices.Delete(m.kept, j, j+1)
		}
	}
	if len(m.kept) >= prefixMost {
		m.kept = slices.Delete(m.kept, 0, 1)
	}
	m.kept = append(m.kept, prefixRead[T]{key, from, read})
}

// forget lets go of all of it.
func (m *prefixMemo[T]) forget() {
	m.mu.Lock()
	m.kept = nil
	m.mu.Unlock()
}

// elementsAfter is list's elements after its first n bytes, which end with
// one of them; all of them for 0. The caller says done when it has read
// them.
func elementsAfter(list []byte, n int) *elemList {
	l := elemLists.Get().(*elemList)
	i := n
	if n == 0 {
		if i = skipJSONSpace(list, 1); list[i] == ']' {
			return l
		}
	} else if i = skipJSONSpace(list, i); list[i] != ',' {
		return l
	} else {
		i = skipJSONSpace(list, i+1)
	}
	for {
		s := i
		i = skipJSONValue(list, i)
		l.els = append(l.els, list[s:i:i])
		if i = skipJSONSpace(list, i); list[i] != ',' {
			return l
		}
		i = skipJSONSpace(list, i+1)
	}
}

// prefixSettled is how many of els, list's elements after its first n
// bytes, to add to what is kept of it, and how many bytes of list that
// comes to; 0 when what is kept will do.
func prefixSettled(list []byte, n int, els [][]byte) (count, end int) {
	count = len(els) - prefixRest
	if count <= 0 {
		return 0, 0
	}
	at, ok := offsetIn(list, els[count-1])
	if end = at + len(els[count-1]); !ok || !prefixWorth(list, n, count, end) {
		return 0, 0
	}
	return count, end
}

// prefixWorth says whether to keep list's first part up to end, the end of
// the count-th element after its first n bytes, which are kept already.
func prefixWorth(list []byte, n, count, end int) bool {
	// what ends without a bracket may go on in another list: 1, then 12
	return list[end-1] == '}' && (count >= prefixMore || end-n >= prefixStep)
}
