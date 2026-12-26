package usage

// What the feed reads again when something changed (#8752, saltbo: 2.1M
// calls in usage.jsonl and 2.8M ids in the feed). Each poll that came
// after a change read the whole ledger: every call of every session file,
// every gateway record, priced, matched and sorted, then an id and a
// version made of each. The heap stood at 5 to 14 GB and a core spiked
// each minute, for one new call.
//
// A row of the ledger is made of its own record and of what lies close
// to it in time: a gateway record and the session file's call it served
// end within seconds of each other, and a request lasts less than a day
// (ledgerOfAt reads the gateway a day before its period for that). So
// the rows from some moment on are read from what was written from a
// little before it on, as a period's ledger is. What the read is of
// (feedBase) is kept, and a read after a change finds the earliest time
// a change touches:
//
//   - the gateway's log: the blocks that aren't the last read's, record
//     by record from where they part (a continued snapshot keeps the
//     old blocks; only its last is made again);
//   - a session file that changed, came or went: the calls in it that
//     weren't there or aren't any more (feedPrint);
//   - another computer's day: two days before it, as sharedSources reads;
//   - a Codex thread's identity: the earliest row of that thread, and of
//     the threads under it.
//
// Rows from there on, less feedSkew, are read and journaled: the new,
// the mended, and those from then on that are no more. Anything else
// the ledger is read under (the names, prices, settings, clears: the
// request state's meta) changes rows of any time, and is read whole, as
// is the first read after a start.

