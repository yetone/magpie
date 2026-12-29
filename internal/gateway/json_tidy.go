package gateway

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math/bits"
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

// tidy writes JSON as encoding/json writes the maps that decoding it with
// UseNumber makes: compact, each object's keys in order and once, with the
// last value it gave, each number as it is and each string escaped as
// json.Marshal escapes it, <, > and & too when html. A request with one
// field to set was decoded and encoded whole for it, tens of thousands of
// allocations for a long conversation and ten times its size; here it is
// read once and written straight down. The bytes are the same, so what a
// provider keeps of a conversation's start is still its start.
type tidy struct {
	html    bool
	escaped bool   // text met a character that isn't written as it is
	kept    []byte // members put aside while an object is put in order
	bare    bool   // null members, empty lists, annotations and logprobs are left out, at any depth

	room  int          // how many more bytes may be moved to put objects in order
	later []tidyObject // those that are put in order once all is written
	runs  []tidyRun    // of all of later
}

// tidyMoves is how many times over the bytes of a value may be moved while
// it is written. An object out of order has the largest of its members
// moved, with all that one holds, so a text 9,000 objects deep, each out of
// order, was moved 9,000 times: a request with 32 MB of it kept a core busy
// for 5 s. Past this nothing more is moved, and the objects still out of
// order are put in it in one go at the end. A conversation moves about once.
const tidyMoves = 8

// tidySmall is what is moved even so: few objects fit in each other there,
// and keeping the place of each takes more than it.
const tidySmall = 256

// tidyObject is an object whose members were left as they came: they were
// written from from to end, and are to be runs[run:last].
type tidyObject struct{ from, end, run, last int }

// tidyRun is members written one after another that stay so.
type tidyRun struct{ at, end int }

// tidyMember is a member of an object as it was written: its key, quoted,
// from at to colon, its value to end.
type tidyMember struct{ at, colon, end int }

// key is m's key without its quotes, read when one of the object's is
// escaped.
func (m tidyMember) key(dst []byte, escaped bool) []byte {
	if escaped {
		k, _ := keyName(dst[m.at:m.colon])
		return k
	}
	return dst[m.at+1 : m.colon-1]
}

// whole appends the value that starts at src[i], an object whose own members
// are changed as top says when there is one, and returns where it ends;
// false when it isn't valid JSON.
func (t *tidy) whole(dst, src []byte, i int, top *tidyTop) ([]byte, int, bool) {
	t.room = tidyMoves * (len(src) + 1<<10)
	start, ok := len(dst), false
	if top != nil {
		dst, i, ok = t.object(dst, src, i, 0, top)
	} else {
		dst, i, ok = t.value(dst, src, i, 0)
	}
	if len(t.later) == 0 {
		return dst, i, ok
	}
	if ok {
		slices.SortFunc(t.later, func(a, b tidyObject) int { return a.from - b.from })
		t.kept = t.inOrder(slices.Grow(t.kept[:0], len(dst)-start), dst, start, len(dst))
		dst = append(dst[:start], t.kept...)
	}
	t.later, t.runs = nil, nil
	return dst, i, ok
}

// inOrder appends dst[at:end] to out, the objects of later in it with their
// members in order.
func (t *tidy) inOrder(out, dst []byte, at, end int) []byte {
	for {
		// the one at at is the object whose members these are
		n, _ := slices.BinarySearchFunc(t.later, at+1, func(o tidyObject, at int) int { return o.from - at })
		if n == len(t.later) || t.later[n].from >= end {
			return append(out, dst[at:end]...)
		}
		o := t.later[n]
		out = append(out, dst[at:o.from]...)
		for i, r := range t.runs[o.run:o.last] {
			if i > 0 {
				out = append(out, ',')
			}
			out = t.inOrder(out, dst, r.at, r.end)
		}
		at = o.end
	}
}

