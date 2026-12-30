package redact

import (
	"strconv"
	"strings"
	"unsafe"
)

// plain says nothing of an event's data is put back and no text in it ends
// in what may be the start of a placeholder, so the event goes on as it
// came, and follows its texts (follow, endTrails) when so. That is nearly
// every event of a stream, a word of the answer each, and read in full it
// was three walks of its JSON that named every string's path and copied it,
// and a regexp run over each of them. Here the event is read once, where it
// lies, and nothing is kept of it.
//
// false says only that the event is to be read in full: nothing was
// followed or counted yet.
func (rw *Writer) plain(name, data []byte) bool {
	r := &rw.read
	r.in, r.path, r.room, r.typ, r.n = data, r.path[:0], r.room[:0], "", 0
	i, ok := r.value(r.ws(0), "", 0)
	if !ok || r.ws(i) != len(data) {
		return false
	}
	typ := r.typ
	if typ == "" {
		typ = viewOf(name)
	}
	for _, t := range r.texts[:r.n] {
		if toolText(t.path, t.key, typ, viewOf(name)) {
			continue
		}
		var l look
		if l.feed(t.s); rw.shown.busy() || l != (look{}) {
			return false // in a picture's address, or at one's start
		}
	}
	for _, t := range r.texts[:r.n] {
		rw.trailAt(t.path, asJSON(t.key, typ)).feed(t.s)
	}
	rw.endTrails(typ, r.n > 0)
	return true
}

const (
	// plainTexts and plainDeep are more than an event that streams a
	// text has: more texts of its own, or deeper.
	plainTexts = 8
	plainDeep  = 16
)

// plainRead reads an event plain is asked of, as walker does. Its Writer
// keeps it from one event to the next for the room it has made; what it
// read is the event's own bytes, or room's, and no one's past the event.
type plainRead struct {
	in    []byte
	path  []byte // of the value being read, as join writes it
	room  []byte // the texts' paths, and the strings that came with escapes
	typ   string // the one at "type", as typeOf has it
	texts [plainTexts]plainText
	n     int
}

// plainText is a piece of a text the stream says (Writer.follow).
type plainText struct{ path, key, s string }

// viewOf is b as a string that shares its bytes.
func viewOf(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

func (r *plainRead) ws(i int) int {
	for i < len(r.in) && (r.in[i] == ' ' || r.in[i] == '\t' || r.in[i] == '\n' || r.in[i] == '\r') {
		i++
	}
	return i
}

// value reads the value at i, one under key, and is where it ends; false
// when it isn't JSON, or not plain.
func (r *plainRead) value(i int, key string, deep int) (int, bool) {
	if i >= len(r.in) || deep > plainDeep {
		return i, false
	}
	at := len(r.path)
	switch c := r.in[i]; c {
	case '{', '[':
		end := c + 2 // the brackets' ends, in ASCII
		i = r.ws(i + 1)
		if i < len(r.in) && r.in[i] == end {
			return i + 1, true
		}
		for n := 0; ; n++ {
			k := key // an array's strings are under the key the array is
			if at > 0 {
				r.path = append(r.path, '.')
			}
			if c == '[' {
				r.path = strconv.AppendInt(r.path, int64(n), 10)
			} else {
				if i >= len(r.in) || r.in[i] != '"' {
					return i, false
				}
				e, esc, ok := scanStr(r.in, i)
				if !ok || esc {
					return i, false
				}
				k = viewOf(r.in[i+1 : e-1])
				r.path = append(r.path, k...)
				if i = r.ws(e); i >= len(r.in) || r.in[i] != ':' {
					return i, false
				}
				i = r.ws(i + 1)
			}
			var ok bool
			if i, ok = r.value(i, k, deep+1); !ok {
				return i, false
			}
			r.path = r.path[:at]
			if i = r.ws(i); i >= len(r.in) {
				return i, false
			}
			if r.in[i] == end {
				return i + 1, true
			}
			if r.in[i] != ',' {
				return i, false
			}
			i = r.ws(i + 1)
		}
	case '"':
		end, esc, ok := scanStr(r.in, i)
		if !ok {
			return i, false
		}
		s := viewOf(r.in[i+1 : end-1])
		if esc {
			from := len(r.room)
			if r.room, ok = appendUnquoted(r.room, r.in[i+1:end-1]); !ok {
				return i, false
			}
			s = viewOf(r.room[from:])
		}
		return end, r.said(key, s)
	default:
		j := i
		for j < len(r.in) && strings.IndexByte(",]} \t\r\n", r.in[j]) < 0 {
			j++
		}
		return j, j > i
	}
}

// said takes the string s at the path being read: false when something in
// it may be put back, now or with the next piece.
func (r *plainRead) said(key, s string) bool {
	if string(r.path) == "type" {
		r.typ = s
	}
	if sealedText(key, s) {
		return true
	}
	if strings.Contains(s, "{{") || bodyIn(s, 8, 8) || hasShapes(s) {
		return false
	}
	if s == "" || kept[key] || key == "obfuscation" {
		return true
	}
	if r.n == len(r.texts) || partialTail(s) > 0 {
		return false
	}
	from := len(r.room)
	r.room = append(r.room, r.path...)
	r.texts[r.n] = plainText{viewOf(r.room[from:]), key, s}
	r.n++
	return true
}

// mayPlace says a placeholder may be put back in s: nothing placeholderBody
// finds is one (meant) without the 8 letters or digits of a hash after its
// last "_", or, between braces, where a model may have left out or added
// some, 6 to 10. Looked for ahead of it, since the regexp is run by a
// machine that takes every letter for a possible start.
func mayPlace(s string) bool {
	return bodyIn(s, 8, 8) || strings.Contains(s, "{{") && bodyIn(s, 8-slips, 8+slips)
}

// bodyIn says s has a "_" with at least least and at most most letters or
// digits after it, and no more of a word after those.
func bodyIn(s string, least, most int) bool {
	for {
		i := strings.IndexByte(s, '_')
		if i < 0 {
			return false
		}
		s = s[i+1:]
		n := 0
		for n < len(s) && s[n] != '_' && isWordByte(s[n]) {
			n++
		}
		if n >= least && n <= most && (n == len(s) || s[n] != '_') {
			return true
		}
		s = s[n:]
	}
}
