package redact

import (
	"slices"
	"strings"
	"sync"
)

// textWords are a text and which of the rules' words it has. Each rule asks for
// its own few, over two hundred in all, and next to no text has any: looked for
// one by one, they were a third of what the rules cost. So the text is read
// once, for all of them together (wordBook).
type textWords struct {
	s     string
	lower string // lowerASCII(s), or "" until a word needs it
	book  *wordBook
	has   bookSet
	apart int // where the first of apartSpans' words is, or len(s)

	marked bool       // whether marks is read
	marks  []emphasis // emphases(s)
}

// bookSet has a bit for each word of a wordBook.
type bookSet [4]uint64

func (a *bookSet) anyOf(b *bookSet) bool {
	return a[0]&b[0]|a[1]&b[1]|a[2]&b[2]|a[3]&b[3] != 0
}

func (a *bookSet) of(id uint8) bool { return a[id>>6]>>(id&63)&1 != 0 }

// wordBook is every word magpie's own rules ask a text for, by how each starts:
// three bytes of the text say which of them, if any, can start there. One of
// two bytes is there with every third.
type wordBook struct {
	// at is, by three bytes (bookAt), 0 where no word starts with them, or
	// one more than the place in from of those that do. Others can share
	// their place: a word is compared before it is taken as met.
	at    [1 << bookBits]uint8
	from  [][]bookWord
	lists map[*string]*wordList // by a rule's markers or fold
	rules []*wordList           // those of rules, in their order; nil for none
	apart uint8                 // the one bit of all of apartWords
}

type bookWord struct {
	text string
	id   uint8 // its bit in a bookSet
	fold bool  // in lower case here, and met in any
	ends bool  // met only where no more of a name follows
}

// wordList is a rule's words: those of the book, by place in the list and as
// a set, and the signs of one byte (@), which are looked for one by one.
type wordList struct {
	ids   []uint8
	set   bookSet
	signs []string
}

const bookBits = 13

// bookAt is the place in a book of the last three bytes of k, in any case.
func bookAt(k uint32) uint32 { return k << 8 * 0x9E3779B1 >> (32 - bookBits) }

// then is k and the byte after it.
func then(k uint32, c byte) uint32 { return k<<8 | uint32(c|0x20) }

var theBook = sync.OnceValue(func() *wordBook {
	b := &wordBook{lists: map[*string]*wordList{}}
	seen := map[bookWord]uint8{}
	add := func(words []string, fold bool) *wordList {
		if len(words) == 0 {
			return nil
		}
		if l := b.lists[&words[0]]; l != nil {
			return l
		}
		l := &wordList{ids: make([]uint8, len(words))}
		b.lists[&words[0]] = l
		for i, x := range words {
			if len(x) < 2 {
				l.signs = append(l.signs, x)
				continue
			}
			w := bookWord{text: x, fold: fold}
			id, ok := seen[w]
			if !ok {
				if len(seen) == 254 { // and apart's
					panic("redact: more words than a wordBook holds")
				}
				id = uint8(len(seen))
				seen[w] = id
				w.id = id
				b.start(w)
			}
			l.ids[i] = id
			l.set[id>>6] |= 1 << (id & 63)
		}
		return l
	}
	for _, r := range rules {
		l := add(r.markers, false)
		if l == nil {
			l = add(r.fold, true)
		}
		b.rules = append(b.rules, l)
	}
	for _, r := range markLabels {
		add(r.fold, true)
	}
	add(assignFold, true)
	add(saidWords(), true)
	add(labelWords(), true)
	add(nodeNames, true)
	add(harNames(), false)
	b.apart = uint8(len(seen))
	for _, w := range apartWords() {
		w.id = b.apart
		b.start(w)
	}
	return b
})

// start puts w where a text's bytes find it.
func (b *wordBook) start(w bookWord) {
	two := then(then(0, w.text[0]), w.text[1])
	if len(w.text) > 2 {
		b.startAt(bookAt(then(two, w.text[2])), w)
		return
	}
	own := b.place([]bookWord{w})
	for c := range 256 {
		if w.ends && codeNames[c] {
			continue
		}
		switch i := bookAt(then(two, byte(c))); b.at[i] {
		case 0:
			b.at[i] = own
		case own:
		default:
			b.startAt(i, w)
		}
	}
}

