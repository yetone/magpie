package provider

import (
	"encoding/binary"
	"encoding/json"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// decodeObject reads a request body's top-level object into the value
// encoding/json's Decoder gives with UseNumber: map[string]any, []any,
// string, json.Number, bool and nil, the last member of a name winning, and
// anything after the first value left unread. A Codex turn's body is tens of
// megabytes of screenshots and tool output (#8033), and the Decoder scanned
// it twice, buffered it whole and unquoted it a third time; this reads it
// once. It answers ok only where it is sure: a body that isn't an object, or
// isn't valid JSON as the Decoder reads it, or nests deeper than it goes, is
// left to the Decoder, which decides.
func decodeObject(body []byte) (map[string]any, bool) {
	d := jsonReader{b: body}
	d.space()
	if d.i >= len(d.b) || d.b[d.i] != '{' {
		return nil, false
	}
	v, ok := d.value(0)
	if !ok {
		return nil, false
	}
	m, _ := v.(map[string]any)
	return m, m != nil
}

// jsonMaxDepth is far under the Decoder's 10000: a body nested deeper goes
// to the Decoder, which decides.
const jsonMaxDepth = 1000

type jsonReader struct {
	b []byte
	i int
}

func (d *jsonReader) space() {
	for d.i < len(d.b) {
		switch d.b[d.i] {
		case ' ', '\t', '\r', '\n':
			d.i++
		default:
			return
		}
	}
}

func (d *jsonReader) value(depth int) (any, bool) {
	if d.i >= len(d.b) {
		return nil, false
	}
	switch c := d.b[d.i]; {
	case c == '{':
		if depth >= jsonMaxDepth {
			return nil, false
		}
		return d.object(depth + 1)
	case c == '[':
		if depth >= jsonMaxDepth {
			return nil, false
		}
		return d.array(depth + 1)
	case c == '"':
		return d.str()
	case c == '-' || '0' <= c && c <= '9':
		return d.number()
	case c == 't':
		return true, d.word("true")
	case c == 'f':
		return false, d.word("false")
	case c == 'n':
		return nil, d.word("null")
	}
	return nil, false
}

func (d *jsonReader) word(w string) bool {
	if len(d.b)-d.i < len(w) || string(d.b[d.i:d.i+len(w)]) != w {
		return false
	}
	d.i += len(w)
	return true
}

func (d *jsonReader) object(depth int) (any, bool) {
	d.i++ // {
	m := map[string]any{}
	d.space()
	if d.i < len(d.b) && d.b[d.i] == '}' {
		d.i++
		return m, true
	}
	for {
		if d.i >= len(d.b) || d.b[d.i] != '"' {
			return nil, false
		}
		k, ok := d.str()
		if !ok {
			return nil, false
		}
		d.space()
		if d.i >= len(d.b) || d.b[d.i] != ':' {
			return nil, false
		}
		d.i++
		d.space()
		v, ok := d.value(depth)
		if !ok {
			return nil, false
		}
		m[k.(string)] = v
		d.space()
		if d.i >= len(d.b) {
			return nil, false
		}
		switch d.b[d.i] {
		case ',':
			d.i++
			d.space()
		case '}':
			d.i++
			return m, true
		default:
			return nil, false
		}
	}
}

func (d *jsonReader) array(depth int) (any, bool) {
	d.i++ // [
	a := make([]any, 0)
	d.space()
	if d.i < len(d.b) && d.b[d.i] == ']' {
		d.i++
		return a, true
	}
	for {
		v, ok := d.value(depth)
		if !ok {
			return nil, false
		}
		a = append(a, v)
		d.space()
		if d.i >= len(d.b) {
			return nil, false
		}
		switch d.b[d.i] {
		case ',':
			d.i++
			d.space()
		case ']':
			d.i++
			return a, true
		default:
			return nil, false
		}
	}
}

// jsonPlain marks the bytes a string literal holds as they are: not a
// quote, a backslash, a control character or the start of a multi-byte
// rune.
var jsonPlain = func() (t [256]bool) {
	for c := 0x20; c < utf8.RuneSelf; c++ {
		t[c] = c != '"' && c != '\\'
	}
	return
}()

// str reads a string literal as the Decoder's scanner checks it and its
// unquote reads it.
func (d *jsonReader) str() (any, bool) {
	start := d.i
	d.i++ // "
	esc, wide := false, false
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	for {
		for d.i+8 <= len(d.b) {
			x := binary.LittleEndian.Uint64(d.b[d.i:])
			quote, slash := x^(ones*'"'), x^(ones*'\\')
			if (x|(x-ones*0x20)|((quote-ones)&^quote)|((slash-ones)&^slash))&highs != 0 {
				break
			}
			d.i += 8
		}
		for d.i < len(d.b) && jsonPlain[d.b[d.i]] {
			d.i++
		}
		if d.i >= len(d.b) {
			return nil, false
		}
		switch c := d.b[d.i]; {
		case c == '"':
			d.i++
			raw := d.b[start+1 : d.i-1]
			if !esc && (!wide || utf8.Valid(raw)) {
				return string(raw), true
			}
			s, ok := jsonUnquote(raw)
			return string(s), ok
		case c == '\\':
			esc = true
			d.i++
			if d.i >= len(d.b) {
				return nil, false
			}
			switch d.b[d.i] {
			case 'b', 'f', 'n', 'r', 't', '\\', '/', '"':
				d.i++
			case 'u':
				if len(d.b)-d.i < 5 {
					return nil, false
				}
				for _, h := range d.b[d.i+1 : d.i+5] {
					if !('0' <= h && h <= '9' || 'a' <= h && h <= 'f' || 'A' <= h && h <= 'F') {
						return nil, false
					}
				}
				d.i += 5
			default:
				return nil, false
			}
		case c < 0x20:
			return nil, false
		default:
			wide = true
			d.i++
		}
	}
}

// number reads a number literal as the Decoder's scanner checks it,
// kept as written (UseNumber).
func (d *jsonReader) number() (any, bool) {
	start := d.i
	digits := func() int {
		n := 0
		for d.i < len(d.b) && '0' <= d.b[d.i] && d.b[d.i] <= '9' {
			d.i++
			n++
		}
		return n
	}
	if d.b[d.i] == '-' {
		d.i++
	}
	if d.i >= len(d.b) {
		return nil, false
	}
	switch c := d.b[d.i]; {
	case c == '0':
		d.i++
	case '1' <= c && c <= '9':
		digits()
	default:
		return nil, false
	}
	if d.i < len(d.b) && d.b[d.i] == '.' {
		d.i++
		if digits() == 0 {
			return nil, false
		}
	}
	if d.i < len(d.b) && (d.b[d.i] == 'e' || d.b[d.i] == 'E') {
		d.i++
		if d.i < len(d.b) && (d.b[d.i] == '+' || d.b[d.i] == '-') {
			d.i++
		}
		if digits() == 0 {
			return nil, false
		}
	}
	return json.Number(d.b[start:d.i]), true
}

// jsonUnquote is encoding/json's unquoteBytes (Go 1.26, BSD licence) for a
// literal's inside, already checked by str: escapes, UTF-16 surrogate
// pairs, and a lone surrogate or an invalid UTF-8 byte as U+FFFD.
func jsonUnquote(s []byte) (t []byte, ok bool) {
	r := 0
	for r < len(s) {
		c := s[r]
		if c == '\\' || c == '"' || c < ' ' {
			break
		}
		rr, size := utf8.DecodeRune(s[r:])
		if rr == utf8.RuneError && size == 1 {
			break
		}
		r += size
	}
	if r == len(s) {
		return s, true
	}

	b := make([]byte, len(s)+2*utf8.UTFMax)
	w := copy(b, s[0:r])
	for r < len(s) {
		if w >= len(b)-2*utf8.UTFMax {
			nb := make([]byte, (len(b)+utf8.UTFMax)*2)
			copy(nb, b[0:w])
			b = nb
		}
		switch c := s[r]; {
		case c == '\\':
			r++
			if r >= len(s) {
				return
			}
			switch s[r] {
			default:
				return
			case '"', '\\', '/', '\'':
				b[w] = s[r]
				r++
				w++
			case 'b':
				b[w] = '\b'
				r++
				w++
			case 'f':
				b[w] = '\f'
				r++
				w++
			case 'n':
				b[w] = '\n'
				r++
				w++
			case 'r':
				b[w] = '\r'
				r++
				w++
			case 't':
				b[w] = '\t'
				r++
				w++
			case 'u':
				r--
				rr := jsonU4(s[r:])
				if rr < 0 {
					return
				}
				r += 6
				if utf16.IsSurrogate(rr) {
					rr1 := jsonU4(s[r:])
					if dec := utf16.DecodeRune(rr, rr1); dec != unicode.ReplacementChar {
						r += 6
						w += utf8.EncodeRune(b[w:], dec)
						break
					}
					rr = unicode.ReplacementChar
				}
				w += utf8.EncodeRune(b[w:], rr)
			}
		case c == '"', c < ' ':
			return
		case c < utf8.RuneSelf:
			b[w] = c
			r++
			w++
		default:
			rr, size := utf8.DecodeRune(s[r:])
			r += size
			w += utf8.EncodeRune(b[w:], rr)
		}
	}
	return b[0:w], true
}

// jsonU4 is encoding/json's getu4: the rune of a \uXXXX at s's start, or -1.
func jsonU4(s []byte) rune {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range s[2:6] {
		switch {
		case '0' <= c && c <= '9':
			c = c - '0'
		case 'a' <= c && c <= 'f':
			c = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			c = c - 'A' + 10
		default:
			return -1
		}
		r = r*16 + rune(c)
	}
	return r
}
