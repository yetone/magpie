package gateway

import (
	"hash/maphash"
	"strings"
)

// promptSoFar is what a promptBuilder read of the first messages of a
// conversation. It holds none of the request's bytes, and is never written
// once kept.
type promptSoFar struct {
	turn  int
	sent  sentSizes
	items []pastItem
	calls map[string]toolCall
}

// pastItem is an item of the part kind.
type pastItem struct {
	kind string
	PromptItem
}

// promptPast is what was read of each conversation's first messages. A
// gateway at rest keeps none of it (releaseIfResting).
var promptPast prefixMemo[*promptSoFar]

// pastMost is about how many bytes what is kept of one conversation may
// come to; one that comes to more is read on from what was kept before it
// did. A thousand messages come to a few hundred KB, but a body of nothing
// but short turns to more than twice its own size, and it stays after its
// request, whose own bytes bodyRoom bounds, has ended.
const pastMost = 2 << 20

// What an item and a call come to beside their words: the item and its
// name's own allocation, the call and its room in a map.
const (
	pastItemCost = 80
	pastCallCost = 120
)

// pastSize is about how many bytes soFar would keep, counted no further
// than past pastMost.
func (b *promptBuilder) pastSize() int {
	n := 0
	for _, m := range b.parts {
		for _, it := range m {
			if n += pastItemCost + len(it.Name) + len(it.Tag); n > pastMost {
				return n
			}
		}
	}
	for _, calls := range []map[string]toolCall{b.past, b.calls} {
		for id, c := range calls {
			n += pastCallCost + len(id) + len(c.name)
			for _, f := range c.files {
				n += 16 + len(f)
			}
			if n > pastMost {
				return n
			}
		}
	}
	return n
}

// promptList is raw where it is a list, nothing where it is null or left
// out, and not ok where it is something else.
func promptList(raw []byte) (list []byte, ok bool) {
	raw = trimJSON(raw)
	switch {
	case len(raw) == 0 || string(raw) == "null":
		return nil, true
	case raw[0] != '[':
		return nil, false
	}
	return raw, true
}

// inOrder reads what goes before a request's conversation, with head, and
// the conversation (conversation). The sizes are the same in either order,
// and the conversation's come first, to be gone on from; what text is kept
// is in the request's order.
func (b *promptBuilder) inOrder(head func(), list []byte, read func(els [][]byte) bool) bool {
	if b.keep {
		head()
		return b.conversation(list, read)
	}
	if !b.conversation(list, read) {
		return false
	}
	head()
	return true
}

// conversation reads a request's list of messages, a JSON array, with
// read, which is given one run of them after another. What was read of the
// first of them for the request before is taken up where it was left off,
// but where the text is kept (promptPieces): b.from and b.model are all else
// that read goes by.
func (b *promptBuilder) conversation(list []byte, read func(els [][]byte) bool) bool {
	if b.keep || len(list) < prefixMin {
		all := listElements(list)
		defer all.done()
		return read(all.els)
	}
	of := maphash.String(prefixSeed, string(b.from)+"\x00"+b.model)
	was, past := promptPast.find(of, list)
	if past != nil {
		b.goOn(past)
	}
	rest := elementsAfter(list, was.n)
	defer rest.done()
	els := rest.els
	if n, end := prefixSettled(list, was.n, els); n > 0 {
		if !read(els[:n]) {
			return false
		}
		if b.pastSize() <= pastMost {
			promptPast.keep(prefixKeyOf(of, list[:end]), was, b.soFar())
		}
		els = els[n:]
	}
	return read(els)
}

// soFar is what b has read, to go on from later (goOn). Nothing but the
// conversation may have been read.
func (b *promptBuilder) soFar() *promptSoFar {
	p := &promptSoFar{turn: b.turn, sent: b.sent, calls: b.past}
	n := 0
	for _, m := range b.parts {
		n += len(m)
	}
	p.items = make([]pastItem, 0, n)
	for kind, m := range b.parts {
		for _, it := range m {
			p.items = append(p.items, pastItem{kind, *it})
		}
	}
	if len(b.calls) > 0 {
		p.calls = make(map[string]toolCall, len(b.past)+len(b.calls))
		for id, c := range b.past {
			p.calls[id] = c
		}
		for id, c := range b.calls {
			// an id and a name may be the request's own bytes; the files
			// are copies (callOf, filesOfCommand)
			c.name = strings.Clone(c.name)
			p.calls[strings.Clone(id)] = c
		}
		b.past, b.calls = p.calls, map[string]toolCall{}
	}
	return p
}

// goOn has b, which has read nothing, go on from p.
func (b *promptBuilder) goOn(p *promptSoFar) {
	b.turn, b.sent, b.past = p.turn, p.sent, p.calls
	items := make([]PromptItem, len(p.items))
	for i, it := range p.items {
		m := b.parts[it.kind]
		if m == nil {
			m = map[itemKeyPair]*PromptItem{}
			b.parts[it.kind] = m
		}
		items[i] = it.PromptItem
		m[itemKeyPair{tag: it.Tag, name: it.Name}] = &items[i]
	}
}

// called is the call id names.
func (b *promptBuilder) called(id string) (toolCall, bool) {
	c, ok := b.calls[id]
	if !ok {
		c, ok = b.past[id]
	}
	return c, ok
}
