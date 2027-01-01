package usage

import (
	"fmt"
	"reflect"
	"runtime"
	"sort"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
)

// directFixture is rows across 120 days: agents, models, sessions,
// accounts, measured speeds, rejected calls and the gateway's rows, with
// costs a binary fraction can hold, so a sum is the same in any order.
func directFixture(now time.Time, n int) []Row {
	rows := make([]Row, 0, n)
	for i := range n {
		var r Row
		r.Source = "log"
		if i%11 == 0 {
			r.Source = "gateway"
		}
		r.Time = now.Add(-time.Duration(i) * 57 * time.Minute)
		r.Agent = []string{"codex", "claude", "gemini"}[i%3]
		r.Provider = []string{"openai", "anthropic", ""}[i%3]
		r.Model = fmt.Sprintf("m%d", i%5)
		r.Session = fmt.Sprintf("s%d", i%37)
		r.Input, r.Output, r.CacheRead = 100+i, 10+i%50, i%13
		if i%4 == 0 {
			r.TTFT, r.Millis, r.FirstText, r.Output = 300, 2300+int64(i%9)*100, 300, 400+i%100
		}
		if i%17 == 0 {
			r.Provider, r.Status = "", 429
		}
		r.Priced, r.Cost = true, float64(i%7)*0.25
		rows = append(rows, r)
	}
	return rows
}

// mergeDirect read its rows twice, all of them made first: now it reads
// them once, as they come, and All's timeline from per-day sums. The
// summary is the same as the old way's, for every kind of period and a
// gateway summary that starts before or after the agents' first call.
func TestMergeDirectEachSumsAsBefore(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	rows := directFixture(now, 3000)
	for _, p := range []Period{Today, Week, Month, All} {
		for _, first := range []time.Time{{}, now.AddDate(0, 0, -3), now.AddDate(0, 0, -200)} {
			var gw Summary
			if !first.IsZero() {
				gw = mergeDirect(Summary{}, p, now, []Row{{Record: Record{Time: first, Agent: "codex", Provider: "openai", Model: "m9", Input: 5}, Source: "log", Priced: true, Cost: 0.5}}, 100)
				if len(gw.Agents) > 0 {
					gw.Agents[0].ID = "gw"
				}
			}
			want := oldMergeDirect(cloneSummary(gw), p, now, rows, 100)
			got := mergeDirect(cloneSummary(gw), p, now, rows, 100)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s, gateway from %v: summary differs\n got %+v\nwant %+v", p, first, got.Totals, want.Totals)
				for i := range min(len(got.Series), len(want.Series)) {
					if !reflect.DeepEqual(got.Series[i], want.Series[i]) {
						t.Errorf("  point %d: got %+v\n  want %+v", i, got.Series[i], want.Series[i])
						break
					}
				}
			}
			// in chunks of any size
			chunked := mergeDirectEach(cloneSummary(gw), p, now, func(yield func([]Row)) {
				for lo := 0; lo < len(rows); lo += 97 {
					yield(rows[lo:min(lo+97, len(rows))])
				}
			}, 100)
			if !reflect.DeepEqual(chunked, want) {
				t.Errorf("%s, gateway from %v: chunked summary differs", p, first)
			}
		}
	}
}

// directLedgerEach's rows are ledgerMatched's for the whole lot, the
// matched calls, actors and compactions kept by their own call.
func TestDirectLedgerEachRowsAsOne(t *testing.T) {
	defer func(n int) { directChunk = n }(directChunk)
	directChunk = 64
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	since, until := now.AddDate(0, 0, -30), now.Add(time.Hour)
	logs, matched, actors, compactions := directCalls(now, 1000)
	var other SharedCall
	other.Time, other.Agent, other.Model, other.Source = now, "claude", "m1", "log"
	want, _, _, _ := ledgerMatched(since, until, Filter{}, nil, logs, []SharedCall{other}, matched, nil, actors, compactions)
	var got []Row
	chunks := 0
	directLedgerEach(since, until, logs, []SharedCall{other}, matched, actors, compactions, func(rows []Row) {
		chunks++
		got = append(got, rows...)
	})
	sort.SliceStable(got, func(i, j int) bool { return got[i].Time.After(got[j].Time) })
	// 667 calls the gateway didn't see, 64 rows a chunk
	if chunks != 11 {
		t.Errorf("%d chunks of 64 rows for 667 unmatched calls", chunks)
	}
	if len(got) != len(want) || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %d rows, want %d, or they differ", len(got), len(want))
	}
}

