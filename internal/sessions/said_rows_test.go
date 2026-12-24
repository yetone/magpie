package sessions

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// saidScans are where the reads of path start from now on.
func saidScans(t *testing.T, path string) func() []int64 {
	t.Helper()
	var mu sync.Mutex
	var from []int64
	scanHook = func(p string, off int64) {
		if p == path {
			mu.Lock()
			from = append(from, off)
			mu.Unlock()
		}
	}
	t.Cleanup(func() { scanHook = nil })
	return func() []int64 {
		mu.Lock()
		defer mu.Unlock()
		out := from
		from = nil
		return out
	}
}

// saidLong is a session of agent's with 5 MB a search has nothing to do
// with after each of the lines, and where each of them starts and ends.
func saidLong(t *testing.T, agent string, lines ...string) (saidSession, []saidSpan) {
	t.Helper()
	pad := `{"type":"progress","pad":"` + strings.Repeat("x", 1<<20) + `"}`
	var all []string
	var at []saidSpan
	n := int64(0)
	for _, l := range lines {
		at = append(at, saidSpan{n, n + int64(len(l)) + 1})
		all = append(all, l)
		n += int64(len(l)) + 1
		for range 5 {
			all = append(all, pad)
			n += int64(len(pad)) + 1
		}
	}
	return saidFile(t, t.TempDir(), agent, "long", time.Now(), all...), at
}

// A search reads the lines of a long session that the words are in, not
// its file from its start: one of 11 GB took ten seconds, for the four of
// its 22 rows that had them. What it finds is what reading it all finds.
func TestSaidReadsOnlyTheRowsWithTheWords(t *testing.T) {
	for agent, lines := range map[string][]string{
		"claude": {claudeSaid, claudeAsked, claudeTool, claudeSaid},
		"codex": {cxSaid("assistant", "The rainbow table lookup in auth.go skips the salt."), cxSaid("user", "Fix the login bug please"),
			`{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c1","arguments":"{\"command\":\"grep -r rainbow .\"}"}}`,
			cxSaid("assistant", "The rainbow table lookup in auth.go skips the salt.")},
	} {
		t.Run(agent, func(t *testing.T) {
			ss, at := saidLong(t, agent, lines...)
			x := saidTestIndex(t, func() []saidSession { return []saidSession{ss} })
			ctx := context.Background()
			if _, err := x.search(ctx, NeedleOf("nothing"), "", 10); err != nil {
				t.Fatal(err)
			}
			scans := saidScans(t, ss.path)
			for _, c := range []struct {
				words string
				from  []int64 // the first row with a hit that was said is the last read
			}{
				{"login", []int64{at[1].lo}},
				{"grep rainbow", []int64{at[2].lo}},
				{"salt", []int64{at[0].lo}},
				{"login salt", nil}, // never in one part
			} {
				needle := NeedleOf(c.words)
				f, err := x.search(ctx, needle, "", 10)
				if err != nil {
					t.Fatal(err)
				}
				if got := scans(); !slices.Equal(got, c.from) {
					t.Errorf("%s: read from %v, want %v", c.words, got, c.from)
				}
				want, ok, err := searchSession(ctx, Session{Agent: agent, Path: ss.path}, needle, false)
				if err != nil {
					t.Fatal(err)
				}
				if ok != (len(f.Hits) == 1) || ok && !reflect.DeepEqual(f.Hits[0].Hit, want) {
					t.Errorf("%s: found %+v, reading it all finds %+v (%v)", c.words, f.Hits, want, ok)
				}
				scans()
			}
		})
	}
}

// What was said comes before what only a tool call has, though its row is a
// later one.
func TestSaidGoesOnToTheRowItWasSaidIn(t *testing.T) {
	ss, at := saidLong(t, "claude", claudeTool, claudeAsked, claudeSaid)
	x := saidTestIndex(t, func() []saidSession { return []saidSession{ss} })
	ctx := context.Background()
	x.search(ctx, NeedleOf("nothing"), "", 10)
	scans := saidScans(t, ss.path)
	f, err := x.search(ctx, NeedleOf("rainbow"), "", 10)
	if err != nil || len(f.Hits) != 1 || f.Hits[0].Hit.Kind != "text" {
		t.Fatalf("%+v (%v)", f.Hits, err)
	}
	if got := scans(); !slices.Equal(got, []int64{at[0].lo, at[2].lo}) {
		t.Errorf("read from %v, want %d and %d", got, at[0].lo, at[2].lo)
	}
	// only what the user typed: neither
	if f, _ := x.searchPick(ctx, NeedleOf("rainbow"), saidPick{typed: true}, 10); len(f.Hits) != 0 {
		t.Errorf("typed: %+v", f.Hits)
	}
}

