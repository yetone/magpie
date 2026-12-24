package redact

import (
	"bytes"
	"strings"
)

// knownFew is how many values that start with the same minKnown bytes are
// kept in one list and gone through one by one. Real values share a start
// by the thousand: hosts and accounts that are numbered (build-0001,
// customer0001@…), and every JWT is an "eyJhbGci". One list of them made
// each new value, and each place in a text with that start, cost as much
// as there were values, and there may be maxValues of them for as long as
// magpie runs. Past knownFew they are a crowd's.
const knownFew = 16

// crowd holds known values that start alike, told apart by the first byte
// they differ at: a list while they are few, else a fork. What a text has
// at a place is found by going down it once, over no more bytes than the
// text and a value share, however many values there are.
type crowd struct {
	few []knownValue // a list's values

	// a fork's: every value under it starts with lead, own is the one
	// that is lead itself, and the others are in kids by the byte that
	// follows it (next, the same index)
	lead string
	own  *knownValue
	next []byte
	kids []*crowd
}

// newCrowd is the crowd of vs, no two of them the same value.
func newCrowd(vs []knownValue) *crowd {
	c := &crowd{few: vs}
	c.fork()
	return c
}

// fork makes a list of too many values a fork.
func (c *crowd) fork() {
	if len(c.few) <= knownFew {
		return
	}
	lead := c.few[0].v
	for _, k := range c.few[1:] {
		lead = lead[:alike(lead, k.v)]
	}
	vs := c.few
	*c = crowd{lead: lead}
	for _, k := range vs {
		c.kid(k)
	}
}

// kid puts k, which starts with c's lead, where it goes under the fork c
// when its place there is a list or none yet.
func (c *crowd) kid(k knownValue) {
	if len(k.v) == len(c.lead) {
		c.own = &k
		return
	}
	b := k.v[len(c.lead)]
	if i := bytes.IndexByte(c.next, b); i >= 0 {
		c.kids[i].few = append(c.kids[i].few, k)
		return
	}
	c.next = append(c.next, b)
	c.kids = append(c.kids, &crowd{few: []knownValue{k}})
}

// add puts k in, and says whether that changed what is known (a value
// already there keeps the better of its two placeholders), and how many
// forks and values it went through.
func (c *crowd) add(k knownValue) (changed bool, tried int) {
	at := 0 // k starts with c's lead up to here
	for c.kids != nil {
		tried++
		n := at + alike(c.lead[at:], k.v[at:])
		if n < len(c.lead) {
			// k leaves the way to c's values before its end: a fork there
			below := *c
			*c = crowd{lead: c.lead[:n], next: []byte{c.lead[n]}, kids: []*crowd{&below}}
			c.kid(k)
			return true, tried
		}
		at = n
		if len(k.v) == at {
			if c.own != nil {
				return c.own.better(k), tried
			}
			c.own = &k
			return true, tried
		}
		i := bytes.IndexByte(c.next, k.v[at])
		if i < 0 {
			c.kid(k)
			return true, tried
		}
		c = c.kids[i]
	}
	for i := range c.few {
		if c.few[i].v == k.v {
			return c.few[i].better(k), tried + i + 1
		}
	}
	tried += len(c.few)
	c.few = append(c.few, k)
	c.fork()
	return true, tried
}

// startOf adds to out the values s may start with: every one it does
// start with is among them, and what is left to compare is one list at
// most. tried is how many forks were gone through.
func (c *crowd) startOf(s string, out []knownValue) (_ []knownValue, tried int) {
	at := 0 // s starts with c's lead up to here
	for c.kids != nil {
		tried++
		if !strings.HasPrefix(s[at:], c.lead[at:]) {
			return out, tried
		}
		at = len(c.lead)
		if c.own != nil {
			out = append(out, *c.own)
		}
		if at == len(s) {
			return out, tried
		}
		i := bytes.IndexByte(c.next, s[at])
		if i < 0 {
			return out, tried
		}
		c = c.kids[i]
	}
	return append(out, c.few...), tried
}

// goesOn says a value starts with s and is longer than it. tried is how
// many forks and values were gone through.
func (c *crowd) goesOn(s string) (_ bool, tried int) {
	at := 0 // s starts with c's lead up to here
	for c.kids != nil {
		tried++
		if len(s) <= len(c.lead) {
			return strings.HasPrefix(c.lead[at:], s[at:]), tried
		}
		if !strings.HasPrefix(s[at:], c.lead[at:]) {
			return false, tried
		}
		at = len(c.lead)
		i := bytes.IndexByte(c.next, s[at])
		if i < 0 {
			return false, tried
		}
		c = c.kids[i]
	}
	for i, k := range c.few {
		if len(k.v) > len(s) && strings.HasPrefix(k.v, s) {
			return true, tried + i + 1
		}
	}
	return false, tried + len(c.few)
}

// better makes k the one of the two whose placeholder comes first: one
// value under two kinds goes as the same one whichever came first, so it
// is the same after reindexKnown.
func (k *knownValue) better(o knownValue) bool {
	if o.p >= k.p {
		return false
	}
	*k = o
	return true
}

// alike is how many bytes a and b both start with.
func alike(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}
