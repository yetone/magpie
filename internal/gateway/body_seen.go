package gateway

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"strings"
	"sync"
	"unsafe"
)

// bodySeen is what the searches of one held body (holdBody) have found of
// it. A request's steps ask its body some forty times whether it holds a
// word at all, nearly always one it doesn't, and each answer took a pass
// over the whole conversation: ~23% of the gateway's CPU for 1.3 MB
// Claude Code and Codex requests. The body isn't written while it is held,
// so what one search found is every later one's answer too, and most need
// no search: wordSet knows them from a single pass.
type bodySeen struct {
	sync.Mutex
	// at is where the body first holds a needle, or -1
	at map[string]int
	// escape is mayEscapeASCII's answer: 0 not asked yet, 1 yes, -1 no
	escape int8

	quoted sync.Once
	words  *wordSet
	// base is where the body is, for a part of it to be placed in it
	base uintptr
	// past is what is known of the first part of its conversation, which
	// starts at list in the body; nil when nothing is
	past *bodyPast
	list int
}

// seenMost bounds the needles kept of one body: those of the steps are
// fixed words, but one made from a request's own ids is new each time.
const seenMost = 256

// seenOf is what is known of b, a held body (whole) or a big part of one,
// as its messages are; nil when it is neither.
func seenOf(b []byte) (s *bodySeen, whole bool) {
	if len(b) < validMemoMin {
		return nil, false
	}
	l := heldBodies.list.Load()
	if l == nil {
		return nil, false
	}
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	for _, h := range *l {
		at := uintptr(unsafe.Pointer(unsafe.SliceData(h)))
		if p < at || p+uintptr(len(b)) > at+uintptr(len(h)) {
			continue
		}
		heldBodies.Lock()
		s = heldBodies.seen[unsafe.SliceData(h)]
		heldBodies.Unlock()
		if s == nil {
			return nil, false // let go meanwhile
		}
		s.quoted.Do(func() {
			s.base = at
			if s.words == nil { // a changed body's come with it (seenAfter)
				s.read(h)
			}
		})
		return s, len(h) == len(b)
	}
	return nil, false
}

// read makes the words of h, the body s is of, from those of what is known
// of its conversation (bodyPast) and what comes before and after that.
func (s *bodySeen) read(h []byte) {
	s.words = new(wordSet)
	e, _ := heldLongOf(h)
	if e.past == nil {
		s.words.add(h, 0, len(h))
		return
	}
	s.past, s.list = e.past, e.list
	*s.words = s.past.words
	head := len(h)
	if q := bytes.IndexByte(h[s.list:], '"'); q >= 0 {
		head = s.list + q + 1
	}
	s.words.add(h, 0, head)
	s.words.add(h, quoteBefore(h, s.list+s.past.n), len(h))
}

// startOf is where b is.
func startOf(b []byte) uintptr { return uintptr(unsafe.Pointer(unsafe.SliceData(b))) }

// index is bodyIndex(b, sep) in what s is known of, or a part of it.
func (s *bodySeen) index(b []byte, sep string, whole bool) int {
	if s.words.lack(sep) {
		return -1
	}
	s.Lock()
	at, ok := s.at[sep]
	s.Unlock()
	if ok && (whole || at < 0) {
		return at
	}
	at = s.search(b, sep)
	if whole {
		s.Lock()
		defer s.Unlock()
		if len(s.at) < seenMost {
			if s.at == nil {
				s.at = map[string]int{}
			}
			// sep may be a view of the caller's bytes (bytesStr)
			s.at[strings.Clone(sep)] = at
		}
	}
	return at
}

// wordSet is which quoted words a body may hold: a set by hash, which
// says "no" only when it is sure, made in one pass over the body's quotes.
//
// A needle with a word in quotes, "tool_choice", is in the body only where
// two of its quotes have no other between them and that word is what lies
// there. That holds for any bytes, valid JSON or not, and for quotes
// inside strings too, so it needs nothing of JSON. What follows a quote is
// kept as well, by its first 8 bytes, for a needle whose last quote is
// open ("advisor_).
type wordSet struct {
	has [1 << (wordBits - 6)]uint64
	// oddBase64: mayHoldOddBase64 may be true of the body
	oddBase64 bool
	// picture: a string leanImages would take out may be in it
	picture bool
}

const (
	wordBits = 17 // 16 KB: ~1,600 bits of it are set for a 1.3 MB body
	wordMost = 64 // the longest word kept
)

// wordAt is the hash of n bytes, of which first holds the first 8 (or
// all, the rest 0) and last the last 8 (0 when there are fewer). Two long
// words that differ only between those read as one: a search then.
func wordAt(first, last uint64, n int) uint64 {
	return (first ^ bits.RotateLeft64(last, 29) ^ uint64(n)<<56) * 0x9E3779B97F4A7C15 >> (64 - wordBits)
}

// openAt is the hash of the 8 bytes after a quote.
func openAt(first uint64) uint64 {
	return first * 0xD6E8FEB86659FD93 >> (64 - wordBits)
}

func (w *wordSet) set(h uint64)        { w.has[h>>6] |= 1 << (h & 63) }
func (w *wordSet) holds(h uint64) bool { return w.has[h>>6]&(1<<(h&63)) != 0 }

// le8 is the first 8 bytes of s, 0 for those it doesn't have.
func le8(s []byte) uint64 {
	if len(s) >= 8 {
		return binary.LittleEndian.Uint64(s)
	}
	var x uint64
	for i, c := range s {
		x |= uint64(c) << (8 * i)
	}
	return x
}