// A row is where its words were read: to the end of the last line that has
// them, though it had no new one, and a line's parts are in it together.
func TestSaidRowsHoldTheirLines(t *testing.T) {
	two := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"one salt"},{"type":"text","text":"two pepper"}]},"uuid":"b1"}`
	ss, at := saidLong(t, "claude", two, claudeAsked)
	near := saidFile(t, t.TempDir(), "claude", "near", time.Now(), two, two, claudeAsked)
	whole := saidFile(t, t.TempDir(), "gemini", "whole", time.Now().Add(-time.Hour), claudeAsked)
	x := saidTestIndex(t, func() []saidSession { return []saidSession{ss, near, whole} })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	x.refresh(db)
	for words, want := range map[string]map[string][]saidSpan{
		"salt":         {"claude:long": {at[0]}, "claude:near": {{0, near.size}}},
		"pepper":       {"claude:long": {at[0]}, "claude:near": {{0, near.size}}},
		"login":        {"claude:long": {at[1]}, "claude:near": {{0, near.size}}, "gemini:whole": nil},
		"login pepper": {"claude:near": {{0, near.size}}},
	} {
		got, err := saidFind(context.Background(), db, saidTerms(NeedleOf(words)))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v (%v), want %v", words, got, err, want)
		}
	}
}

// The words of what a session said after the index read it are rows of their
// own, where they are in the file.
func TestSaidGrownRowsAreWhereTheyAre(t *testing.T) {
	ss, _ := saidLong(t, "claude", claudeAsked)
	x := saidTestIndex(t, func() []saidSession {
		return []saidSession{saidOf(t, Session{Agent: "claude", ID: "long", Path: ss.path})}
	})
	ctx := context.Background()
	x.search(ctx, NeedleOf("nothing"), "", 10)
	fh, err := os.OpenFile(ss.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fh.WriteString(claudeSaid + "\n")
	fh.Close()
	x.stale()
	x.search(ctx, NeedleOf("nothing"), "", 10)
	scans := saidScans(t, ss.path)
	if f, _ := x.search(ctx, NeedleOf("salt"), "", 10); len(f.Hits) != 1 {
		t.Fatalf("%+v", f)
	}
	if got := scans(); !slices.Equal(got, []int64{ss.size}) {
		t.Errorf("read from %v, want %d", got, ss.size)
	}
}

// A file that isn't the one the index read, moved or shorter, is read whole:
// its lines are elsewhere.
func TestSaidRowsOfAnotherFileAreNotRead(t *testing.T) {
	ss, at := saidLong(t, "claude", claudeAsked, claudeSaid)
	x := saidTestIndex(t, func() []saidSession { return []saidSession{ss} })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	x.refresh(db)
	other, _ := saidLong(t, "claude", claudeSaid, claudeAsked, claudeAsked) // longer than ss's
	shorter := ss
	shorter.size = at[1].lo
	packed := ss
	packed.grow = false
	moved := other
	moved.key = ss.key
	for name, c := range map[string]struct {
		ss   saidSession
		from int64
	}{"as read": {ss, at[1].lo}, "moved": {moved, 0}, "shorter": {shorter, 0}, "not added to": {packed, 0}} {
		scans := saidScans(t, c.ss.path)
		_, ok, err := searchFound(context.Background(), db, &c.ss, Session{Agent: "claude", Path: c.ss.path}, at[1:], NeedleOf("salt"), false, context.Background())
		if err != nil || !ok {
			t.Errorf("%s: not found (%v)", name, err)
		}
		if got := scans(); !slices.Equal(got, []int64{c.from}) {
			t.Errorf("%s: read from %v, want %d", name, got, c.from)
		}
	}
	// nor is any read whole because the time was up before the index said
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	scans := saidScans(t, ss.path)
	if _, ok, err := searchFound(ctx, db, &ss, Session{Agent: "claude", Path: ss.path}, at[1:], NeedleOf("salt"), false, ctx); ok || err == nil {
		t.Errorf("time up: found %v (%v)", ok, err)
	}
	if got := scans(); len(got) > 0 {
		t.Errorf("time up: read from %v", got)
	}
}

// A search whose time is up gives the hit it has: one of a tool call was
// read on from through all 5 GB of its session, for one that was said.
func TestSearchLinesStopsWithAHitWhenTimeIsUp(t *testing.T) {
	defer func(n int64) { saidReadOnce = n }(saidReadOnce)
	ss, at := saidLong(t, "claude", claudeAsked, claudeTool, claudeSaid)
	s := Session{Agent: "claude", Path: ss.path}
	all := []saidSpan{at[0], {at[0].hi, at[1].lo}, at[1], {at[1].hi, at[2].lo}, at[2]} // one after another
	later := context.Background()
	past, cancel := context.WithCancel(later)
	cancel()
	for _, c := range []struct {
		name string
		once int64
		up   context.Context
		tool bool
		from []int64
	}{
		{"in time", saidReadOnce << 3, later, false, []int64{0}},
		{"in time, some at once", 1 << 20, later, false, []int64{0, at[1].lo, at[2].lo}},
		{"no hit yet, then one", 1 << 20, past, true, []int64{0, at[1].lo}},
	} {
		saidReadOnce = c.once
		scans := saidScans(t, ss.path)
		hit, ok, err := searchLines(context.Background(), s, all, NeedleOf("rainbow"), false, c.up)
		if err != nil || !ok || (hit.Kind == "tool_use") != c.tool {
			t.Errorf("%s: %+v %v (%v), want a tool's %v", c.name, hit, ok, err, c.tool)
		}
		if got := scans(); !slices.Equal(got, c.from) {
			t.Errorf("%s: read from %v, want %v", c.name, got, c.from)
		}
	}
}

// A search with a hit to show ends when its time is up, in the middle of a
// session too; one with none yet reads the session it is in to its end.
// The caller's own is read no further than a first hit.
func TestSaidStopsInASessionWhenTimeIsUp(t *testing.T) {
	reading := saidReading
	defer func(n int64) { saidReading, saidReadOnce = reading, n }(saidReadOnce)
	saidReadOnce = 1 << 20
	long, at := saidLong(t, "claude", `{"type":"user","message":{"role":"user","content":"go to the auth page"},"uuid":"u0"}`, claudeSaid, claudeAsked)
	short := saidFile(t, t.TempDir(), "claude", "short", time.Now().Add(time.Hour), claudeSaid)
	self, selfAt := saidLong(t, "claude", claudeTool, claudeSaid)
	self.id, self.key = "self", "claude:self"
	tool := self
	tool.id, tool.key = "tool", "claude:tool"
	for _, c := range []struct {
		name   string
		list   []saidSession // the first is the long one
		needle string
		hits   []string
		from   []int64
		cut    bool
	}{
		{"a hit before", []saidSession{long, short}, "auth.go", []string{"claude:short"}, []int64{0}, true},
		{"none before", []saidSession{long}, "auth.go", []string{"claude:long"}, []int64{0, at[1].lo}, false},
		{"a tool's in it", []saidSession{tool}, "rainbow", []string{"claude:tool"}, []int64{0}, false},
	} {
		path := c.list[0].path
		x := saidTestIndex(t, func() []saidSession { return c.list })
		saidReading = reading
		if _, err := x.search(context.Background(), NeedleOf(c.needle), "", 1); err != nil {
			t.Fatal(err)
		}
		var timeUp context.CancelFunc
		saidReading = func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, timeUp = context.WithCancel(ctx)
			return ctx, timeUp
		}
		scans := saidScans(t, path)
		hook := scanHook
		scanHook = func(p string, off int64) {
			hook(p, off)
			if p == path && off == 0 {
				timeUp()
			}
		}
		f, err := x.search(context.Background(), NeedleOf(c.needle), "", 10)
		if err != nil || !slices.Equal(saidAgents(f), c.hits) || f.Cut != c.cut || f.Slow != c.cut {
			t.Errorf("%s: %v, cut %v, slow %v (%v)", c.name, saidAgents(f), f.Cut, f.Slow, err)
		}
		// the one it stopped in wasn't searched
		if f.Searched != 1 {
			t.Errorf("%s: %d of %d searched, want 1", c.name, f.Searched, f.Total)
		}
		if got := scans(); !slices.Equal(got, c.from) {
			t.Errorf("%s: read from %v, want %v", c.name, got, c.from)
		}
	}

	x := saidTestIndex(t, func() []saidSession { return []saidSession{self} })
	if _, err := x.search(context.Background(), NeedleOf("rainbow"), "", 1); err != nil {
		t.Fatal(err)
	}
	scans := saidScans(t, self.path)
	f, err := x.searchSince(context.Background(), NeedleOf("rainbow"), "", time.Time{}, 10, Caller{"claude", "self"})
	if err != nil || len(f.Hits) != 0 || !slices.Equal(f.LeftOut, []string{"claude:self"}) {
		t.Errorf("its own: %v, left out %v (%v)", saidAgents(f), f.LeftOut, err)
	}
	if got := scans(); !slices.Equal(got, []int64{0}) {
		t.Errorf("its own: read from %v, not only from 0 (the next is at %d)", got, selfAt[1].lo)
	}
}

// Lines near each other are read at once, and one two rows hold once.
func TestSearchLinesReadsWhatIsNearTogether(t *testing.T) {
	ss, at := saidLong(t, "claude", claudeTool, claudeSaid, claudeTool)
	scans := saidScans(t, ss.path)
	s := Session{Agent: "claude", Path: ss.path}
	pad := int64(len(`{"type":"progress","pad":""}`)) + 1<<20 + 1
	near := saidSpan{at[0].hi + pad, at[0].hi + 2*pad}
	for _, c := range []struct {
		at   []saidSpan
		from []int64
	}{
		{[]saidSpan{at[0], at[0], at[1]}, []int64{0, at[1].lo}},
		{[]saidSpan{at[0], {at[0].hi + 1<<20, near.lo}, at[1]}, []int64{0, at[1].lo}},
		{[]saidSpan{at[0], near, at[1]}, []int64{0, near.lo, at[1].lo}},
		{at, []int64{0, at[1].lo}}, // said there: no more is read
	} {
		if _, ok, err := searchLines(context.Background(), s, c.at, NeedleOf("rainbow"), false, context.Background()); err != nil || !ok {
			t.Errorf("%v: not found (%v)", c.at, err)
		}
		if got := scans(); !slices.Equal(got, c.from) {
			t.Errorf("%v: read from %v, want %v", c.at, got, c.from)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, _, err := searchLines(ctx, s, at, NeedleOf("rainbow"), false, context.Background()); err == nil {
		t.Error("cancelled: no error")
	}
}

// saidAsks counts what a refresh asks the index.
type saidAsks struct {
	*sql.DB
	table, one int
}

func (a *saidAsks) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	a.table++
	return a.DB.QueryContext(ctx, q, args...)
}

func (a *saidAsks) PrepareContext(ctx context.Context, q string) (*sql.Stmt, error) {
	a.one++
	return a.DB.PrepareContext(ctx, q)
}

// What the last refresh saw the index hold isn't asked again: only the
// sessions that changed, came or went since are.
func TestSaidUnheldAsksOnlyOfWhatChanged(t *testing.T) {
	dir := t.TempDir()
	var list []saidSession
	for i := range 6 {
		ss := saidFile(t, dir, "claude", fmt.Sprintf("c%d", i), time.Now().Add(-time.Duration(i)*time.Hour), claudeAsked)
		if i == 5 {
			ss.agent, ss.key, ss.grow = "gemini", "gemini:c5", false
		}
		list = append(list, ss)
	}
	x := saidTestIndex(t, func() []saidSession { return slices.Clone(list) })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	x.refresh(db)
	ask := func(now, was []saidSession) (keys, gone []string, a *saidAsks) {
		a = &saidAsks{DB: db}
		todo, gone := saidUnheld(a, now, was)
		for _, d := range todo {
			keys = append(keys, d.ss.key)
		}
		slices.Sort(gone)
		return keys, gone, a
	}
	first := slices.Clone(list)
	if keys, gone, a := ask(first, nil); len(keys)+len(gone) != 0 || a.table != 1 {
		t.Fatalf("the first look: %v, %v gone, %d times", keys, gone, a.table)
	}
	if keys, gone, a := ask(slices.Clone(list), first); len(keys)+len(gone)+a.table+a.one != 0 {
		t.Errorf("nothing changed: %v, %v gone, asked %+v", keys, gone, a)
	}
	// one it had yet to write then
	unwritten := slices.Clone(first)
	unwritten[2].held = false
	if keys, gone, a := ask(slices.Clone(list), unwritten); len(keys)+len(gone)+a.table != 0 || a.one != 1 {
		t.Errorf("one not seen held: %v, %v gone, asked %+v", keys, gone, a)
	}
	// one grown, one of another size, one gone, one new, in another order
	next := slices.Clone(list)
	writeLines(t, next[1].path, claudeAsked, claudeSaid)
	next[1] = saidOf(t, Session{Agent: "claude", ID: "c1", Path: next[1].path, Last: next[1].last})
	next[5].total++
	fresh := saidFile(t, dir, "claude", "c9", time.Now(), claudeAsked)
	next = append([]saidSession{fresh, next[4]}, next[0], next[1], next[2], next[5])
	keys, gone, a := ask(next, first)
	if !slices.Equal(keys, []string{"claude:c9", "claude:c1", "gemini:c5"}) || !slices.Equal(gone, []string{"claude:c3"}) || a.table != 0 || a.one != 1 {
		t.Errorf("changed: %v, %v gone, asked %+v", keys, gone, a)
	}
	for _, ss := range next {
		if want := !slices.Contains(keys, ss.key); ss.held != want {
			t.Errorf("%s: held %v", ss.key, ss.held)
		}
	}
	// the last ones gone, the lists in one order
	if keys, gone, _ := ask(slices.Clone(list[:4]), first); len(keys) != 0 || !slices.Equal(gone, []string{"claude:c4", "gemini:c5"}) {
		t.Errorf("the last gone: %v, %v gone", keys, gone)
	}
}

// Another magpie's write has the next refresh look at what the index holds;
// its own doesn't have it look again.
func TestSaidLooksAgainAfterAnothersWrite(t *testing.T) {
	list := []saidSession{saidFile(t, t.TempDir(), "claude", "c1", time.Now(), claudeAsked, claudeSaid)}
	x := saidTestIndex(t, func() []saidSession { return slices.Clone(list) })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	x.refresh(db)
	if _, was := x.unwritten(db); len(was) != 1 {
		t.Fatalf("its own write had it look again: %v", was)
	}
	x.refresh(db)
	if _, was := x.unwritten(db); len(was) != 1 || !was[0].held {
		t.Fatalf("not held: %+v", was)
	}
	other, err := sql.Open("sqlite", "file:"+filepath.ToSlash(x.where()))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if !saidDrop(other, "claude:c1") {
		t.Fatal("not dropped")
	}
	x.refresh(db)
	if n := saidOne(t, db, `SELECT count(*) FROM files`); n != 1 {
		t.Errorf("%d in the index, want the one the other magpie dropped read again", n)
	}
}

// A session gone that couldn't be taken out is taken out by the next refresh.
func TestSaidDropTriedAgain(t *testing.T) {
	a := saidFile(t, t.TempDir(), "claude", "a", time.Now(), claudeAsked)
	b := saidFile(t, t.TempDir(), "claude", "b", time.Now(), claudeSaid)
	list := []saidSession{a, b}
	x := saidTestIndex(t, func() []saidSession { return slices.Clone(list) })
	db, err := x.open()
	if err != nil {
		t.Fatal(err)
	}
	x.refresh(db)
	x.refresh(db)
	if _, err := x.conn.ExecContext(context.Background(), `CREATE TEMP TRIGGER held BEFORE DELETE ON main.files BEGIN SELECT RAISE(ABORT, 'held'); END`); err != nil {
		t.Fatal(err)
	}
	list = []saidSession{a}
	x.refresh(db)
	if n := saidOne(t, db, `SELECT count(*) FROM files`); n != 2 {
		t.Fatalf("%d in the index, want both", n)
	}
	x.conn.ExecContext(context.Background(), `DROP TRIGGER held`)
	x.refresh(db)
	if n := saidOne(t, db, `SELECT count(*) FROM files`); n != 1 {
		t.Errorf("%d in the index, want one", n)
	}
}

// saidAssembled is what the index lists, by putting every session together
// whole.
func saidAssembled() map[string]Session {
	mu.Lock()
	defer mu.Unlock()
	files := allFiles()
	copies, branches := ccFamily(files)
	out := map[string]Session{}
	groups := byKey(files, nil)
	for k, fs := range groups {
		s, ok := assembleListed(fs, noPrice, codexTitleOf(), orcaTitleOf())
		if copies[k] != "" || !ok || !readable(s) || s.Path == "" {
			continue
		}
		setBranch(&s, branches[k], groups)
		if was, ok := out[SessionRef(s)]; !ok || s.Last.After(was.Last) {
			out[SessionRef(s)] = s
		}
	}
	return out
}

// What the index lists is every session that can be read, and each is made
// whole as putting all of them together does.
func TestSaidSessionsAreWholeAsAssembled(t *testing.T) {
	check := func(name string) (list []saidSession, got map[string]Session) {
		t.Helper()
		list = saidSessions()
		var some []*saidSession
		for i := range list {
			some = append(some, &list[i])
		}
		got = map[string]Session{}
		for i, s := range saidWhole(some) {
			if ss := list[i]; ss.key != SessionRef(s) || ss.path != s.Path || !ss.last.Equal(s.Last) {
				t.Errorf("%s: listed %+v, made whole %+v", name, ss, s)
			}
			got[SessionRef(s)] = s
		}
		if len(got) != len(list) {
			t.Errorf("%s: %d listed, %d of them sessions of their own", name, len(list), len(got))
		}
		if want := saidAssembled(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %d %+v\nwant %d %+v", name, len(got), got, len(want), want)
		}
		return list, got
	}
	branched := 0
	for seed := range uint64(3) {
		claude, codex := setup(t)
		w := &statsWorld{t: t, r: rand.New(rand.NewPCG(seed, 541)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
		for range 70 {
			w.change()
		}
		_, got := check(fmt.Sprintf("seed %d", seed))
		if len(got) < 16 {
			t.Fatalf("seed %d: only %d sessions", seed, len(got))
		}
		for _, s := range got {
			if s.BranchOf != "" {
				branched++
			}
		}
	}
	if branched == 0 {
		t.Error("no branch among them")
	}

	d := setupCalls(t)
	dir := filepath.Dir(writeTwoAgents(t, d))
	// nothing said and nothing spent: not listed
	writeLines(t, filepath.Join(dir, "empty.jsonl"), `{"type":"progress","sessionId":"empty"}`)
	// two files of one id: the one last used
	rollout := func(name, at string) string {
		p := filepath.Join(d.codex, "sessions", "2026", "09", "21", name)
		writeLines(t, p, `{"timestamp":"`+at+`","type":"session_meta","payload":{"id":"one-id","cwd":"/work/app"}}`,
			`{"timestamp":"`+at+`","type":"event_msg","payload":{"type":"user_message","message":"twice"}}`)
		return p
	}
	rollout("rollout-2026-09-21T10-00-00-0190aaaa-1111-7222-8333-444455557777.jsonl", stamp(10))
	last := rollout("rollout-2026-09-21T10-00-00-0190aaaa-1111-7222-8333-444455558888.jsonl", stamp(30))
	rollout("rollout-2026-09-21T10-00-00-0190aaaa-1111-7222-8333-444455559999.jsonl", stamp(20))
	Reset()
	list, got := check("two agents")
	if len(list) != 3 || got["codex:one-id"].Path != last {
		t.Errorf("%d listed, want 3; of one id %q, want %s", len(list), got["codex:one-id"].Path, last)
	}
}