// place is what at holds for words, kept in from.
func (b *wordBook) place(words []bookWord) uint8 {
	if len(b.from) == 255 {
		panic("redact: more places than a wordBook holds")
	}
	b.from = append(b.from, words)
	return uint8(len(b.from))
}

func (b *wordBook) startAt(i uint32, w bookWord) {
	if b.at[i] == 0 {
		b.at[i] = b.place(nil)
	}
	if on := &b.from[b.at[i]-1]; !slices.Contains(*on, w) {
		*on = append(*on, w)
	}
}

// list is the book's list of words, or nil.
func (b *wordBook) list(words []string) *wordList {
	if len(words) == 0 {
		return nil
	}
	return b.lists[&words[0]]
}

// read makes w about s.
func (w *textWords) read(s string) {
	b := theBook()
	w.s, w.book, w.apart = s, b, len(s)
	if len(s) < 2 {
		return
	}
	k := then(then(0, s[0]), s[1])
	for i := 2; i < len(s); i++ {
		k = then(k, s[i])
		if at := b.at[bookAt(k)]; at != 0 {
			w.meet(b.from[at-1], i-2)
		}
	}
	if at := b.at[bookAt(then(k, 0))]; at != 0 { // one of two bytes at its end
		w.meet(b.from[at-1], len(s)-2)
	}
}

// meet marks those of words that stand at s[i].
func (w *textWords) meet(words []bookWord, i int) {
next:
	for _, x := range words {
		if w.has.of(x.id) || len(x.text) > len(w.s)-i {
			continue
		}
		at := w.s[i : i+len(x.text)]
		for j := range len(at) {
			c := at[j]
			if x.fold && 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != x.text[j] {
				continue next
			}
		}
		if x.id == w.book.apart {
			if to := i + len(x.text); x.ends && to < len(w.s) && codeNames[w.s[to]] {
				continue
			}
			w.apart = i
		}
		w.has[x.id>>6] |= 1 << (x.id & 63)
	}
}

// any says the text has one of words, a list of the book's or of the user's, as
// they are written.
func (w *textWords) any(words []string) bool {
	return w.anyIn(w.book.list(words), words, false)
}

// anyFold says the text has one of words, which are in lower case, in any.
func (w *textWords) anyFold(words []string) bool {
	return w.anyIn(w.book.list(words), words, true)
}

// anyIn says the text has one of words, as they are written or, with fold, in
// any case. l is their list, or nil where the book has none, as for a rule the
// user wrote.
func (w *textWords) anyIn(l *wordList, words []string, fold bool) bool {
	if l != nil {
		if w.has.anyOf(&l.set) {
			return true
		}
		words = l.signs
	}
	for _, x := range words {
		if l != nil && strings.IndexByte(w.s, x[0]) >= 0 {
			return true
		}
		if l == nil && (fold && strings.Contains(w.lowered(), x) || !fold && strings.Contains(w.s, x)) {
			return true
		}
	}
	return false
}

// ofFold are those of words, which are in lower case, that the text has in any.
func (w *textWords) ofFold(words []string) []string {
	var has []string
	l := w.book.list(words)
	for i, x := range words {
		if l != nil && len(x) > 1 {
			if w.has.of(l.ids[i]) {
				has = append(has, x)
			}
		} else if strings.Contains(w.lowered(), x) {
			has = append(has, x)
		}
	}
	return has
}

// emphases is emphases(s), read once.
func (w *textWords) emphases() []emphasis {
	if !w.marked {
		w.marked, w.marks = true, emphases(w.s)
	}
	return w.marks
}

// lowered is the text in lower case.
func (w *textWords) lowered() string {
	if w.lower == "" {
		w.lower = lowerASCII(w.s)
	}
	return w.lower
}