// wordHash is wordAt of the word s.
func wordHash(s []byte) uint64 {
	if len(s) < 8 {
		return wordAt(le8(s), 0, len(s))
	}
	return wordAt(le8(s), le8(s[len(s)-8:]), len(s))
}

// add adds what b holds at its quotes in b[from:to]. from is 0 or a
// quote's place.
func (w *wordSet) add(b []byte, from, to int) {
	last := -1 // the quote before, or -1
	for i := from; i < to; {
		q := bytes.IndexByte(b[i:to], '"')
		if q < 0 {
			return
		}
		q += i
		n := q - i // since the quote before, or from
		if last >= 0 && n <= wordMost {
			// as wordHash, from bytes read past the word's end
			if n < 8 && i+8 <= len(b) {
				w.set(wordAt(binary.LittleEndian.Uint64(b[i:])&(1<<(8*n)-1), 0, n))
			} else {
				w.set(wordHash(b[i:q]))
			}
		}
		if n >= 64 {
			w.long(b[i:q])
		}
		if q+9 <= len(b) {
			w.set(openAt(binary.LittleEndian.Uint64(b[q+1:])))
		}
		last, i = q, q+1
	}
}

// long looks in s, 64 bytes or more with a quote after it and none in it,
// for what mayHoldOddBase64 and leanImages look for.
func (w *wordSet) long(s []byte) {
	w.oddBase64 = w.oddBase64 || endsOddBase64(s)
	w.picture = w.picture || len(s) >= leanMin && picturedLead(s)
}

// lack says sep is nowhere in the body.
func (w *wordSet) lack(sep string) bool {
	i := strings.IndexByte(sep, '"')
	if i < 0 {
		return false
	}
	s := unsafe.Slice(unsafe.StringData(sep), len(sep))
	for {
		s = s[i+1:]
		if i = bytes.IndexByte(s, '"'); i < 0 {
			return len(s) >= 8 && !w.holds(openAt(le8(s)))
		}
		if i <= wordMost && !w.holds(wordHash(s[:i])) {
			return true
		}
	}
}

// bodyEdit is one place a body was changed: old bytes at at became now.
type bodyEdit struct{ at, old, now int }

// seenAfter is what is known of out, body with edits made to it, in the
// order they come: what was known of body, but for what the changed places
// may have added or taken away. A request's model is rewritten in a copy
// of the whole body, which was then searched for every word again.
func seenAfter(body, out []byte, edits ...bodyEdit) *bodySeen {
	s, whole := seenOf(body)
	if s == nil || !whole {
		return nil
	}
	words := *s.words
	n := &bodySeen{words: &words, at: map[string]int{}, past: s.past, list: s.list}
	// changed is the part of out each edit wrote, with room bytes around
	changed := func(room int, f func(part []byte)) {
		moved := 0
		for _, e := range edits {
			at := e.at + moved
			f(out[max(0, at-room):min(len(out), at+e.now+room)])
			moved += e.now - e.old
		}
	}
	moved := 0
	for _, e := range edits {
		at := e.at + moved
		moved += e.now - e.old
		if n.past != nil && e.at < s.list+n.past.n { // not after what is known
			if n.list += e.now - e.old; e.at+e.old > s.list {
				n.past = nil
			}
		}
		// from the last quote the edit is out of reach of to the first
		// after it
		from := quoteBefore(out, at)
		to := at + e.now
		if q := bytes.IndexByte(out[to:], '"'); q >= 0 {
			to += q + 1
		}
		words.add(out, from, to)
	}
	s.Lock()
	defer s.Unlock()
	if s.escape < 0 {
		n.escape = -1
		changed(len(asciiEscapeLead)+2, func(part []byte) {
			if escapesASCII(part) {
				n.escape = 0 // or a cut one: the body is asked again
			}
		})
	}
	for sep, at := range s.at {
		same := true
		changed(len(sep)-1, func(part []byte) { same = same && bodyIndex(part, sep) < 0 })
		if at >= 0 {
			moved := 0
			for _, e := range edits {
				if at+len(sep) <= e.at {
					break
				}
				same = same && at >= e.at+e.old
				moved += e.now - e.old
			}
			at += moved
		}
		if same {
			n.at[sep] = at
		}
	}
	return n
}

// wordCursor finds a needle in parts of a body asked about in the order
// they start, a message, its content, each block of it: the body is
// searched once for them all, where each part was searched on its own.
type wordCursor struct {
	b  []byte
	n  needle
	at int // the first place from the last part's start on; len(b) for none
}

func cursorIn(b []byte, sep string) wordCursor {
	c := wordCursor{b: b, n: needleIn(b, sep), at: -1}
	if s, whole := seenOf(b); s != nil { // the first may be known
		if c.at = s.index(b, sep, whole); c.at < 0 {
			c.at = len(b)
		}
	}
	return c
}

// in says whether b[from:to] holds the needle.
func (c *wordCursor) in(from, to int) bool {
	if c.at < from {
		if c.at = c.n.index(c.b[from:]); c.at < 0 {
			c.at = len(c.b)
		} else {
			c.at += from
		}
	}
	return c.at+len(c.n.sep) <= to
}

// startIn is where part, a slice of b, starts in it.
func startIn(b, part []byte) int {
	return int(uintptr(unsafe.Pointer(unsafe.SliceData(part))) - uintptr(unsafe.Pointer(unsafe.SliceData(b))))
}

// valuesLeft is vals without those the body can't hold; the result is in
// room when it fits.
func (w *wordSet) valuesLeft(vals []string, room []string) []string {
	left := room[:0]
	for _, v := range vals {
		if !w.lack(v) {
			left = append(left, v)
		}
	}
	return left
}
