package sessions

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"math/bits"
	"slices"
	"strings"
)

// foldWord is a word to look for in lines that are many and long, A–Z in
// them taken as a–z. It is looked for by the two bytes of it that are
// rarest in session files: a word's first byte (the t, c and e words begin
// with) stops a search every dozen bytes, two rare ones at their places
// almost only where the word is.
type foldWord struct {
	word   string // lowered; what in it isn't ASCII is caseless (rawNeedle)
	p1, p2 int    // the places of its two rarest bytes, the same in a one-byte word
	c1, c2 uint64 // those bytes, eight times each
	o1, o2 uint64 // what lowers a letter there: 0x20 eight times, 0 for others
}

// foldCommon is ASCII, A–Z as a–z, the most common first, as counted over
// 456 MB of Claude Code's and Codex's session files.
const foldCommon = "ea tnsiorcdluphmgfb\"kwyvqjxz120/6395748-,+\\:._(){}`;'=[]*>|#<&$?~%!@^"

// foldRare is how rare a byte is in a session file: higher, rarer.
func foldRare(c byte) int {
	if i := strings.IndexByte(foldCommon, c); i >= 0 {
		return i
	}
	if c >= 0xc0 { // the first byte of a character, which many share
		return len(foldCommon)
	}
	return len(foldCommon) + 1
}

const (
	foldOnes = 0x0101010101010101
	foldTops = 0x8080808080808080
)

func newFoldWord(word string) foldWord {
	w := foldWord{word: word}
	if word == "" {
		return w
	}
	for i := range len(word) {
		if foldRare(word[i]) > foldRare(word[w.p1]) {
			w.p1 = i
		}
	}
	if w.p1 == 0 && len(word) > 1 {
		w.p2 = 1
	}
	for i := range len(word) {
		if i != w.p1 && foldRare(word[i]) > foldRare(word[w.p2]) {
			w.p2 = i
		}
	}
	lay := func(c byte) (all, lower uint64) {
		if 'a' <= c && c <= 'z' {
			lower = 0x20 * foldOnes
		}
		return uint64(c) * foldOnes, lower
	}
	w.c1, w.o1 = lay(word[w.p1])
	w.c2, w.o2 = lay(word[w.p2])
	return w
}

// foldWords are words in the order to look for them: the one a line is
// least likely to have first, since a line without it is done with.
func foldWords(words []string) []foldWord {
	out := make([]foldWord, 0, len(words))
	for _, s := range words {
		out = append(out, newFoldWord(s))
	}
	rare := func(w foldWord) (n int) {
		for i := range len(w.word) {
			n += foldRare(w.word[i])
		}
		return n
	}
	slices.SortStableFunc(out, func(a, b foldWord) int { return cmp.Compare(rare(b), rare(a)) })
	return out
}

// in says whether b holds the word. It copies nothing.
//
// Thirty-two places are looked at in one step, eight in each of z0 to z3,
// which have a zero byte where both of the word's rare bytes are.
// (z-ones)&^z&tops marks every zero byte of z, and now and then the one
// after it, so a mark is only a place to compare the word at.
func (w *foldWord) in(b []byte) bool {
	n := len(w.word)
	if n == 0 {
		return true
	}
	places := len(b) - n + 1
	if places <= 0 {
		return false
	}
	s1, s2 := b[w.p1:w.p1+places], b[w.p2:w.p2+places]
	c1, c2, o1, o2 := w.c1, w.c2, w.o1, w.o2
	i := 0
	if byte(c1) >= 0x80 {
		// most lines have no such byte at all, and one byte in one case is
		// found faster still
		if i = bytes.IndexByte(s1, byte(c1)); i < 0 {
			return false
		}
	}
	le := binary.LittleEndian
	for ; i+32 <= places; i += 32 {
		p, q := s1[i:i+32:i+32], s2[i:i+32:i+32]
		z0 := foldOff(le.Uint64(p), le.Uint64(q), c1, c2, o1, o2)
		z1 := foldOff(le.Uint64(p[8:]), le.Uint64(q[8:]), c1, c2, o1, o2)
		z2 := foldOff(le.Uint64(p[16:]), le.Uint64(q[16:]), c1, c2, o1, o2)
		z3 := foldOff(le.Uint64(p[24:]), le.Uint64(q[24:]), c1, c2, o1, o2)
		if ((z0-foldOnes)&^z0|(z1-foldOnes)&^z1|(z2-foldOnes)&^z2|(z3-foldOnes)&^z3)&foldTops == 0 {
			continue
		}
		for j := i; j < i+32; j++ {
			if s1[j]|byte(o1) == byte(c1) && s2[j]|byte(o2) == byte(c2) && equalFoldASCII(b[j:j+n], w.word) {
				return true
			}
		}
	}
	for ; i+8 <= places; i += 8 {
		z := foldOff(le.Uint64(s1[i:i+8]), le.Uint64(s2[i:i+8]), c1, c2, o1, o2)
		for m := (z - foldOnes) &^ z & foldTops; m != 0; m &= m - 1 {
			j := i + bits.TrailingZeros64(m)>>3
			if equalFoldASCII(b[j:j+n], w.word) {
				return true
			}
		}
	}
	for ; i < places; i++ {
		if s1[i]|byte(o1) == byte(c1) && equalFoldASCII(b[i:i+n], w.word) {
			return true
		}
	}
	return false
}

// foldOff is zero in the bytes where p, lowered by o1, is c1 and q, lowered
// by o2, is c2. (^ and | bind alike in Go: without its parentheses it is
// zero in many others too, all compared for nothing.)
func foldOff(p, q, c1, c2, o1, o2 uint64) uint64 {
	return ((p | o1) ^ c1) | ((q | o2) ^ c2)
}

// equalFoldASCII says whether a, with A–Z lowered, is lower.
func equalFoldASCII(a []byte, lower string) bool {
	for i, c := range a {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}