import (
	"cmp"
	"hash/fnv"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

const (
	// feedSkew: the rows read again begin this much before the earliest
	// change, for a call whose file and record disagree on the time
	feedSkew = 5 * time.Minute
	// feedMargin: what those rows are read from begins this much before
	// them, so a row at the edge is matched as the whole ledger matches it
	feedMargin = 10 * time.Minute
)

// feedAll and feedNone are times no row is before and after: rows of the
// whole ledger, and no rows.
const (
	feedAll  = math.MinInt64
	feedNone = math.MaxInt64
)

// feedBase is what the feed's last read was of.
type feedBase struct {
	root, meta string
	snapshot   *logSnapshot
	sources    map[string]*sessions.CallSource
	days       map[string]sharedSource
	ids        map[string]sessions.CodexIdentity
	// prints are each session file's calls (feedPrint), by its path. A
	// file with none is here with none; one missing (a month file of
	// calls kept after their file went, which the whole ledger's read
	// doesn't name) is unknown.
	prints map[string][]feedPrint
	// actors are the earliest row of each Codex thread, unix nanoseconds
	actors map[string]int64
}

// feedPrint is one call of a session file: when it was, and a hash of
// all it says. A file's prints are sorted, so two reads of it are told
// apart as sets: a call mended in place, one added anywhere, one gone.
type feedPrint struct {
	t int64
	h uint64
}

func cmpPrint(a, b feedPrint) int {
	if c := cmp.Compare(a.h, b.h); c != 0 {
		return c
	}
	return cmp.Compare(a.t, b.t)
}

// feedPrintsOf is the prints of calls, sorted.
func feedPrintsOf(calls []sessions.Call) []feedPrint {
	out := make([]feedPrint, len(calls))
	for i := range calls {
		out[i] = feedPrint{calls[i].Time.UnixNano(), callPrint(&calls[i])}
	}
	slices.SortFunc(out, cmpPrint)
	return out
}

// feedDiffer is the earliest time of a print in one of old and now and
// not in the other, feedNone when they are the same.
func feedDiffer(old, now []feedPrint) int64 {
	least := int64(feedNone)
	i, j := 0, 0
	for i < len(old) || j < len(now) {
		switch {
		case j == len(now) || i < len(old) && cmpPrint(old[i], now[j]) < 0:
			least = min(least, old[i].t)
			i++
		case i == len(old) || cmpPrint(old[i], now[j]) > 0:
			least = min(least, now[j].t)
			j++
		default:
			i++
			j++
		}
	}
	return least
}

// callPrint hashes every field of c: a field added to Call or its Tokens
// is added here too (TestCallPrintHashesEveryField).
func callPrint(c *sessions.Call) uint64 {
	h := fnv.New64a()
	var b []byte
	s := func(x ...string) {
		for _, v := range x {
			b = append(b, v...)
			b = append(b, 0)
		}
	}
	n := func(x ...int64) {
		for _, v := range x {
			b = strconv.AppendInt(b, v, 36)
			b = append(b, 0)
		}
	}
	s(c.ResponseID, c.Agent, c.Session, c.ThreadID, c.Model, c.Requested, c.Effort, c.RequestID, c.Upstream, c.AccountID, c.UserID,
		c.Error, c.ErrorText, c.Cwd, c.File, c.Msg)
	n(c.Time.UnixNano(), int64(c.Input), int64(c.Output), int64(c.CacheRead), int64(c.CacheWrite), int64(c.CacheWrite1h),
		int64(c.Reasoning), c.TTFT, c.Millis, c.Compact, c.From, c.To)
	switch {
	case c.Credits != nil:
		s(strconv.FormatFloat(*c.Credits, 'g', -1, 64))
	default:
		s("-")
	}
	if c.Compaction {
		s("c")
	}
	h.Write(b)
	return h.Sum64()
}

// keptSource says s is a month file of calls kept after their files
// went (sessions' kept_calls.go): its calls name the file they were of.
func keptSource(s *sessions.CallSource) bool { return strings.HasPrefix(s.Key, "kept:") }

// feedBaseOf is the base of a read of the whole ledger from st, logs the
// session files' calls it read and rows what it read.
func feedBaseOf(st requestState, logs []sessions.Call, rows []Row) *feedBase {
	b := &feedBase{root: st.root, meta: st.meta, snapshot: st.snapshot, ids: st.codexIdentities,
		sources: make(map[string]*sessions.CallSource, len(st.sources)), days: map[string]sharedSource{},
		prints: make(map[string][]feedPrint, len(st.sources)), actors: map[string]int64{}}
	byFile := map[string][]sessions.Call{}
	for _, c := range logs {
		byFile[c.File] = append(byFile[c.File], c)
	}
	for _, s := range st.sources {
		b.sources[s.Path] = s
		if !keptSource(s) {
			b.prints[s.Path] = feedPrintsOf(byFile[s.Path])
		}
	}
	for _, d := range st.days {
		b.days[d.path] = d
	}
	b.noteActors(rows, feedAll)
	return b
}

// noteActors keeps the earliest row of each Codex thread among rows from
// from on.
func (b *feedBase) noteActors(rows []Row, from int64) {
	for i := range rows {
		r := &rows[i]
		if r.codexActor == "" {
			continue
		}
		t := r.Time.UnixNano()
		if t < from {
			continue
		}
		if old, ok := b.actors[r.codexActor]; !ok || t < old {
			b.actors[r.codexActor] = t
		}
	}
}

// feedChange is what changed since base: the earliest time a change
// touches (feedNone for none), and the prints of the session files read
// for it. whole says it can't be told, and the ledger is read whole.
type feedChange struct {
	since  int64
	prints map[string][]feedPrint
	whole  bool
}

// feedChanged finds what changed from base to st.
func feedChanged(base *feedBase, st requestState) feedChange {
	ch := feedChange{since: feedNone, prints: map[string][]feedPrint{}}
	if base == nil || base.root != st.root || base.meta != st.meta || base.snapshot == nil || st.snapshot == nil ||
		base.snapshot.path != st.snapshot.path {
		ch.whole = true
		return ch
	}
	note := func(t int64) { ch.since = min(ch.since, t) }
	// the gateway's log
	if base.snapshot != st.snapshot {
		old, now := base.snapshot.blocks, st.snapshot.blocks
		k := 0
		for k < len(old) && k < len(now) && old[k] == now[k] {
			k++
		}
		if k == 0 && len(old) > 0 {
			ch.whole = true // written again from its start
			return ch
		}
		var was, is []Record
		visitBlocks(old[k:], time.Time{}, func(r Record) { was = append(was, r) })
		visitBlocks(now[k:], time.Time{}, func(r Record) { is = append(is, r) })
		i := 0
		for i < len(was) && i < len(is) && reflect.DeepEqual(was[i], is[i]) {
			i++
		}
		for _, r := range was[i:] {
			note(r.Time.UnixNano())
		}
		for _, r := range is[i:] {
			note(r.Time.UnixNano())
		}
	}
	// the session files
	now := make(map[string]bool, len(st.sources))
	for _, s := range st.sources {
		now[s.Path] = true
		old, had := base.sources[s.Path]
		if had && old.Size == s.Size && old.Modified.Equal(s.Modified) && old.Key == s.Key {
			continue
		}
		was, known := base.prints[s.Path]
		if had && !known {
			ch.whole = true
			return ch
		}
		prints := feedPrintsOf(sessions.ReadCallSource(*s))
		ch.prints[s.Path] = prints
		note(feedDiffer(was, prints))
	}
	for path := range base.sources {
		if now[path] {
			continue
		}
		was, known := base.prints[path]
		if !known {
			ch.whole = true
			return ch
		}
		note(feedDiffer(was, nil))
	}
	// other computers' days
	day := func(d sharedSource) bool {
		at, err := time.Parse(time.DateOnly, d.day)
		if err != nil {
			return false
		}
		note(at.AddDate(0, 0, -2).UnixNano())
		return true
	}
	seen := make(map[string]bool, len(st.days))
	for _, d := range st.days {
		seen[d.path] = true
		if old, ok := base.days[d.path]; ok && old.size == d.size && old.mod.Equal(d.mod) {
			continue
		}
		if !day(d) {
			ch.whole = true
			return ch
		}
	}
	for path, d := range base.days {
		if !seen[path] && !day(d) {
			ch.whole = true
			return ch
		}
	}
	// Codex's thread identities
	changed := map[string]bool{}
	for k, v := range st.codexIdentities {
		if old, ok := base.ids[k]; !ok || old != v {
			changed[k] = true
		}
	}
	for k := range base.ids {
		if _, ok := st.codexIdentities[k]; !ok {
			changed[k] = true
		}
	}
	if len(changed) > 0 {
		touch := func(actor string) {
			if t, ok := base.actors[actor]; ok {
				note(t)
			}
		}
		for k := range changed {
			touch(k)
		}
		for _, ids := range []map[string]sessions.CodexIdentity{base.ids, st.codexIdentities} {
			for actor, id := range ids {
				if changed[id.ParentSession] {
					touch(actor)
				}
			}
		}
	}
	return ch
}

// moveTo makes base the base of st, its session files' prints ch's where
// they were read.
func (b *feedBase) moveTo(st requestState, ch feedChange) {
	b.snapshot, b.ids = st.snapshot, st.codexIdentities
	sources := make(map[string]*sessions.CallSource, len(st.sources))
	for _, s := range st.sources {
		sources[s.Path] = s
	}
	for path := range b.sources {
		if _, ok := sources[path]; !ok {
			delete(b.prints, path)
		}
	}
	for path, p := range ch.prints {
		b.prints[path] = p
	}
	b.sources = sources
	b.days = make(map[string]sharedSource, len(st.days))
	for _, d := range st.days {
		b.days[d.path] = d
	}
}
