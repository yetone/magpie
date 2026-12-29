package sessions

import (
	"encoding/binary"
	"hash/maphash"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
)

// CallSourceList is every file holding calls, the one written longest ago
// first, and Codex's thread identities. Every read is given the same list
// until a file or an identity changes, and then one that shares what didn't:
// they are only read. The Requests page asks for it on each poll, twice, and
// over 24.7k files a list of its own each time, sorted and written out for
// the page's key, was half of what the page allocated and a quarter of its
// CPU while nothing changed (#2278).
type CallSourceList struct {
	Sources    []*CallSource
	Identities map[string]CodexIdentity
	// Sum is of the files' paths, sizes and times and of the identities: in
	// one process, the same for the same ones, whenever they are read. A
	// file whose Latest alone became known leaves it as it was.
	Sum uint64

	listed      []*CallSource // Sources as the folders list them
	files       uint64        // the files' part of Sum
	identitySum uint64        // the identities' part of it
}

// callSourceList is the list last given, let go of with the listings it is
// made from (forgetListings).
var callSourceList atomic.Pointer[CallSourceList]

var callSourceSeed = maphash.MakeSeed()

// ListCallSources is CallSources, sorted, and CodexIdentities, from one walk
// of the Codex folders: the walk lstat()s each rollout, and twice over 12k
// rollouts was ~150ms of each of the Requests page's rebuilds. It is a hold
// of its own (OneListing): each agent's folder watched outside one waits on
// a probe of its own, one after another, and every Requests, heatmap and
// effort ask paid for them all (#11900).
func ListCallSources() *CallSourceList {
	defer OneListing()()
	codex := codexFiles()
	// The identities first: reading them notes the changed rollouts whose
	// NTFS ModTime stayed frozen, which Latest is then set for.
	identities := codexIdentitiesOf(codex)
	// the listing is let go once its sources are taken: made new on each
	// Requests and effort ask, it was ~100 MB of a minute of polls (#2278)
	fs := callSourcesInto(listingBuf(), codex)
	pruneCalls(fs)
	dropRelisted(fs) // a kept call read from a live file again counts there only
	was := callSourceList.Load()
	list := was.next(fs, keptSources(), identities)
	putListingBuf(fs)
	if list != was {
		callSourceList.Store(list)
	}
	return list
}

// next is the list of fs, kept and identities, made from l: l itself when
// nothing changed.
func (l *CallSourceList) next(fs []file, kept []CallSource, identities map[string]CodexIdentity) *CallSourceList {
	first := l == nil
	if first {
		l = &CallSourceList{}
	}
	d := sourceDiff{was: l.listed, n: len(fs) + len(kept), sum: l.files}
	var some [64]CallSource // a few at a time: nothing is made of the files as they were
	for len(fs) > 0 {
		n := min(len(fs), len(some))
		fillCallSources(some[:n], fs[:n])
		for i := range n {
			d.add(&some[i])
		}
		fs = fs[n:]
	}
	for i := range kept {
		d.add(&kept[i])
	}
	changed := d.end()
	same := !first && sameIdentityMap(l.Identities, identities)
	if !first && !changed && same {
		return l
	}
	out := &CallSourceList{Sources: l.Sources, Identities: identities, listed: l.listed, files: d.sum, identitySum: l.identitySum}
	if changed {
		out.listed, out.Sources = d.now, d.sorted(l.Sources)
	}
	if !same {
		out.identitySum = identitiesSum(identities)
	}
	out.Sum = out.files ^ out.identitySum
	return out
}

// sourceLookahead is how far on a file is looked for in the last list: past
// a few files that went, it is next to where it was.
const sourceLookahead = 8

// sourceDiff goes through the files as they are listed now beside the last
// list, keeping the sources that are as they were.
type sourceDiff struct {
	was   []*CallSource        // the last list
	at    int                  // how much of it is gone through
	n     int                  // how many files there are now
	now   []*CallSource        // the new list, nil while it is was[:at]
	gone  map[*CallSource]bool // was's sources that aren't in now
	fresh []*CallSource        // now's that weren't in was
	sum   uint64               // of now's files
}

