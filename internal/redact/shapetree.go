package redact

import (
	"slices"
	"strings"
)

// shapeTree finds made-up keys in a text however many are held: a crowd
// (crowded.go) of them all, gone down once from each place in the text.
// Gone through one by one, for every string of every event of a reply,
// 10,000 of them (a log's addresses, each sent as a public-ip- name) cost
// a reply of 2,000 events seconds.
type shapeTree struct {
	all *crowd // nil while there are none
	// bits has a bit for the first four bytes of each, as knownBits has,
	// so most places in a text are passed over
	bits [1 << 14]uint64
	// longest is no less than the longest one's length
	longest int
}

var (
	// shapes by how they are found: as written, or in any case
	// (foldStandIn) in the text's lowerASCII; guarded by mu, as shapes is
	exactShapes, foldShapes shapeTree
	// shapesTried, set by a test, is told how many forks and made-up keys
	// were gone through for a text
	shapesTried func(n int)
)

// addShape keeps f, a made-up key of kind; called with mu held.
func addShape(f, kind string) {
	shapes[f] = kind
	t := &exactShapes
	if foldStandIn(kind) {
		t = &foldShapes
	}
	k := knownValue{v: f}
	if t.all == nil {
		t.all = newCrowd([]knownValue{k})
	} else {
		t.all.add(k)
	}
	g := gram(f, 0)
	t.bits[g/64] |= 1 << (g % 64)
	t.longest = max(t.longest, len(f))
}

// reindexShapes makes the trees again from shapes, after some were let
// go; called with mu held.
func reindexShapes() {
	exactShapes, foldShapes = shapeTree{}, shapeTree{}
	for f, kind := range shapes {
		addShape(f, kind)
	}
}

// shapeAt is a made-up key f in a text, at s[a:z].
type shapeAt struct {
	a, z int
	f    string
}

// in is where t's made-up keys are in s, in order, or the first one alone.
// Each is in no other text by chance and so in no other one; where two
// overlap all the same, both are given, the longer of two at one place
// first.
func (t *shapeTree) in(s string, first bool) []shapeAt {
	if t.all == nil {
		return nil
	}
	var out []shapeAt
	var may []knownValue
	n := 0
	for i := 0; i+minShape <= len(s); i++ {
		if g := gram(s, i); t.bits[g/64]&(1<<(g%64)) == 0 {
			continue
		}
		var tried int
		may, tried = t.all.startOf(s[i:], may[:0])
		n += tried + len(may)
		was := len(out)
		for _, k := range may {
			if strings.HasPrefix(s[i:], k.v) {
				out = append(out, shapeAt{i, i + len(k.v), k.v})
			}
		}
		if len(out) == was {
			continue
		}
		if first {
			break
		}
		if len(out) > was+1 {
			slices.SortFunc(out[was:], func(a, b shapeAt) int { return b.z - a.z })
		}
	}
	if shapesTried != nil {
		shapesTried(n)
	}
	return out
}

// tail is how long the longest end of s is, no longer than n, that one of
// t's made-up keys starts with and goes on after.
func (t *shapeTree) tail(s string, n int) int {
	if t.all == nil {
		return 0
	}
	tried := 0
	k := min(n, len(s), t.longest-1)
	for ; k > 0; k-- {
		goesOn, m := t.all.goesOn(s[len(s)-k:])
		if tried += m; goesOn {
			break
		}
	}
	if shapesTried != nil {
		shapesTried(tried)
	}
	return max(k, 0)
}
