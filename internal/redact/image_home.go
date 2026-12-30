package redact

import (
	"math/bits"
	"math/rand/v2"
	"strings"
)

// A picture an agent's own tool made comes as a signed link (a bucket's
// ?OSSAccessKeyId=…&Signature=…, ?X-Amz-Credential=…&X-Amz-Signature=…),
// whose parameters are masked as one value. The model shows the picture by
// writing the link again, with the placeholder in it. That value is put
// back in the address it came in, which had it already, and in no other: a
// vendor that writes one of its own gets the placeholder. The query before
// it may differ, the host and path not.

// homes is the address each such value came in, by its placeholder: the sum
// of its text up to the "?", 0 for a value that came in two. Held by mu.
var homes map[string]uint64

// homeKey makes a sum of this magpie's own, so that no address can be made
// up to have another's. It is a polynomial's over homePrime.
var homeKey = 1 + rand.Uint64N(homePrime-1)

const homePrime = 1<<61 - 1

type homeSum struct {
	sum  uint64
	done bool // at the "?"
}

func (h *homeSum) feed(c byte) {
	if h.done || c == '?' || c == '#' {
		h.done = true
		return
	}
	hi, lo := bits.Mul64(h.sum, homeKey)
	h.sum = bits.Rem64(hi, lo, homePrime)
	h.sum = (h.sum + uint64(c) + 1) % homePrime
}

// homeOf is the sum of the address v, at at in s, is a parameter of, 0 where
// it is of none or isn't signed.
func homeOf(s string, at int, v string) uint64 {
	if !strings.Contains(v, "ignature=") {
		return 0
	}
	before := s[max(0, at-2048):at]
	if i := strings.LastIndexAny(before, " \t\r\n\"'`<>()[]{}"); i >= 0 {
		before = before[i+1:]
	}
	i := strings.LastIndex(before, "http")
	if i < 0 {
		return 0
	}
	before = strings.ReplaceAll(before[i:], `\/`, "/") // in JSON in a text
	if !strings.HasPrefix(before, "https://") && !strings.HasPrefix(before, "http://") {
		return 0
	}
	var h homeSum
	for i := range len(before) {
		h.feed(before[i])
	}
	if !h.done {
		return 0
	}
	return h.sum
}

// noteHome remembers home for the value p stands for.
func noteHome(p string, home uint64) {
	if home == 0 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if _, ok := values[p]; !ok {
		return
	}
	have, ok := homes[p]
	switch {
	case !ok:
		if homes == nil {
			homes = map[string]uint64{}
		}
		homes[p] = home
	case have != home:
		homes[p] = 0
	}
}