func directCalls(now time.Time, n int) ([]sessions.Call, map[int]bool, map[int]string, map[int]*bool) {
	logs := make([]sessions.Call, n)
	matched, actors, compactions := map[int]bool{}, map[int]string{}, map[int]*bool{}
	yes := true
	for i := range logs {
		logs[i] = sessions.Call{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Session: fmt.Sprint("s", i%9), ThreadID: "t", Model: "gpt-6"}
		logs[i].Input = 10 + i
		if i%3 == 0 {
			matched[i] = true
		}
		if i%50 == 7 {
			actors[i] = "actor"
		}
		if i%100 == 9 {
			compactions[i] = &yes
		}
	}
	return logs, matched, actors, compactions
}

// A Month page's first read made a Row for every call of the month the
// gateway didn't see before summing any: ~536MB live at once on a test
// Mac's history, half the read's peak. directLedgerEach makes a chunk's
// rows at a time, and none outlives its chunk.
func TestDirectLedgerEachHoldsAChunk(t *testing.T) {
	if raceOn {
		t.Skip("allocation bound")
	}
	defer func(n int) { directChunk = n }(directChunk)
	directChunk = 512
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	const n = 40000
	logs, _, _, _ := directCalls(now, n)
	var base, m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&base)
	var most uint64
	rows := 0
	directLedgerEach(now.AddDate(0, 0, -60), time.Time{}, logs, nil, nil, nil, nil, func(c []Row) {
		rows += len(c)
		if len(c) == 0 {
			return
		}
		runtime.GC()
		runtime.ReadMemStats(&m)
		if m.HeapAlloc > base.HeapAlloc {
			most = max(most, m.HeapAlloc-base.HeapAlloc)
		}
		runtime.KeepAlive(c) // a caller sums the chunk after this
	})
	runtime.KeepAlive(logs)
	all := uint64(n) * uint64(unsafe.Sizeof(Row{}))
	if rows != n {
		t.Fatalf("%d rows of %d calls", rows, n)
	}
	if most > all/8 {
		t.Fatalf("%d bytes live while summing %d calls' rows; all of them are %d", most, n, all)
	}
}

// Direct's sums count each row once and add it to its groups', their
// Rates in place: the summary is what each group's addRow of the row made.
func TestDirectEachSumsAsBefore(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	rows := directFixture(now, 3000)
	each := func(yield func([]Row)) {
		for lo := 0; lo < len(rows); lo += 97 {
			yield(rows[lo:min(lo+97, len(rows))])
		}
	}
	for _, p := range []Period{Today, Week, Month, All} {
		want := oldDirectEach(p, now, each)
		if got := directEach(p, now, each); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: summary differs\n got %+v\nwant %+v", p, got.Totals, want.Totals)
		}
		if p == All && (want.Totals.Rates == nil || len(want.Totals.Rates.Speed) < 2) {
			t.Fatal("the fixture's rows have no speeds to count")
		}
	}
}

