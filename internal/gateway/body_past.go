package gateway

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
)

// bodyPast is what is known of the first part of a conversation, in
// whatever body it is held. A turn of an agent adds a message or two to a
// conversation of a thousand, and yet each request's body was checked to be
// JSON from its first byte to its last, read once more for its words, and
// searched whole for each of ~20 needles its words don't answer: 2 of the
// ~20 ms of CPU a 1.3 MB request costs. All of it is the same for the same
// bytes, so a request reads what comes before the conversation and what was
// added to it, and the rest is known.
//
// What is said of the first part is said of its bytes alone, from the
// list's opening bracket to the end of one of its elements.
type bodyPast struct {
	n       int     // how many bytes that is
	words   wordSet // of the words that lie in them
	escapes bool    // escapesASCII of them
	ends    []int32 // where its elements end (talkEnds), nil for too many

	mu sync.Mutex
	// at is where in them a needle or a member (bodyHasValue) is first, or
	// -1, for those asked about
	at map[string]int
	// was is at of the part this one went on from, its first wasN bytes
	was  map[string]int
	wasN int

	// known is what the steps that go over the conversation know of it
	known talkKnown
}

// pastName is the longest name kept of what was looked for. Those of the
// steps are a few dozen bytes; one made from a request's own words is of any
// length, and what is kept stays after its request has ended.
const pastName = 256

// bodyPasts is what is known of each conversation's first part. A gateway
// at rest keeps none of it (releaseIfResting).
var bodyPasts prefixMemo[*bodyPast]

// talkKey says whether a body's member of this name, as written, is its
// conversation.
func talkKey(name []byte) bool {
	switch string(name) {
	case `"messages"`, `"input"`, `"contents"`:
		return true
	}
	return false
}

// checkTop is jsonCheck of data and, of an object, where its members are
// (memberSpan), in one pass. Its conversation starts at data[list] when
// past, what is known of it, isn't nil; that much of it isn't read again.
func checkTop(data []byte) (valid bool, members []memberSpan, talk talkRead) {
	at := skipJSONSpace(data, 0)
	if at == len(data) || data[at] != '{' {
		return jsonCheck(data), nil, talk
	}
	members = []memberSpan{}
	i := skipJSONSpace(data, at+1)
	for more := i == len(data) || data[i] != '}'; more; {
		if i == len(data) || data[i] != '"' {
			return false, nil, talkRead{}
		}
		k, ok := i, false
		if i, ok = validJSONString(data, i); !ok {
			return false, nil, talkRead{}
		}
		k1 := i
		if i = skipJSONSpace(data, i); i == len(data) || data[i] != ':' {
			return false, nil, talkRead{}
		}
		v := skipJSONSpace(data, i+1)
		if len(data)-v >= prefixMin && data[v] == '[' && talkKey(data[k:k1]) {
			i, talk, ok = checkTalk(data, v)
		} else {
			i, ok = validJSONValue(data, v, 1)
		}
		if !ok {
			return false, nil, talkRead{}
		}
		members = append(members, memberSpan{k - at, k1 - at, v - at, i - at})
		if i = skipJSONSpace(data, i); i == len(data) {
			return false, nil, talkRead{}
		}
		switch data[i] {
		case ',':
			i = skipJSONSpace(data, i+1)
		case '}':
			more = false
		default:
			return false, nil, talkRead{}
		}
	}
	if skipJSONSpace(data, i+1) != len(data) {
		return false, nil, talkRead{}
	}
	return true, members, talk
}

// checkTalk is validJSONValue of a body's conversation, the list at
// data[v], and what is known of its first part, which is added to when
// enough has come since.
func checkTalk(data []byte, v int) (end int, talk talkRead, ok bool) {
	list := data[v:]
	was, past := bodyPasts.find(0, list)
	talk = talkRead{list: v, past: past, indexed: len(list) <= math.MaxInt32 && (past == nil || past.ends != nil)}
	i := was.n // the end of an element, but for 0
	value := i == 0
	if value {
		if i = skipJSONSpace(list, 1); i < len(list) && list[i] == ']' {
			talk.end = v + i + 1
			return talk.end, talk, true
		}
	}
	// where the last elements read here end, and how many were read
	var ends [prefixRest + 1]int
	n := 0
	for {
		if value {
			if i, ok = validJSONValue(list, i, 2); !ok {
				return 0, talkRead{}, false
			}
			if talk.indexed = talk.indexed && n < endsMost; talk.indexed {
				talk.ends = append(talk.ends, int32(i))
			}
			ends[n%len(ends)] = i
			n++
		}
		if i = skipJSONSpace(list, i); i == len(list) || list[i] != ',' && list[i] != ']' {
			return 0, talkRead{}, false
		}
		if list[i] == ']' {
			break
		}
		i, value = skipJSONSpace(list, i+1), true
	}
	if count := n - prefixRest; count > 0 && prefixWorth(list, was.n, count, ends[n%len(ends)]) {
		first := list[:ends[n%len(ends)]]
		var known []int32
		if talk.indexed {
			known, talk.ends = talk.ends[:count], talk.ends[count:]
		}
		talk.past = past.with(first, known)
		talk.indexed = talk.past.ends != nil
		bodyPasts.keep(prefixKeyOf(0, first), was, talk.past)
	}
	talk.end = v + i + 1
	return talk.end, talk, true
}

