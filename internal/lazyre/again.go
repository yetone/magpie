package lazyre

import (
	"hash/maphash"
	"sync/atomic"
)

// againFrom is the shortest text whose answer is remembered: a shorter one
// is matched about as fast as it is looked up.
const againFrom = 256

// answers is what an RE said of the last few long texts it was asked about,
// each as a hash of the text with the answer in its lowest bit. 0 is none.
//
// A provider's refusal is read by some sixty patterns to tell what it is,
// and each asks again wherever the answer is needed, a hundred times for
// one reply. Matching 16 KB costs up to 15 ms, so a refusal that echoes the
// request took over a second and a half of a core to read.
//
// The hash is seeded anew on each launch, so nobody can write two texts
// that share one.
type answers [8]atomic.Uint64

var seed = maphash.MakeSeed()

// again is match's answer for the text with this hash, asked once while it
// is remembered.
func (r *RE) again(hash uint64, match func() bool) bool {
	c := r.made()
	kept := c.kept.Load()
	if kept == nil {
		kept = new(answers)
		if !c.kept.CompareAndSwap(nil, kept) {
			kept = c.kept.Load()
		}
	}
	// the lowest two bits say that there is an answer, and which
	at, key := &kept[hash>>61], hash|3
	switch at.Load() {
	case key:
		return true
	case key &^ 1:
		return false
	}
	if match() {
		at.Store(key)
		return true
	}
	at.Store(key &^ 1)
	return false
}

// MatchString reports whether s holds a match of the expression.
func (r *RE) MatchString(s string) bool {
	if !r.may(s) {
		return false
	}
	if len(s) < againFrom {
		return r.Regexp().MatchString(s)
	}
	return r.again(maphash.String(seed, s), func() bool { return r.Regexp().MatchString(s) })
}

// Match reports whether b holds a match of the expression.
func (r *RE) Match(b []byte) bool {
	if len(b) < againFrom {
		return r.Regexp().Match(b)
	}
	return r.again(maphash.Bytes(seed, b), func() bool { return r.Regexp().Match(b) })
}
