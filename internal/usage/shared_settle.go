package usage

// One account read on several computers (plugins#1835). A plugin that
// lists its account's calls made outside magpie (auth.calls: Cursor's)
// lists the account's every call on each computer signed in to it, so each
// computer writes the call to its own log as a reported call, under one
// rid (<plugin id>:<vendor id>), and shares it with the others; so does a
// client that reports one call to two computers (#1874). The other
// computers' kept days are settled so each rid counts once, for every
// reader of them alike (the Usage list and totals, the Overview, a
// computer's own view, a key's spend):
//
//   - this computer's own row of it counts when it has one: its log is
//     never rewritten, so every other copy is held back;
//   - a call a computer's gateway served itself through the plugin
//     (SharedDay.Served, this computer's own included) counts by that
//     gateway row: every reported copy is held back;
//   - otherwise the largest copy counts, by cost, then tokens: a vendor
//     lists a call before it ends, and a copy read then is smaller. Ties go
//     to the smaller computer id, so every computer counts the same copy.
//
// A copy held back moves from the kept day's calls to its held, in the
// file itself, so whatever reads the calls reads it once; it moves back
// when what counted it is gone (a day dropped). A day brought in again
// from the server comes whole and is settled again. Only reported calls
// are looked at: the gateway's and the session files' are each made on
// one computer.

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// keptDay is another computer's day as it is kept here: its calls, less
// the reported copies counted from elsewhere, which are in Held.
type keptDay struct {
	SharedDay
	Held []SharedCall `json:"held,omitempty"`
}

// settleMu holds the kept days still while they are written, dropped or
// settled, and guards settled.
var settleMu sync.Mutex

// settled is what each kept day holds of reported calls, by its file, as
// last read: a day unchanged (size and time written) isn't read again.
var settled struct {
	files map[string]*keptIndex
}

type keptIndex struct {
	size int64
	mod  time.Time
	// copies are the day's reported calls by rid: how large each is and
	// whether it is among the calls (counted) or held
	copies map[string]keptCopy
	// twice is a rid the day has more than once among its calls
	twice  bool
	served []string
}

type keptCopy struct {
	cost    float64
	tokens  int64
	counted bool
}

func readKept(p string) (keptDay, bool) {
	var d keptDay
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return d, false
	}
	return d, true
}

func reportedCopy(c SharedCall) bool { return c.Source == SourceReported && c.RequestID != "" }

func copyOf(c SharedCall, counted bool) keptCopy {
	k := keptCopy{tokens: int64(c.Input) + int64(c.Output) + int64(c.CacheRead) + int64(c.CacheWrite), counted: counted}
	if c.OwnCost != nil {
		k.cost = *c.OwnCost
	}
	return k
}

func indexKept(d keptDay) *keptIndex {
	k := &keptIndex{copies: map[string]keptCopy{}, served: d.Served}
	for _, c := range d.Calls {
		if !reportedCopy(c) {
			continue
		}
		if _, ok := k.copies[c.RequestID]; ok {
			k.twice = true
			continue
		}
		k.copies[c.RequestID] = copyOf(c, true)
	}
	for _, c := range d.Held {
		if reportedCopy(c) {
			if _, ok := k.copies[c.RequestID]; !ok {
				k.copies[c.RequestID] = copyOf(c, false)
			}
		}
	}
	return k
}

// readSettled reads the kept days that changed since the last look into
// settled. Called with settleMu held.
func readSettled() {
	srcs, _ := sharedSources(time.Time{})
	next := make(map[string]*keptIndex, len(srcs))
	for _, s := range srcs {
		if k := settled.files[s.path]; k != nil && k.size == s.size && k.mod.Equal(s.mod) {
			next[s.path] = k
			continue
		}
		d, ok := readKept(s.path)
		if !ok {
			continue
		}
		k := indexKept(d)
		k.size, k.mod = s.size, s.mod
		next[s.path] = k
	}
	settled.files = next
}