// add is the next file of the listing. c is the caller's: it is copied.
func (d *sourceDiff) add(c *CallSource) {
	to, found := d.at, false
	for ; to < min(len(d.was), d.at+sourceLookahead); to++ {
		if d.was[to].Path == c.Path {
			found = true
			break
		}
	}
	if found && to == d.at && d.now == nil && *d.was[to] == *c {
		d.at++
		return
	}
	d.start()
	if found {
		for ; d.at < to; d.at++ {
			d.drop(d.was[d.at])
		}
		old := d.was[to]
		d.at++
		if *old == *c {
			d.now = append(d.now, old)
			return
		}
		d.drop(old)
	}
	s := new(CallSource)
	*s = *c
	d.sum += callSourceSum(s)
	d.now, d.fresh = append(d.now, s), append(d.fresh, s)
}

// start makes now a list of its own.
func (d *sourceDiff) start() {
	if d.now == nil {
		d.now = append(make([]*CallSource, 0, d.n), d.was[:d.at]...)
	}
}

func (d *sourceDiff) drop(s *CallSource) {
	if d.gone == nil {
		d.gone = map[*CallSource]bool{}
	}
	d.gone[s] = true
	d.sum -= callSourceSum(s)
}

// end drops what is left of the last list, and reports whether now is
// another one.
func (d *sourceDiff) end() bool {
	if d.at < len(d.was) {
		d.start()
		for ; d.at < len(d.was); d.at++ {
			d.drop(d.was[d.at])
		}
	}
	return d.now != nil
}

// sorted is now in the order of was, the last list sorted: what is new is
// put in its place, and the rest stays in the order it had.
func (d *sourceDiff) sorted(was []*CallSource) []*CallSource {
	slices.SortFunc(d.fresh, callSourceOrder)
	out := make([]*CallSource, 0, len(d.now))
	fresh := d.fresh
	for _, s := range was {
		if d.gone[s] {
			continue
		}
		for len(fresh) > 0 && callSourceOrder(fresh[0], s) < 0 {
			out, fresh = append(out, fresh[0]), fresh[1:]
		}
		out = append(out, s)
	}
	return append(out, fresh...)
}

func callSourceOrder(a, b *CallSource) int {
	if n := a.Modified.Compare(b.Modified); n != 0 {
		return n
	}
	return strings.Compare(a.Path, b.Path)
}

// callSourceSum is of what a file's calls are read again for. The sums of a
// list's files are added up, so one that changed is taken out and put back.
func callSourceSum(s *CallSource) uint64 {
	var h maphash.Hash
	h.SetSeed(callSourceSeed)
	h.WriteString(s.Path)
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:], uint64(s.Size))
	binary.LittleEndian.PutUint64(b[8:], uint64(s.Modified.UnixNano()))
	h.Write(b[:])
	return h.Sum64()
}

// identitiesSum is of ids however the map is walked, each field's length
// before it: a field's end isn't read as the next one's start.
func identitiesSum(ids map[string]CodexIdentity) (sum uint64) {
	var h maphash.Hash
	h.SetSeed(callSourceSeed)
	var n [8]byte
	for k, id := range ids {
		h.Reset()
		for _, s := range [...]string{k, id.ID, id.Role, id.ParentSession, id.RootSession} {
			binary.LittleEndian.PutUint64(n[:], uint64(len(s)))
			h.Write(n[:])
			h.WriteString(s)
		}
		sum += h.Sum64()
	}
	return sum
}

// sameIdentityMap reports whether a and b are one map, which the identities
// are while no rollout's changed (codexIdentitiesOfRows).
func sameIdentityMap(a, b map[string]CodexIdentity) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}