// with is what is known of first, which goes on from the part p is of, or
// is all new when p is nil.
func (p *bodyPast) with(first []byte, ends []int32) *bodyPast {
	next := &bodyPast{n: len(first)}
	if p != nil {
		next.words, next.escapes, next.wasN = p.words, p.escapes, p.n
		p.mu.Lock()
		next.was = maps.Clone(p.at)
		p.mu.Unlock()
		next.known.from(&p.known)
	}
	if len(ends) > 0 && (p == nil || p.ends != nil) {
		var were []int32
		if p != nil {
			were = p.ends
		}
		if len(were)+len(ends) <= endsMost {
			next.ends = slices.Concat(were, ends)
		}
	}
	next.words.add(first, quoteBefore(first, next.wasN), len(first))
	next.escapes = next.escapes || escapesASCII(first[next.wasN:])
	return next
}

// quoteBefore is where wordSet.add starts to add what b holds from b[at]
// on: the last quote before it, or 0. One before that has this one after
// it, and what lies between the two was added with it.
func quoteBefore(b []byte, at int) int {
	return max(0, bytes.LastIndexByte(b[:at], '"'))
}

// first is where what is named so is first in p's bytes, or -1; find
// looks for it from one of them on, room more than lie before it that it
// may start at.
func (p *bodyPast) first(name string, room int, find func(from int) int) int {
	p.mu.Lock()
	at, ok := p.at[name]
	was, before := p.was[name]
	p.mu.Unlock()
	switch {
	case ok:
		return at
	case !before:
		at = find(0)
	case was >= 0:
		at = was
	default:
		at = find(max(0, p.wasN-room))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.at) < seenMost && len(name) <= pastName {
		if p.at == nil {
			p.at = map[string]int{}
		}
		p.at[strings.Clone(name)] = at // it may be a view of the caller's bytes
	}
	return at
}

// index is where p's bytes, first, hold the needle, or -1.
func (p *bodyPast) index(first []byte, n needle) int {
	if p.words.lack(n.sep) {
		return -1
	}
	return p.first(n.sep, len(n.sep)-1, func(from int) int {
		if at := n.index(first[from:]); at >= 0 {
			return from + at
		}
		return -1
	})
}

// hasValue is bodyHasValue of p's bytes, first. They end with a brace, so
// no member is cut there.
func (p *bodyPast) hasValue(first []byte, key string, vals []string) bool {
	if p.words.lack(key) {
		return false
	}
	var room [96]byte
	name := append(room[:0], key...)
	for _, v := range vals {
		name = append(append(name, 0), v...) // no needle holds a 0
	}
	return p.first(bytesStr(name), len(key)-1, func(from int) int {
		return valueIn(first, from, len(first), key, vals)
	}) >= 0
}

// pastIn is where in b, the body s is of or a part of it, its conversation
// starts, and what is known of the first part of that; nil when b doesn't
// hold all of it.
func (s *bodySeen) pastIn(b []byte) (at int, past *bodyPast) {
	if s.past == nil {
		return 0, nil
	}
	if at = s.list - int(startOf(b)-s.base); at < 0 || at+s.past.n > len(b) {
		return 0, nil
	}
	return at, s.past
}

// search is bodyIndex(b, sep), looked for in what isn't known of b.
func (s *bodySeen) search(b []byte, sep string) int {
	n := needleIn(b, sep)
	l, past := s.pastIn(b)
	if past == nil {
		return n.index(b)
	}
	end, over := l+past.n, len(sep)-1 // a needle may lie over either
	head, rest := n, n
	if at := head.index(b[:min(len(b), l+over)]); at >= 0 {
		return at
	}
	if at := past.index(b[l:end], n); at >= 0 {
		return l + at
	}
	from := max(0, end-over)
	if at := rest.index(b[from:]); at >= 0 {
		return from + at
	}
	return -1
}

// escapes is escapesASCII(b), looked for in what isn't known of b. No
// escape lies over an end of the conversation's first part, which are a
// list's bracket and an element's.
func (s *bodySeen) escapes(b []byte) bool {
	at, past := s.pastIn(b)
	if past == nil {
		return escapesASCII(b)
	}
	return past.escapes || escapesASCII(b[:at]) || escapesASCII(b[at+past.n:])
}
