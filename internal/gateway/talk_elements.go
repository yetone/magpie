package gateway

import "unsafe"

// A dozen readers of a request go over its conversation element by element:
// the loop guard for the last ones, the tool block checks, the parse. Each
// found where an element ends by reading every byte of it, a megabyte a
// reader. The check of a held body finds the same places (checkTalk), so they
// are kept from it: those of the conversation's first part with what else is
// known of that part, the rest with the body.

// endsMost bounds the elements of a conversation whose ends are kept: one of
// more is gone over as before.
const endsMost = 1 << 14

// talkEnds is where the elements of a held body's conversation end, from its
// '[': those of the part known before it, then the rest.
type talkEnds struct{ first, rest []int32 }

// talkRead is what was read of a body's conversation with its check.
type talkRead struct {
	// list and end are where it starts and ends in the body
	list, end int
	// past is what is known of its first part; nil when nothing is
	past *bodyPast
	// ends is where the elements after that part end, from its '[', when
	// indexed
	ends    []int32
	indexed bool
}

// talkEndsOf is where the elements of arr end, when arr is the whole
// conversation of a held body that has been checked.
func talkEndsOf(arr []byte) (ends talkEnds, ok bool) {
	t, ok := talkOf(arr)
	if ok {
		ends = t.all()
	}
	return ends, ok
}

// talkOf is what was read of arr with that check.
func talkOf(arr []byte) (t talkRead, ok bool) {
	if len(arr) < prefixMin {
		return t, false
	}
	l := heldBodies.list.Load()
	if l == nil {
		return t, false
	}
	p := startOf(arr)
	for _, h := range *l {
		at := startOf(h)
		if p < at || p+uintptr(len(arr)) > at+uintptr(len(h)) {
			continue
		}
		heldBodies.Lock()
		e := heldBodies.long[unsafe.SliceData(h)]
		heldBodies.Unlock()
		if !e.indexed || e.n != len(h) || int(p-at) != e.list || len(arr) != e.end-e.list {
			return t, false
		}
		return e.talkRead, true
	}
	return t, false
}

// all is where every element ends.
func (t talkRead) all() talkEnds {
	ends := talkEnds{rest: t.ends}
	if t.past != nil {
		ends.first = t.past.ends
	}
	return ends
}

// after is what was read of the conversation of a body, of the body edits
// were made to: the same but for its place when none is in it, and nothing
// otherwise.
func (t talkRead) after(edits ...bodyEdit) talkRead {
	if !t.indexed {
		return talkRead{}
	}
	list := t.list
	for _, e := range edits {
		switch {
		case e.at+e.old <= t.list:
			list += e.now - e.old
		case e.at < t.end:
			return talkRead{}
		}
	}
	t.list, t.end = list, list+t.end-t.list
	return t
}

// longAfter is what is known of out, body with edits made to it, in the order
// they come. members are out's.
func longAfter(body, out []byte, members []memberSpan, edits ...bodyEdit) *heldLong {
	heldBodies.Lock()
	was := heldBodies.long[unsafe.SliceData(body)]
	heldBodies.Unlock()
	e := &heldLong{n: len(out), valid: true, members: members, seen: seenAfter(body, out, edits...)}
	if was.n == len(body) {
		e.talkRead = was.after(edits...)
	}
	return e
}

func (e talkEnds) len() int { return len(e.first) + len(e.rest) }

func (e talkEnds) at(i int) int {
	if i < len(e.first) {
		return int(e.first[i])
	}
	return int(e.rest[i-len(e.first)])
}

// each calls f with the elements of arr from the from'th on, until it
// returns false.
func (e talkEnds) each(arr []byte, from int, f func(el []byte) bool) {
	i := 1
	if from > 0 && from < e.len() {
		i = skipJSONSpace(arr, e.at(from-1)) + 1 // over the comma
	}
	for n := e.len(); from < n; from++ {
		s, end := skipJSONSpace(arr, i), e.at(from)
		if !f(arr[s:end:end]) {
			return
		}
		if from+1 < n {
			i = skipJSONSpace(arr, end) + 1
		}
	}
}