// larger is whether copy a (in file pa) counts before b (in pb): the
// later snapshot, then the smaller computer id (pa and pb are
// usage-others/<id>/<day>.json, or usage-remote's).
func larger(a keptCopy, pa string, b keptCopy, pb string) bool {
	if a.cost != b.cost {
		return a.cost > b.cost
	}
	if a.tokens != b.tokens {
		return a.tokens > b.tokens
	}
	return cmp.Or(cmp.Compare(filepath.Base(filepath.Dir(pa)), filepath.Base(filepath.Dir(pb))), cmp.Compare(pa, pb)) < 0
}

// SettleShared counts each reported call of the other computers' kept
// days once, as the head of this file says. A log that can't be read
// leaves the days as they are: what it holds is unknown.
func SettleShared() {
	settleMu.Lock()
	defer settleMu.Unlock()
	readSettled()
	if len(settled.files) == 0 {
		return
	}
	paths := make([]string, 0, len(settled.files))
	rids := map[string]bool{}
	served := ownServed()
	for p, k := range settled.files {
		paths = append(paths, p)
		for rid := range k.copies {
			rids[rid] = true
		}
		for _, rid := range k.served {
			served[rid] = true
		}
	}
	slices.Sort(paths)
	own, ok := reportedHas(rids)
	if !ok {
		return
	}
	best := map[string]string{} // rid → the file whose copy counts
	for _, p := range paths {
		for rid, c := range settled.files[p].copies {
			if own[rid] || served[rid] {
				continue
			}
			if b, had := best[rid]; !had || larger(c, p, settled.files[b].copies[rid], b) {
				best[rid] = p
			}
		}
	}
	for _, p := range paths {
		k := settled.files[p]
		change := k.twice
		for rid, c := range k.copies {
			if c.counted != (best[rid] == p) {
				change = true
				break
			}
		}
		if change {
			rewriteKept(p, func(rid string) bool { return best[rid] == p })
		}
	}
}

// rewriteKept writes the kept day at p again with the reported copies
// counts says count among its calls and the rest held. Called with
// settleMu held.
func rewriteKept(p string, counts func(rid string) bool) {
	d, ok := readKept(p)
	if !ok {
		return
	}
	var calls, held []SharedCall
	in := map[string]bool{}
	for _, c := range append(slices.Clone(d.Calls), d.Held...) {
		if reportedCopy(c) {
			// a copy counts once, the one among the calls first
			if in[c.RequestID] || !counts(c.RequestID) {
				held = append(held, c)
				continue
			}
			in[c.RequestID] = true
		}
		calls = append(calls, c)
	}
	byTime := func(s []SharedCall) {
		sort.SliceStable(s, func(i, j int) bool { return s[i].Time.Before(s[j].Time) })
	}
	byTime(calls)
	byTime(held)
	if calls == nil {
		calls = []SharedCall{}
	}
	d.Calls, d.Held = calls, held
	b, err := json.Marshal(d)
	if err != nil || edit.WriteAtomic(p, b) != nil {
		return
	}
	os.Chmod(p, 0o600)
	if fi, err := os.Stat(p); err == nil {
		k := indexKept(d)
		k.size, k.mod = fi.Size(), fi.ModTime()
		settled.files[p] = k
	}
}

// reportedHas is which of rids this computer's log has as reported calls,
// and false when the log can't be read.
func reportedHas(rids map[string]bool) (map[string]bool, bool) {
	reported.ingest.Lock()
	defer reported.ingest.Unlock()
	if err := catchUpReported(Path()); err != nil {
		return nil, false
	}
	out := map[string]bool{}
	for rid := range rids {
		if reported.rids[rid] {
			out[rid] = true
		}
	}
	return out, true
}

// othersServed are the rids the other computers' gateways served
// themselves, as their kept days say (SharedDay.Served).
func othersServed() map[string]bool {
	settleMu.Lock()
	defer settleMu.Unlock()
	readSettled()
	out := map[string]bool{}
	for _, k := range settled.files {
		for _, rid := range k.served {
			out[rid] = true
		}
	}
	return out
}
