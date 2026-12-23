package redact

import (
	"encoding/binary"
	"math/bits"
	"unicode/utf8"
)

const (
	lowBits  = 0x0101010101010101
	highBits = 0x8080808080808080
)

// plainTo is the first byte of s at i or after that a JSON string escapes
// or that isn't ASCII, len(s) when there is none. It reads eight bytes at
// a time: a request's strings are long runs of plain text.
func plainTo(s []byte, i int) int {
	for ; i+8 <= len(s); i += 8 {
		w := binary.LittleEndian.Uint64(s[i:])
		quote, slash := w^lowBits*'"', w^lowBits*'\\'
		// a byte's high bit is set where it is no plain one. A borrow can
		// set it on a plain byte above one that isn't, never below: the
		// lowest is right
		m := (w | (w-lowBits*' ')&^w | (quote-lowBits)&^quote | (slash-lowBits)&^slash) & highBits
		if m != 0 {
			return i + bits.TrailingZeros64(m)/8
		}
	}
	for ; i < len(s); i++ {
		if c := s[i]; c < ' ' || c == '"' || c == '\\' || c >= utf8.RuneSelf {
			break
		}
	}
	return i
}