// Each group a row is in counted it again, and made the group a new Rates
// with its histograms copied, for every row: ~0.8GB on an All page's first
// read on a test Mac's history. The row is counted once, and its Rates go
// in each sum in place.
func TestMergeDirectCountsARowOnce(t *testing.T) {
	if raceOn {
		t.Skip("allocation bound")
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	rows := directFixture(now, 20000)
	for i := range rows {
		rows[i].Source = "log"
		rows[i].TTFT, rows[i].Millis, rows[i].FirstText = 300, 2300+int64(i%97)*37, 300
		rows[i].Output = 400 + i%500
	}
	mergeDirect(Summary{}, All, now, rows[:500], 100) // warm what is read once
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	s := mergeDirect(Summary{}, All, now, rows, 100)
	runtime.ReadMemStats(&after)
	if s.Calls == 0 || s.Rates == nil || len(s.Rates.Speed) < 50 {
		t.Fatalf("%d calls, rates %v: the fixture is not what the test is about", s.Calls, s.Rates)
	}
	made := after.TotalAlloc - before.TotalAlloc
	// each group's addRow made ~3KB a row here, once each ~140 bytes
	if made > uint64(len(rows))*750 {
		t.Fatalf("%d bytes made for %d rows, %d speed bins", made, len(rows), len(s.Rates.Speed))
	}
}

func oldDirectEach(p Period, now time.Time, each func(yield func([]Row))) Summary {
	s := Summary{Period: p, Since: p.Since(now), Bucket: "day", Agents: []Group{}, Models: []Group{}, ProviderKeys: []Group{}, Accounts: []Group{}, CallerKeys: []Group{}, Sessions: []Group{}, Series: []Point{}}
	s.Period = p.shown()
	until := p.Until(now)
	agents, models, accounts, sessions := map[string]*Group{}, map[string]*Group{}, map[string]*Group{}, map[string]*Group{}
	put := func(m map[string]*Group, k string, g Group, r Row) {
		if m[k] == nil {
			m[k] = &g
		}
		m[k].addRow(r)
	}
	alias := provider.UsageAlias() // each row priced by its own id already
	each(func(rows []Row) {
		for _, r := range rows {
			if r.Source != "log" || r.IsRejected() || r.Time.Before(s.Since) || after(until, r.Time) {
				continue
			}
			s.Totals.addRow(r)
			id := ReportedAs(r.Agent)
			put(agents, id, Group{ID: id}, r)
			if a := agents[id]; r.Time.After(a.Last) {
				a.Last = r.Time
			}
			key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
			put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, r)
			if who := r.Account(); who != "" {
				put(accounts, r.Provider+"@"+who, Group{ID: r.Provider + "@" + who, Provider: r.Provider, Account: who}, r)
			}
			if r.Session != "" {
				put(sessions, id+"|"+r.Session, Group{ID: r.Session, Agent: id}, r)
			}
		}
	})
	list := func(m map[string]*Group) []Group {
		gs := []Group{}
		for _, g := range m {
			gs = append(gs, *g)
		}
		sort.SliceStable(gs, func(i, j int) bool {
			if a, b := gs[i].Tokens(), gs[j].Tokens(); a != b {
				return a > b
			}
			if gs[i].Calls != gs[j].Calls {
				return gs[i].Calls > gs[j].Calls
			}
			return gs[i].ID < gs[j].ID
		})
		return gs
	}
	s.Agents, s.Models, s.Accounts, s.Sessions = list(agents), list(models), list(accounts), list(sessions)
	s.SessionCount = len(s.Sessions)
	return s
}

// ownCallsIn drops the calls through the gateway in the caller's own
// slice, making none, and keeps what ownCalls keeps, in its order.
func TestOwnCallsInPlace(t *testing.T) {
	mk := func() []sessions.Call {
		cs := make([]sessions.Call, 200)
		for i := range cs {
			cs[i] = sessions.Call{Agent: "claude", Model: "claude-opus-5", Session: fmt.Sprint("s", i)}
			switch i % 7 {
			case 2:
				cs[i].Model = "magpie/group/fast"
			case 5:
				cs[i].Requested = "claude-magpie-0123456789"
			}
		}
		return cs
	}
	want := ownCalls(mk())
	if len(want) == 200 {
		t.Fatal("the fixture has no call through the gateway")
	}
	cs := mk()
	got := ownCallsIn(cs)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %d calls, want %d, or they differ", len(got), len(want))
	}
	if len(got) > 0 && &got[0] != &cs[0] {
		t.Fatal("ownCallsIn made another slice")
	}
	for i := len(got); i < len(cs); i++ {
		if cs[i] != (sessions.Call{}) {
			t.Fatalf("call %d left past the kept ones holds %+v", i, cs[i])
		}
	}
	if a := testenv.AllocsPerRun(20, func() { got = ownCallsIn(got) }); a > 0 || len(got) != len(want) {
		t.Fatalf("%v allocations reading %d calls again", a, len(got))
	}
}

