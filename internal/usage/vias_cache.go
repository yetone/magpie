package usage

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// viaLists is what the gateway sent each session's calls to, and when each
// session's first call was: a list counted from any time at or before that
// first call is the same list.
type viaLists struct {
	m     map[string][]Via
	first map[string]time.Time
}

// viasCache keeps one index of the whole log, which answers every since a
// session's calls all came after, and one window for a session that had
// calls before its since. The Sessions list, each agent's manage page and
// a session's detail each ask from a since of their own; one kept since
// was built again from the whole log at almost every ask, ~280 MB a time
// over ~720k calls, on every poll of an open page (#2776).
var viasCache struct {
	sync.Mutex
	version uint64
	clients string // the clients counted as agents (#1958), and the renames
	all     *viaLists
	// what all counted over the log's full blocks, which a call logged
	// counts on from: each call was ~280 MB of the whole log again (#2278)
	prefix *viaPrefix
	window struct {
		version uint64
		clients string
		since   time.Time
		m       map[string][]Via
	}
}

// ViaIndex is Vias' answer: the one copy every caller shares, handed out
// whole and read only through Of, which gives each session's list as a
// copy of its own. Each ask cloned every session's list, ~66 MB a time
// over ~720k calls, where a page reads the few sessions it lists (#2776).
type ViaIndex struct {
	all      *viaLists
	since    time.Time
	snapshot *logSnapshot
	clients  string
	renames  provider.Renames
}

// Of is what the gateway sent one session's calls to ("agent|id") since
// the index's time, the most calls first; nil for a session it sent none
// of.
func (x ViaIndex) Of(key string) []Via {
	return slices.Clone(x.of([]byte(key)))
}

// of is Of's list as the index holds it, never to be written.
func (x ViaIndex) of(key []byte) []Via {
	vs, ok := x.all.m[string(key)]
	if !ok {
		return nil
	}
	if x.since.IsZero() || !x.all.first[string(key)].Before(x.since) {
		return vs
	}
	return x.window()[string(key)]
}

// SeenOf is OfSession's list as the index holds it, for one who only reads
// it: Usage › Sessions' rows look for each session's on every poll, a
// key made for each and a copy of each found ~0.8 MB of one.
func (x ViaIndex) SeenOf(s *sessions.Session) (vs []Via) {
	var room [96]byte
	key := room[:0]
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		key = append(append(append(key[:0], agent...), '|'), id...)
		vs = x.of(key)
		return vs == nil
	})
	return vs
}

// Len is how many sessions have a list.
func (x ViaIndex) Len() int {
	if x.since.IsZero() {
		return len(x.all.m)
	}
	n := 0
	for _, vs := range x.all.m {
		if slices.ContainsFunc(vs, func(v Via) bool { return !v.Last.Before(x.since) }) {
			n++
		}
	}
	return n
}

// window is the lists counted from the index's since, for a session that
// had calls before it.
func (x ViaIndex) window() map[string][]Via {
	viasCache.Lock()
	defer viasCache.Unlock()
	w := &viasCache.window
	if w.m != nil && w.version == x.snapshot.version && w.clients == x.clients && w.since.Equal(x.since) {
		return w.m
	}
	m := namedVias(buildVias(x.snapshot, x.since, x.renames)).m
	if x.snapshot.complete() {
		w.version, w.clients, w.since, w.m = x.snapshot.version, x.clients, x.since, m
	}
	return m
}

func cachedVias(since time.Time) ViaIndex {
	derivedUsed()
	snapshot := readLogSnapshot()
	// a provider renamed is listed by the id it has now (Renames), so a
	// rename is another index too
	renames := provider.UsageRenames()
	clients := clientAgentsKey() + "\x00" + renames.Key()
	viasCache.Lock()
	defer viasCache.Unlock()
	all := viasCache.all
	if all == nil || viasCache.version != snapshot.version || viasCache.clients != clients {
		var prefix *viaPrefix
		all, prefix = foldVias(snapshot, renames, clients, viasCache.prefix)
		if snapshot.complete() {
			viasCache.version, viasCache.clients, viasCache.all, viasCache.prefix = snapshot.version, clients, all, prefix
		}
	}
	return ViaIndex{all: all, since: since, snapshot: snapshot, clients: clients, renames: renames}
}

