package usage

// Which accounts' calls each block of the log holds, so a pass over the
// log for the account cards' windows (WithWindowHolds) reads only the
// blocks with a call one of those windows may count.

import (
	"math"
	"sync"
	"time"
	"unique"

	"github.com/yetone/magpie/internal/provider"
)

// caller is who a logged call went out as: its provider, by the id the log
// gives it, and its account, or its key's name when it has none.
type caller struct{ provider, who string }

// callerOf is r's caller, as WithWindowHolds matches a call to a card: a
// plan's card is on its key, named as the ledger names it (#3747), and a
// call on a key names no account (#557).
func callerOf(r *Record) caller {
	who := r.Account()
	if who == "" {
		who = r.ProviderKeyName
	}
	return caller{r.Provider, who}
}

// callTimes is the time from the first of some calls to the last, both in
// it, in Unix nanoseconds.
type callTimes struct{ first, last int64 }

func (t callTimes) with(o callTimes) callTimes {
	return callTimes{min(t.first, o.first), max(t.last, o.last)}
}
func (t callTimes) meets(o callTimes) bool { return t.first <= o.last && o.first <= t.last }

// callTimesFrom is start to end, a zero one having no bound.
func callTimesFrom(start, end time.Time) callTimes {
	t := callTimes{math.MinInt64, math.MaxInt64}
	if !start.IsZero() {
		t.first = start.UnixNano()
	}
	if !end.IsZero() {
		t.last = end.UnixNano()
	}
	return t
}

// callerIn is one caller in a block, and when its calls in it were.
type callerIn struct {
	unique.Handle[caller]
	callTimes
}

// blockCallers are the callers of each packed block's calls, by the
// block's serial: a packed block isn't written again, and one packed anew
// (the log's last) has another serial. A card's windows are asked for once
// a minute while Routing or Providers is in sight, and every 1.5s while a
// vendor is read: each ask decoded a month's blocks and made every call in
// them a Record, 0.6% of which any window counted. ~24 bytes a caller.
var blockCallers callersByBlock

type callersByBlock struct {
	sync.Mutex
	m map[uint64][]callerIn
}

func (b *callersByBlock) of(c *rowChunk) ([]callerIn, bool) {
	if c.serial == 0 || len(c.Archive) == 0 {
		return nil, false
	}
	b.Lock()
	defer b.Unlock()
	in, ok := b.m[c.serial]
	return in, ok
}

// learn keeps the callers of packed, open being its rows. callers are who
// each of open's shapes is; a call no window counts (neverHeld) is left out.
func (b *callersByBlock) learn(packed, open *rowChunk, callers []unique.Handle[caller]) {
	if packed.serial == 0 || len(packed.Archive) == 0 || len(open.Rows) != packed.Count {
		return // not to be read again by, or not read whole
	}
	var in []callerIn
	at := map[unique.Handle[caller]]int{}
	for i := range open.Rows {
		p := &open.Rows[i]
		if open.neverHeld(p) {
			continue
		}
		who, when := callers[p.Shape], callTimes{p.at, p.at}
		k, ok := at[who]
		if !ok {
			at[who] = len(in)
			in = append(in, callerIn{who, when})
			continue
		}
		in[k].callTimes = in[k].with(when)
	}
	b.Lock()
	defer b.Unlock()
	if b.m == nil {
		b.m = map[uint64][]callerIn{}
	}
	b.m[packed.serial] = in
}

// prune lets go of the blocks that aren't among blocks, the log's now,
// once as many are kept as would be of two such logs.
func (b *callersByBlock) prune(blocks []*rowChunk) {
	b.Lock()
	defer b.Unlock()
	if len(b.m) <= 2*len(blocks)+64 {
		return
	}
	kept := make(map[uint64][]callerIn, len(blocks))
	for _, c := range blocks {
		if in, ok := b.m[c.serial]; ok {
			kept[c.serial] = in
		}
	}
	b.m = kept
}

// neverHeld says p is a call no card's window counts: refused before it
// went out, told by an app (IsReported), or without a token.
func (c *rowChunk) neverHeld(p *packedRow) bool {
	return p.Flags&4 != 0 || c.text(p, 1) == 0 && p.Status >= 400 ||
		int(p.Tokens[0])+int(p.Tokens[1]) == 0 || c.Strings[c.text(p, rowCallSource)] == SourceReported
}

// The Text slots of what tells a row's caller, and its source (rowText)
const (
	rowProvider        = 1
	rowHost            = 2
	rowCallSource      = 16
	rowProviderKeyName = 19
	rowProviderAccount = 24
)

// callersOf are who the calls of each of c's shapes went out as, in into.
func (c *rowChunk) callersOf(into []unique.Handle[caller]) []unique.Handle[caller] {
	into = into[:0]
	for i := range c.Shapes {
		t := &c.Shapes[i]
		into = append(into, unique.Make(callerOf(&Record{
			Provider: c.Strings[t[rowProvider]], Host: c.Strings[t[rowHost]],
			ProviderKeyName: c.Strings[t[rowProviderKeyName]], ProviderAccount: c.Strings[t[rowProviderAccount]],
		})))
	}
	return into
}