// value appends the value that starts at src[i], depth levels down, and
// returns where it ends; false when it isn't valid JSON.
func (t *tidy) value(dst, src []byte, i, depth int) ([]byte, int, bool) {
	if i >= len(src) {
		return dst, i, false
	}
	switch src[i] {
	case '"':
		return t.text(dst, src, i)
	case '{':
		return t.object(dst, src, i, depth, nil)
	case '[':
		if depth >= jsonMaxDepth {
			return dst, i, false
		}
		dst = append(dst, '[')
		i = skipJSONSpace(src, i+1)
		if i < len(src) && src[i] == ']' {
			return append(dst, ']'), i + 1, true
		}
		for {
			var ok bool
			if dst, i, ok = t.value(dst, src, i, depth+1); !ok {
				return dst, i, false
			}
			i = skipJSONSpace(src, i)
			switch {
			case i >= len(src):
				return dst, i, false
			case src[i] == ',':
				dst = append(dst, ',')
				i = skipJSONSpace(src, i+1)
			case src[i] == ']':
				return append(dst, ']'), i + 1, true
			default:
				return dst, i, false
			}
		}
	}
	to, ok := validJSONValue(src, i, depth) // a number, true, false or null
	if !ok {
		return dst, i, false
	}
	return append(dst, src[i:to]...), to, true
}

// object is value for an object, its own members changed as top says when
// there is one.
func (t *tidy) object(dst, src []byte, i, depth int, top *tidyTop) ([]byte, int, bool) {
	if depth >= jsonMaxDepth {
		return dst, i, false
	}
	var few [12]tidyMember
	ms, from, ordered, escaped := few[:0], len(dst)+1, true, false
	dst = append(dst, '{')
	i = skipJSONSpace(src, i+1)
	if i < len(src) && src[i] == '}' {
		i++
	} else {
		for {
			if i >= len(src) || src[i] != '"' {
				return dst, i, false
			}
			if len(ms) > 0 {
				dst = append(dst, ',')
			}
			m := tidyMember{at: len(dst)}
			t.escaped = false
			var ok bool
			if dst, i, ok = t.text(dst, src, i); !ok {
				return dst, i, false
			}
			m.colon, escaped = len(dst), escaped || t.escaped
			if i = skipJSONSpace(src, i); i >= len(src) || src[i] != ':' {
				return dst, i, false
			}
			i = skipJSONSpace(src, i+1)
			if (top != nil || t.bare) && t.leaves(top, m.key(dst, escaped)) {
				to, ok := validJSONValue(src, i, depth+1)
				if !ok {
					return dst, i, false
				}
				if i = to; len(ms) > 0 {
					m.at-- // its comma
				}
				dst = dst[:m.at]
			} else {
				ordered = ordered && m.after(dst, ms, escaped)
				if dst, i, ok = t.value(append(dst, ':'), src, i, depth+1); !ok {
					return dst, i, false
				}
				m.end = len(dst)
				ms = append(ms, m)
				ordered = ordered && !(t.bare && m.empty(dst))
			}
			if i = skipJSONSpace(src, i); i >= len(src) {
				return dst, i, false
			}
			if src[i] == '}' {
				i++
				break
			}
			if src[i] != ',' {
				return dst, i, false
			}
			i = skipJSONSpace(src, i+1)
		}
	}
	if top != nil {
		for _, f := range top.set {
			if len(ms) > 0 {
				dst = append(dst, ',')
			}
			m := tidyMember{at: len(dst), colon: len(dst) + len(f.key)}
			dst = append(append(append(dst, f.key...), ':'), f.val...)
			m.end, escaped = len(dst), escaped || bytes.IndexByte(f.key, '\\') >= 0
			ordered = ordered && m.after(dst, ms, escaped)
			ms = append(ms, m)
		}
	}
	if !ordered {
		dst = t.order(dst, from, ms, escaped)
	}
	return append(dst, '}'), i, true
}

// leaves is whether the member key of an object is left out of it, whatever
// it holds: top puts it in itself or drops it, or it is one of those a bare
// value has none of.
func (t *tidy) leaves(top *tidyTop, key []byte) bool {
	return top != nil && top.takes(key) || t.bare && (string(key) == "annotations" || string(key) == "logprobs")
}

// empty is whether m holds null or an empty list.
func (m tidyMember) empty(dst []byte) bool {
	v := dst[m.colon+1 : m.end]
	return len(v) <= len("null") && (string(v) == "null" || string(v) == "[]")
}

// after is whether m's key comes after that of the last of ms.
func (m tidyMember) after(dst []byte, ms []tidyMember, escaped bool) bool {
	return len(ms) == 0 || bytes.Compare(ms[len(ms)-1].key(dst, escaped), m.key(dst, escaped)) < 0
}