// restVias lets go of what a page is answered with, once none has asked for
// derivedIdle, and keeps the prefix alone, side by side: the next page
// counts the calls after it instead of the whole log (0.1 s of a real one).
// It says whether there was anything to let go. An index handed out keeps
// its own. All of it kept was 5 MB of small objects made while the pages
// were read, which held 8 MB of pages from going back.
func restVias() bool {
	viasCache.Lock()
	defer viasCache.Unlock()
	if viasCache.all == nil && viasCache.window.m == nil {
		return false
	}
	viasCache.version, viasCache.clients = 0, ""
	viasCache.all, viasCache.window.m = nil, nil
	if viasCache.prefix != nil {
		viasCache.prefix = viasCache.prefix.sideBySide()
	}
	return true
}

// sideBySide is the prefix with every session's counts in one array and
// every name in one block, its lists left out: they are its counts sorted.
func (p *viaPrefix) sideBySide() *viaPrefix {
	size, n := 0, 0
	words := map[string]string{}
	word := func(s string) {
		if _, ok := words[s]; !ok {
			words[s] = ""
			size += len(s)
		}
	}
	for k, a := range p.counted {
		size += len(k)
		n += len(a.vs)
		for _, v := range a.vs {
			word(v.Provider)
			word(v.Model)
			word(v.Effort)
		}
	}
	var block strings.Builder
	block.Grow(size) // never moved after, so each name is a part of the one
	keep := func(s string) string {
		at := block.Len()
		block.WriteString(s)
		return block.String()[at:]
	}
	for w := range words {
		words[w] = keep(w)
	}
	out := &viaPrefix{n: p.n, last: p.last, clients: p.clients, counted: make(map[string]viaAcc, len(p.counted))}
	room := make([]Via, 0, n)
	for k, a := range p.counted {
		at := len(room)
		room = append(room, a.vs...)
		vs := room[at:len(room):len(room)]
		for i := range vs {
			vs[i].Provider, vs[i].Model, vs[i].Effort = words[vs[i].Provider], words[vs[i].Model], words[vs[i].Effort]
		}
		out.counted[keep(k)] = viaAcc{vs: vs, first: a.first}
	}
	return out
}

// complete is whether the snapshot reached the end of the log, so what is
// built from it can be kept for its version.
func (s *logSnapshot) complete() bool {
	return !s.unknown && s.broke == nil && s.info != nil && s.off == s.size()
}

// viaPrefix is the whole log's lists counted over its first n blocks, all
// of them full: a full block is never written again (logSnapshot), and a
// log read afresh has blocks of its own, so the last of them still being
// blocks[n-1] says the n are the same.
type viaPrefix struct {
	n       int
	last    *rowChunk
	clients string
	counted map[string]viaAcc // never written: a count copies what it touches
	lists   *viaLists         // counted's, listed; nil once at rest (restVias)
}

func noVias() *viaLists {
	return &viaLists{m: map[string][]Via{}, first: map[string]time.Time{}}
}

// viaFolds counts the lists counted on from a prefix, for the tests.
var viaFolds int

// foldVias is buildVias of the whole log, counted on from pre where it
// fits, and the prefix of the log's full blocks to count on from next.
// Its calls are counted in the log's order, as buildVias' are, so every
// sum is the same to the last bit. Called under viasCache's lock.
func foldVias(snapshot *logSnapshot, renames provider.Renames, clients string, pre *viaPrefix) (*viaLists, *viaPrefix) {
	blocks := snapshot.blocks
	cut := max(len(blocks)-1, 0)
	if pre == nil || pre.clients != clients || pre.n > cut || pre.n > 0 && blocks[pre.n-1] != pre.last {
		pre = &viaPrefix{clients: clients, counted: map[string]viaAcc{}, lists: noVias()}
	} else if pre.n > 0 {
		viaFolds++
	}
	if pre.lists == nil { // kept side by side while nobody asked
		pre = &viaPrefix{n: pre.n, last: pre.last, clients: clients, counted: pre.counted, lists: listedVias(noVias(), pre.counted)}
	}
	keep := keptStrings{}
	next := pre
	if pre.n < cut {
		own := map[string]viaAcc{}
		countVias(blocks[pre.n:cut], time.Time{}, renames, pre.counted, own, keep)
		next = &viaPrefix{n: cut, last: blocks[cut-1], clients: clients, counted: maps.Clone(pre.counted), lists: listedVias(pre.lists, own)}
		maps.Copy(next.counted, own)
	}
	tail := map[string]viaAcc{}
	countVias(blocks[cut:], time.Time{}, renames, next.counted, tail, keep)
	return namedVias(listedVias(next.lists, tail)), next
}
