package redact

import "strings"

// textWords are a text and what it takes to say which of the rules' words it
// has. Each rule asks for its own few, over a hundred in all, and next to no
// text has any: looked for one by one, they were a third of what the rules
// cost. So the text is read once for the threes of bytes it has, and a word is
// looked for only where each of its own threes is among them. Twos let too many
// through: a long text has most of them.
type textWords struct {
	s     string
	lower string  // lowerASCII(s), or "" until a word needs it
	has   trioSet // lower's
}

// trioSet has a bit for each three bytes that stand one after the other in a
// text in lower case. Others can share theirs: it never says a word isn't there
// that is.
type trioSet [1 << (trioBits - 6)]uint64

const trioBits = 16

// trio is k, the bytes before, and c after them in lower case: the last three,
// the top bit of each left out.
func trio(k uint32, c byte) uint32 {
	if c-'A' < 26 {
		c += 'a' - 'A'
	}
	return (k<<7 | uint32(c&0x7f)) & (1<<21 - 1)
}

// bit is trio k's place in a set.
func (g *trioSet) bit(k uint32) (*uint64, uint64) {
	h := k * 0x9E3779B1 >> (32 - trioBits)
	return &g[h>>6], 1 << (h & 63)
}

// allOf says each three of word's bytes, in any case, is among the text's. A
// word of fewer has none to miss.
func (g *trioSet) allOf(word string) bool {
	var k uint32
	for i := range len(word) {
		k = trio(k, word[i])
		if at, bit := g.bit(k); i > 1 && *at&bit == 0 {
			return false
		}
	}
	return true
}

// read makes w about s.
func (w *textWords) read(s string) {
	w.s = s
	var k uint32
	for i := range len(s) {
		k = trio(k, s[i])
		at, bit := w.has.bit(k)
		*at |= bit
	}
}

// any says the text has one of words, as they are written.
func (w *textWords) any(words []string) bool {
	for _, x := range words {
		if w.has.allOf(x) && strings.Contains(w.s, x) {
			return true
		}
	}
	return false
}

// anyFold says the text has one of words, which are in lower case, in any.
func (w *textWords) anyFold(words []string) bool {
	for _, x := range words {
		if w.has.allOf(x) && strings.Contains(w.lowered(), x) {
			return true
		}
	}
	return false
}

// ofFold are those of words, which are in lower case, that the text has in any.
func (w *textWords) ofFold(words []string) []string {
	var has []string
	for _, x := range words {
		if w.has.allOf(x) && strings.Contains(w.lowered(), x) {
			has = append(has, x)
		}
	}
	return has
}

// lowered is the text in lower case.
func (w *textWords) lowered() string {
	if w.lower == "" {
		w.lower = lowerASCII(w.s)
	}
	return w.lower
}
