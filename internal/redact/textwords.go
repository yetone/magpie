package redact

import "strings"

// textWords are a text and what it takes to say which of the rules' words it
// has. Each rule asks for its own few, over a hundred in all, and next to no
// text has any: looked for one by one, they were a third of what the rules
// cost. So the text is read once for the pairs of bytes it has, and a word is
// looked for only where each of its own pairs is among them.
type textWords struct {
	s     string
	lower string // lowerASCII(s), or "" until a word needs it
	has   pairSet
	low   pairSet // lower's
}

// pairSet has a bit for each two bytes that stand one after the other in a
// text, the top bit of each left out: two characters of ASCII, or bytes of
// others that can share theirs. It never says a word isn't there that is.
type pairSet [1 << (2*pairBits - 6)]uint64

const pairBits = 7

func (p *pairSet) allOf(word string) bool {
	for i := 1; i < len(word); i++ {
		k := uint(word[i-1]&0x7f)<<pairBits | uint(word[i]&0x7f)
		if p[k>>6]&(1<<(k&63)) == 0 {
			return false
		}
	}
	return true
}

// read makes w about s.
func (w *textWords) read(s string) {
	w.s = s
	var k, l uint
	for i := range len(s) {
		c := uint(s[i])
		k = (k<<pairBits | c&0x7f) & (1<<(2*pairBits) - 1)
		if c-'A' < 26 {
			c += 'a' - 'A'
		}
		l = (l<<pairBits | c&0x7f) & (1<<(2*pairBits) - 1)
		w.has[k>>6] |= 1 << (k & 63)
		w.low[l>>6] |= 1 << (l & 63)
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
		if w.low.allOf(x) && strings.Contains(w.lowered(), x) {
			return true
		}
	}
	return false
}

// lowered is the text in lower case.
func (w *textWords) lowered() string {
	if w.lower == "" {
		w.lower = lowerASCII(w.s)
	}
	return w.lower
}