// order puts the members ms, written from dst[from] on, in the order of
// their keys, the last of those with one key alone. The largest of them, a
// conversation in a request, is moved once and the others are put aside;
// with no room left for that, they stay where they are until all is written.
func (t *tidy) order(dst []byte, from int, ms []tidyMember, escaped bool) []byte {
	slices.SortStableFunc(ms, func(a, b tidyMember) int { return bytes.Compare(a.key(dst, escaped), b.key(dst, escaped)) })
	n, large := 0, 0
	for i, m := range ms {
		if i+1 < len(ms) && bytes.Equal(m.key(dst, escaped), ms[i+1].key(dst, escaped)) {
			continue
		}
		if t.bare && m.empty(dst) {
			continue // only now: it takes an earlier one of its key with it
		}
		if ms[n] = m; m.end-m.at > ms[large].end-ms[large].at {
			large = n
		}
		n++
	}
	ms = ms[:n]
	// an object that holds one of later can't be moved: its place is told
	holds := len(t.later) > 0 && t.later[len(t.later)-1].from > from
	if holds || n > 0 && ms[large].end-ms[large].at > max(t.room, tidySmall) {
		o := tidyObject{from: from, end: len(dst), run: len(t.runs)}
		for i, m := range ms {
			if i > 0 && m.at == ms[i-1].end+1 {
				t.runs[len(t.runs)-1].end = m.end
			} else {
				t.runs = append(t.runs, tidyRun{m.at, m.end})
			}
		}
		o.last = len(t.runs)
		t.later = append(t.later, o)
		return dst
	}
	if n == 0 {
		return dst[:from]
	}
	big := ms[large]
	t.kept = append(append(t.kept[:0], dst[from:big.at]...), dst[big.end:]...)
	to := from
	for _, m := range ms[:large] {
		to += m.end - m.at + 1
	}
	if to != big.at {
		copy(dst[to:], dst[big.at:big.end])
		t.room -= big.end - big.at
	}
	dst = dst[:from]
	for i, m := range ms {
		if i > 0 {
			dst = append(dst, ',')
		}
		switch {
		case i == large:
			dst = dst[:len(dst)+big.end-big.at]
		case m.at < big.at:
			dst = append(dst, t.kept[m.at-from:m.end-from]...)
		default:
			skip := from + big.end - big.at
			dst = append(dst, t.kept[m.at-skip:m.end-skip]...)
		}
	}
	return dst
}

// text appends the string that starts at src[i], its quotes with it, and
// returns where it ends; false when it isn't a valid one.
func (t *tidy) text(dst, src []byte, i int) ([]byte, int, bool) {
	start := i // of what is not appended yet
	i++
	for {
		i = t.plainTo(src, i)
		if i >= len(src) {
			return dst, i, false
		}
		c := src[i]
		if c == '"' {
			return append(dst, src[start:i+1]...), i + 1, true
		}
		t.escaped = true
		switch {
		case c < ' ':
			return dst, i, false
		case c == '\\':
			if i+1 >= len(src) {
				return dst, i, false
			}
			switch src[i+1] {
			case '"', '\\', 'b', 'f', 'n', 'r', 't':
				i += 2
			case '/':
				dst = append(dst, src[start:i]...)
				start = i + 1
				i += 2
			case 'u':
				r := hex4(src[i:])
				if r < 0 {
					return dst, i, false
				}
				dst = append(dst, src[start:i]...)
				i += 6
				if utf16.IsSurrogate(r) {
					// a pair is one character, and half of one is none
					if r = utf16.DecodeRune(r, hex4(src[i:])); r != utf8.RuneError {
						i += 6
					}
				}
				dst = t.rune(dst, r)
				start = i
			default:
				return dst, i, false
			}
		case c < utf8.RuneSelf: // <, > or &, or not what plainTo looks for
			if t.html && (c == '<' || c == '>' || c == '&') {
				dst = t.rune(append(dst, src[start:i]...), rune(c))
				start = i + 1
			}
			i++
		case i+2 < len(src) && c&0xF0 == 0xE0 && c != 0xE0 && c != 0xE2 && c != 0xED &&
			src[i+1]&0xC0 == 0x80 && src[i+2]&0xC0 == 0x80:
			i += 3 // most of Chinese, Japanese and Korean
		default:
			r, size := utf8.DecodeRune(src[i:])
			if r == utf8.RuneError && size == 1 || r == '\u2028' || r == '\u2029' {
				dst = t.rune(append(dst, src[start:i]...), r)
				start = i + size
			}
			i += size
		}
	}
}