// wantedCallers are the accounts some cards' windows count the calls of,
// and when: every call a window counts is wanted, one that is wanted may
// be counted by none.
type wantedCallers struct {
	renamed provider.Renames
	same    map[string]string
	// accts are by the card's account key (acctKeys); sole by provider,
	// whatever the call's account (spendPlan.sole)
	accts, sole map[string]callTimes
	keys        acctKeys
	// asked is each caller's answer (of)
	asked map[unique.Handle[caller]]wantedTimes
}

type wantedTimes struct {
	callTimes
	ok bool
}

func wantCallers(renamed provider.Renames, same map[string]string) *wantedCallers {
	return &wantedCallers{renamed: renamed, same: same, accts: map[string]callTimes{}, sole: map[string]callTimes{},
		asked: map[unique.Handle[caller]]wantedTimes{}}
}

func widen(m map[string]callTimes, key string, t callTimes) {
	if was, ok := m[key]; ok {
		t = t.with(was)
	}
	m[key] = t
}

// holds wants what windowHolds reads for the windows of h: an account's
// calls in each window, and in each dry run that meets one, where a call
// says how the run's were paid.
func (w *wantedCallers) holds(h heldWindows, dry map[string][]dryRun) {
	for acct, slots := range h.byAccount {
		for _, s := range slots {
			in := callTimesFrom(h.want[s].start, h.want[s].end)
			widen(w.accts, acct, in)
			for _, d := range dry[acct] {
				if run := callTimesFrom(d.lastLeft, d.refilled); run.meets(in) {
					widen(w.accts, acct, run)
				}
			}
		}
	}
}

// spends wants what p.see takes.
func (w *wantedCallers) spends(p *spendPlan) {
	for acct, ss := range p.byAcct {
		for _, s := range ss {
			widen(w.accts, acct, callTimesFrom(s.pts[0].At, s.pts[len(s.pts)-1].At))
		}
	}
	for pid := range p.sole {
		if t, ok := w.accts[pid+"\x00"]; ok {
			widen(w.sole, pid, t)
		}
	}
}

// of is when c's calls are wanted, if at all: as any provider its own may
// have been given to since (Renames.Own goes by the call's time).
func (w *wantedCallers) of(c unique.Handle[caller]) wantedTimes {
	if t, ok := w.asked[c]; ok {
		return t
	}
	var t wantedTimes
	add := func(o callTimes, ok bool) {
		switch {
		case !ok:
		case !t.ok:
			t = wantedTimes{o, true}
		default:
			t.callTimes = t.with(o)
		}
	}
	v := c.Value()
	for _, pid := range w.renamed.Owners(v.provider) {
		acct := w.keys.of(pid, v.who)
		if to, ok := w.same[acct]; ok {
			acct = to
		}
		at, ok := w.accts[acct]
		add(at, ok)
		at, ok = w.sole[pid]
		add(at, ok)
	}
	w.asked[c] = t
	return t
}

// anyOf says a call of in may be wanted.
func (w *wantedCallers) anyOf(in []callerIn) bool {
	for i := range in {
		if t := w.of(in[i].Handle); t.ok && t.meets(in[i].callTimes) {
			return true
		}
	}
	return false
}

// callersDecoding, in tests, is told each block visitCallers decodes.
var callersDecoding func(*rowChunk)

// visitCallers is visit for the calls w wants, in the same order: a block
// with none is passed over, and in the others the calls that aren't are
// never made a Record.
func (s *logSnapshot) visitCallers(since time.Time, w *wantedCallers, fn func(Record)) {
	if len(w.accts) == 0 {
		return
	}
	rows := chunkRows{}
	defer rows.release()
	var callers []unique.Handle[caller]
	var wanted []wantedTimes
	for _, packed := range s.blocks {
		if !since.IsZero() && packed.Latest.Before(since) {
			continue
		}
		in, known := blockCallers.of(packed)
		if known && !w.anyOf(in) {
			continue
		}
		if callersDecoding != nil {
			callersDecoding(packed)
		}
		c := rows.of(packed)
		callers = c.callersOf(callers)
		if !known {
			blockCallers.learn(packed, c, callers)
		}
		wanted = wanted[:0]
		for _, who := range callers {
			wanted = append(wanted, w.of(who))
		}
		for i := range c.Rows {
			p := &c.Rows[i]
			if t := &wanted[p.Shape]; !t.ok || p.at < t.first || p.at > t.last || c.neverHeld(p) || p.Time().Before(since) {
				continue
			}
			fn(c.row(i).Record)
		}
	}
	blockCallers.prune(s.blocks)
}
