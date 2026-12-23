// Package jsonread reads JSON text once, front to back, keeping only what its
// caller asks for. encoding/json checks a text whole before it decodes any of
// it, steps through each string a byte at a time, and reads a RawMessage's
// bytes again; a body or a session's line of megabytes is worth one pass.
//
// What it accepts, encoding/json accepts, and a string is what encoding/json
// makes of it. It answers ok only where it is sure: a text that isn't valid
// JSON, or that nests deeper than it goes, is its caller's to hand to
// encoding/json, which decides.
package jsonread

import (
	"bytes"
	"encoding/binary"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// MaxDepth is how deep Skip goes, far under encoding/json's 10000.
const MaxDepth = 1000

// Reader is a place in a JSON text.
type Reader struct {
	B []byte
	I int
}

// Peek is the byte the reader is at, 0 at the end of the text: a byte no
// value starts with.
func (r *Reader) Peek() byte {
	if r.I < len(r.B) {
		return r.B[r.I]
	}
	return 0
}

// Space passes over white space.
func (r *Reader) Space() {
	for r.I < len(r.B) {
		switch r.B[r.I] {
		case ' ', '\t', '\r', '\n':
			r.I++
		default:
			return
		}
	}
}

// Word reads w, one of true, false and null.
func (r *Reader) Word(w string) bool {
	if len(r.B)-r.I < len(w) || string(r.B[r.I:r.I+len(w)]) != w {
		return false
	}
	r.I += len(w)
	return true
}

// Object reads the object the reader is at. member is handed each member's
// name as it is written between its quotes, checked but not decoded, with the
// reader at the member's value, and reads that value; Object ends when it
// says no.
func (r *Reader) Object(member func(name []byte) bool) bool {
	if r.Peek() != '{' {
		return false
	}
	r.I++
	r.Space()
	if r.Peek() == '}' {
		r.I++
		return true
	}
	for {
		if r.Peek() != '"' {
			return false
		}
		l, ok := r.literal()
		if !ok {
			return false
		}
		r.Space()
		if r.Peek() != ':' {
			return false
		}
		r.I++
		r.Space()
		if !member(l.in) {
			return false
		}
		r.Space()
		switch r.Peek() {
		case ',':
			r.I++
			r.Space()
		case '}':
			r.I++
			return true
		default:
			return false
		}
	}
}

// Array reads the array the reader is at. element reads each of its elements,
// the reader at it; Array ends when it says no.
func (r *Reader) Array(element func() bool) bool {
	if r.Peek() != '[' {
		return false
	}
	r.I++
	r.Space()
	if r.Peek() == ']' {
		r.I++
		return true
	}
	for {
		if !element() {
			return false
		}
		r.Space()
		switch r.Peek() {
		case ',':
			r.I++
			r.Space()
		case ']':
			r.I++
			return true
		default:
			return false
		}
	}
}

// Skip checks the value the reader is at and passes over it.
func (r *Reader) Skip() bool { return r.skip(0) }

func (r *Reader) skip(depth int) bool {
	switch c := r.Peek(); {
	case c == '"':
		_, ok := r.literal()
		return ok
	case c == '{', c == '[':
		if depth >= MaxDepth {
			return false
		}
		if c == '{' {
			return r.Object(func([]byte) bool { return r.skip(depth + 1) })
		}
		return r.Array(func() bool { return r.skip(depth + 1) })
	case c == 't':
		return r.Word("true")
	case c == 'f':
		return r.Word("false")
	case c == 'n':
		return r.Word("null")
	default:
		_, ok := r.Number()
		return ok
	}
}

// Number reads a number and gives it as it is written, a part of the text.
func (r *Reader) Number() ([]byte, bool) {
	start := r.I
	digits := func() bool {
		at := r.I
		for r.I < len(r.B) && '0' <= r.B[r.I] && r.B[r.I] <= '9' {
			r.I++
		}
		return r.I > at
	}
	if r.Peek() == '-' {
		r.I++
	}
	if r.Peek() == '0' {
		r.I++
	} else if !digits() {
		return nil, false
	}
	if r.Peek() == '.' {
		r.I++
		if !digits() {
			return nil, false
		}
	}
	if c := r.Peek(); c == 'e' || c == 'E' {
		r.I++
		if c := r.Peek(); c == '+' || c == '-' {
			r.I++
		}
		if !digits() {
			return nil, false
		}
	}
	return r.B[start:r.I], true
}

// String reads a string, which shares nothing with the text.
func (r *Reader) String() (string, bool) {
	l, ok := r.literal()
	if !ok {
		return "", false
	}
	return l.text(), true
}

// literal is a string literal read, not yet decoded.
type literal struct {
	in   []byte // between its quotes, a part of the text
	size int    // the most bytes its text has, when it is valid UTF-8
	esc  bool   // it has an escape
	wide bool   // it has a byte past ASCII
}

// plain marks the bytes a string literal holds as they are: not a quote, a
// backslash, a control character or a byte past ASCII.
var plain = func() (t [256]bool) {
	for c := 0x20; c < utf8.RuneSelf; c++ {
		t[c] = c != '"' && c != '\\'
	}
	return
}()

// literal reads the string literal the reader is at as encoding/json's
// scanner checks one, eight bytes at a time.
func (r *Reader) literal() (l literal, ok bool) {
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	if r.Peek() != '"' {
		return l, false
	}
	b, i := r.B, r.I+1
	start := i
	less := 0 // the bytes escapes take that their text doesn't
	for {
		for i+8 <= len(b) {
			x := binary.LittleEndian.Uint64(b[i:])
			quote, slash := x^(ones*'"'), x^(ones*'\\')
			if (x|(x-ones*0x20)|(quote-ones)|(slash-ones))&highs != 0 {
				break
			}
			i += 8
		}
		for i < len(b) && plain[b[i]] {
			i++
		}
		if i >= len(b) {
			return l, false
		}
		switch c := b[i]; {
		case c == '"':
			r.I = i + 1
			l.in = b[start:i:i]
			l.size = len(l.in) - less
			return l, true
		case c == '\\':
			l.esc = true
			i++
			if i >= len(b) {
				return l, false
			}
			switch b[i] {
			case 'b', 'f', 'n', 'r', 't', '\\', '/', '"':
				i++
				less++
			case 'u':
				if u4(b[i-1:]) < 0 {
					return l, false
				}
				i += 5
				less += 6 - 3
			default:
				return l, false
			}
		case c < 0x20:
			return l, false
		default:
			l.wide = true
			for i < len(b) && b[i] >= utf8.RuneSelf {
				i++
			}
		}
	}
}

// Text is the string of a member's name as Object hands it over.
func Text(name []byte) string {
	return literal{in: name, size: len(name), esc: bytes.IndexByte(name, '\\') >= 0, wide: true}.text()
}

// text is the literal's string as encoding/json's unquote reads it: a lone
// surrogate and each invalid byte are U+FFFD.
func (l literal) text() string {
	s := l.in
	if !l.esc && (!l.wide || utf8.Valid(s)) {
		return string(s)
	}
	t := make([]byte, 0, l.size)
	for {
		run := s
		k := -1
		if l.esc {
			if k = bytes.IndexByte(s, '\\'); k >= 0 {
				run = s[:k]
			}
		}
		if !l.wide || utf8.Valid(run) {
			t = append(t, run...)
		} else {
			for len(run) > 0 {
				c, n := utf8.DecodeRune(run)
				t = utf8.AppendRune(t, c)
				run = run[n:]
			}
		}
		if k < 0 {
			break
		}
		s = s[k:]
		n := 2
		switch s[1] {
		case 'b':
			t = append(t, '\b')
		case 'f':
			t = append(t, '\f')
		case 'n':
			t = append(t, '\n')
		case 'r':
			t = append(t, '\r')
		case 't':
			t = append(t, '\t')
		case 'u':
			c := u4(s)
			n = 6
			if utf16.IsSurrogate(c) {
				if c = utf16.DecodeRune(c, u4(s[6:])); c != unicode.ReplacementChar {
					n = 12
				}
			}
			t = utf8.AppendRune(t, c)
		default: // a quote, a backslash or a slash
			t = append(t, s[1])
		}
		s = s[n:]
	}
	if len(t) == 0 {
		return ""
	}
	return unsafe.String(&t[0], len(t))
}

// u4 is the code unit of the \uXXXX at s's start, or -1.
func u4(s []byte) rune {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range s[2:6] {
		switch {
		case '0' <= c && c <= '9':
			c -= '0'
		case 'a' <= c && c <= 'f':
			c -= 'a' - 10
		case 'A' <= c && c <= 'F':
			c -= 'A' - 10
		default:
			return -1
		}
		r = r<<4 | rune(c)
	}
	return r
}