// plainTo is the first byte of src at i or after that a string isn't sure
// to be written with as it is, len(src) when there is none.
func (t *tidy) plainTo(src []byte, i int) int {
	if t.html {
		return htmlPlainTo(bytesStr(src), i)
	}
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	for ; i+8 <= len(src); i += 8 {
		w := binary.LittleEndian.Uint64(src[i:])
		quote, slash := w^ones*'"', w^ones*'\\'
		// as in htmlPlainTo, the lowest of the bits set is right
		if m := (w | (w-ones*' ')&^w | (quote-ones)&^quote | (slash-ones)&^slash) & highs; m != 0 {
			return i + bits.TrailingZeros64(m)/8
		}
	}
	for ; i < len(src); i++ {
		if c := src[i]; c < ' ' || c == '"' || c == '\\' || c >= utf8.RuneSelf {
			break
		}
	}
	return i
}

// rune appends r as json.Marshal writes it in a string.
func (t *tidy) rune(dst []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	switch r {
	case '"', '\\':
		return append(dst, '\\', byte(r))
	case '\b':
		return append(dst, '\\', 'b')
	case '\f':
		return append(dst, '\\', 'f')
	case '\n':
		return append(dst, '\\', 'n')
	case '\r':
		return append(dst, '\\', 'r')
	case '\t':
		return append(dst, '\\', 't')
	case '\u2028', '\u2029':
		return append(dst, '\\', 'u', '2', '0', '2', hex[r&0xF])
	}
	if r < ' ' || t.html && (r == '<' || r == '>' || r == '&') {
		return append(dst, '\\', 'u', '0', '0', hex[r>>4], hex[r&0xF])
	}
	return utf8.AppendRune(dst, r)
}

// tidyTop is what changes of an object's own members: those of drop are
// left out, those of set put in, over any it has.
type tidyTop struct {
	set  []tidyField
	drop []string
	size int // of what set puts in
}

type tidyField struct {
	name     string
	key, val []byte
}

func (o *tidyTop) takes(name []byte) bool {
	for i := range o.set {
		if string(name) == o.set[i].name {
			return true
		}
	}
	for _, d := range o.drop {
		if string(name) == d {
			return true
		}
	}
	return false
}

// tidyBody is body with its top-level members changed as top says, the whole
// of it as decoding and encoding it again writes it; false when body
// doesn't start with a valid JSON object.
func tidyBody(body []byte, top *tidyTop, html bool) ([]byte, bool) {
	i := skipJSONSpace(body, 0)
	if i >= len(body) || body[i] != '{' {
		return nil, false
	}
	n := len(body) + top.size
	if html {
		n += 5 * (bytes.Count(body, []byte("<")) + bytes.Count(body, []byte(">")) + bytes.Count(body, []byte("&")))
	}
	t := tidy{html: html}
	out, _, ok := t.whole(make([]byte, 0, n), body, i, top)
	return out, ok
}

// fieldsSet is fields as tidyBody puts them in, <, > and & in them as they
// are; false when one can't be encoded.
func fieldsSet(fields map[string]any) (*tidyTop, bool) {
	top := &tidyTop{set: make([]tidyField, 0, len(fields))}
	for k, v := range fields {
		val := marshaled(v, false)
		if val == nil {
			return nil, false
		}
		top.put(k, val)
	}
	return top, true
}

// put sets the member name to val, JSON as it is to be written.
func (o *tidyTop) put(name string, val []byte) {
	f := tidyField{name: name, key: marshaled(name, false), val: val}
	o.size += len(f.key) + len(f.val) + 2
	o.set = append(o.set, f)
}

// marshaled is v as json.Marshal writes it, with <, > and & as they are
// unless html; nil when it can't be.
func marshaled(v any, html bool) []byte {
	if b, ok := marshalRaw(v, html); ok {
		return b
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(html)
	if enc.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}