// oldMergeDirect is mergeDirect as it was, two passes over rows made first.
func oldMergeDirect(gw Summary, p Period, now time.Time, rows []Row, n int) Summary {
	from, until := p.Since(now), p.Until(now)
	// the rows are read where they lie: a copy of those in the period was
	// as large as the whole history on All, at every poll
	merged := func(r *Row) bool {
		return r.Source == "log" && !r.IsRejected() && !r.Time.Before(from) && !after(until, r.Time)
	}
	var firstDirect time.Time
	some := false
	for i := range rows {
		if r := &rows[i]; merged(r) {
			some = true
			if firstDirect.IsZero() || r.Time.Before(firstDirect) {
				firstDirect = r.Time
			}
		}
	}
	if !some {
		return gw
	}

	s := cloneSummary(gw)
	if p.shown() == All && !firstDirect.IsZero() && (s.Calls == 0 || firstDirect.In(now.Location()).Before(s.Since)) {
		since, bucket, pts := timeline(All, now, firstDirect)
		for _, pt := range s.Series {
			if pt.Calls == 0 {
				continue
			}
			if i := bucketIndex(bucket, since, pt.Time.In(now.Location())); i >= 0 && i < len(pts) {
				pts[i].Totals.Plus(pt.Totals)
			}
		}
		s.Since, s.Bucket, s.Series = since, bucket, pts
	}

	agents := make(map[string]*Group, len(s.Agents))
	for _, g := range s.Agents {
		cp := g
		agents[cp.ID] = &cp
	}
	models := make(map[string]*Group, len(s.Models))
	for _, g := range s.Models {
		cp := g
		models[cp.ID] = &cp
	}
	accounts := make(map[string]*Group, len(s.Accounts))
	for _, g := range s.Accounts {
		cp := g
		accounts[cp.ID] = &cp
	}
	sessions := make(map[string]*Group, len(s.Sessions))
	for _, g := range s.Sessions {
		cp := g
		sessions[cp.Agent+"|"+cp.ID] = &cp
	}
	// a Group is made only for a key not seen yet: taking g's address made
	// one on the heap for every row and every list
	put := func(m map[string]*Group, k string, g Group, r Row) bool {
		p := m[k]
		added := p == nil
		if added {
			p = new(Group)
			*p = g
			m[k] = p
		}
		p.addRow(r)
		return added
	}

	alias := provider.UsageAlias()
	extraSessions := 0
	// the account and session keys are built in kb and looked up as they are
	// (m[string(kb)] makes no string); one is kept only for a new key
	var kb []byte
	putKey := func(m map[string]*Group, a string, sep byte, b string, r *Row, g Group) bool {
		kb = append(append(append(kb[:0], a...), sep), b...)
		p := m[string(kb)]
		added := p == nil
		if added {
			k := string(kb)
			if g.ID == "" {
				g.ID = k
			}
			p = new(Group)
			*p = g
			m[k] = p
		}
		p.addRow(*r)
		return added
	}
	for k := range rows {
		if !merged(&rows[k]) {
			continue
		}
		r := rows[k]
		s.Totals.addRow(r)
		t := r.Time.In(now.Location())
		if i := bucketIndex(s.Bucket, s.Since, t); i >= 0 && i < len(s.Series) {
			s.Series[i].Totals.addRow(r)
		}
		id := ReportedAs(r.Agent)
		put(agents, id, Group{ID: id}, r)
		if a := agents[id]; r.Time.After(a.Last) {
			a.Last = r.Time
		}
		key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
		put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, r)
		if who := r.Account(); who != "" {
			putKey(accounts, r.Provider, '@', who, &r, Group{Provider: r.Provider, Account: who})
		}
		if r.Session != "" {
			if putKey(sessions, id, '|', r.Session, &r, Group{ID: r.Session, Agent: id}) {
				extraSessions++
			}
		}
	}

	list := func(m map[string]*Group) []Group {
		gs := make([]Group, 0, len(m))
		for _, g := range m {
			gs = append(gs, *g)
		}
		sort.SliceStable(gs, func(i, j int) bool {
			if a, b := gs[i].Tokens(), gs[j].Tokens(); a != b {
				return a > b
			}
			if gs[i].Calls != gs[j].Calls {
				return gs[i].Calls > gs[j].Calls
			}
			return gs[i].ID < gs[j].ID
		})
		return gs
	}
	s.Agents, s.Models, s.Accounts, s.Sessions = list(agents), list(models), list(accounts), list(sessions)
	s.SessionCount += extraSessions
	return topOf(s, n)
}
