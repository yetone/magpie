package usage

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// wholePage is the page a pairing of every chunk builds, with what the
// asks before it keep left as it was.
func wholePage(t *testing.T, p Period, f Filter, offset, limit int) RequestPage {
	t.Helper()
	splitting, reaching := pageSplitting, pageReaching
	pageSplitting, pageReaching = nil, nil
	disk, err := os.ReadFile(pageDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(pageDiskPath())
	requestCache.Lock()
	parts, old, pairs := requestCache.parts, requestCache.pageOld, requestCache.pairs
	requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = nil, nil, nil, map[pageKey]RequestPage{}
	requestCache.Unlock()
	page := QueryPage(p, f, offset, limit)
	requestCache.Lock()
	requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = parts, old, pairs, map[pageKey]RequestPage{}
	requestCache.Unlock()
	if err := os.WriteFile(pageDiskPath(), disk, 0o600); err != nil {
		t.Fatal(err)
	}
	pageSplitting, pageReaching = splitting, reaching
	return page
}

// polled is a page asked for as the tab does every 5s, not the answer
// kept of the last ask.
func polled(p Period, f Filter, offset, limit int) RequestPage {
	requestCache.Lock()
	requestCache.pages = map[pageKey]RequestPage{}
	requestCache.Unlock()
	return QueryPage(p, f, offset, limit)
}

// pageDiff is where two pages first differ, "" when they don't. A cost is
// the same within a billionth: it is summed in the order of the chunks.
func pageDiff(a, b RequestPage) string {
	var diff func(x, y reflect.Value, at string) string
	diff = func(x, y reflect.Value, at string) string {
		switch x.Kind() {
		case reflect.Struct:
			for i := range x.NumField() {
				if d := diff(x.Field(i), y.Field(i), at+"."+x.Type().Field(i).Name); d != "" {
					return d
				}
			}
			return ""
		case reflect.Slice:
			for i := range min(x.Len(), y.Len()) {
				if d := diff(x.Index(i), y.Index(i), fmt.Sprintf("%s[%d]", at, i)); d != "" {
					return d
				}
			}
			if x.Len() == y.Len() {
				return ""
			}
			return fmt.Sprintf("%s: %d of them, want %d", at, x.Len(), y.Len())
		case reflect.Map:
			for _, k := range y.MapKeys() {
				if !x.MapIndex(k).IsValid() {
					return fmt.Sprintf("%s: no %v", at, k)
				}
				if d := diff(x.MapIndex(k), y.MapIndex(k), fmt.Sprintf("%s[%v]", at, k)); d != "" {
					return d
				}
			}
			if x.Len() == y.Len() {
				return ""
			}
			return fmt.Sprintf("%s: %d of them, want %d", at, x.Len(), y.Len())
		case reflect.Pointer:
			if x.IsNil() || y.IsNil() || x.Pointer() == y.Pointer() {
				break
			}
			return diff(x.Elem(), y.Elem(), at)
		case reflect.Float64:
			if math.Abs(x.Float()-y.Float()) < 1e-9 {
				return ""
			}
		}
		if g, w := fmt.Sprint(x), fmt.Sprint(y); g != w {
			return fmt.Sprintf("%s: %s, want %s", at, g, w)
		}
		return ""
	}
	return diff(reflect.ValueOf(a), reflect.ValueOf(b), "page")
}

// reaches counts the pairings made for rows before cut.
func reaches(t *testing.T) *int {
	n := new(int)
	pageReaching = func(int) { *n++ }
	t.Cleanup(func() { pageReaching = nil })
	return n
}

func recentCall(now time.Time, i int) Record {
	return Record{Time: now.Add(time.Duration(i-60) * time.Second), Agent: "opencode", Provider: "openai", Model: "m", Input: 7 + i, Output: 1, Status: 200}
}

// The rows a page shows from before its last few days are read once while
// those days stand: every ask, one each 5s with the Requests tab open,
// paired the chunks of the days before again for the same rows. As calls
// are made it stays the page a pairing of every chunk builds.
func TestOlderRowsAreReadOnce(t *testing.T) {
	now, _, _, _ := pageHistory(t)
	reached := reaches(t)
	for _, f := range []Filter{{}, {Model: "m"}, {Query: "resp"}, {Provider: "openai"}} {
		polled(All, f, 0, 100)
	}
	for _, c := range []struct {
		f       Filter
		limit   int
		reached int
	}{{Filter{}, 100, 1}, {Filter{Model: "m"}, 4, 0}} { // the model's by its ask above
		*reached = 0
		for i := range 6 {
			page := polled(All, c.f, 0, c.limit)
			if diff := pageDiff(page, wholePage(t, All, c.f, 0, c.limit)); diff != "" {
				t.Fatalf("%+v, ask %d: not every chunk's: %s", c.f, i, diff)
			}
			if len(page.Rows) < 4 {
				t.Fatalf("%+v, ask %d: %d rows", c.f, i, len(page.Rows))
			}
			Append(recentCall(now, i))
		}
		if *reached != c.reached {
			t.Errorf("%+v: the days before were paired %d times for six asks, want %d", c.f, *reached, c.reached)
		}
	}
}

// A page that needs more rows from before cut than are kept reads them,
// and keeps those.
func TestOlderRowsReadFurtherBack(t *testing.T) {
	pageHistory(t)
	reached := reaches(t)
	polled(All, Filter{}, 0, 1)
	for i, c := range []struct{ offset, limit, reached int }{
		{0, 1, 0}, // since cut
		{0, 2, 1}, {0, 2, 1},
		{0, 4, 2}, {0, 4, 2}, {0, 2, 2}, {2, 2, 2},
		{4, 1, 3}, {4, 1, 3}, {0, 100, 3},
	} {
		page := polled(All, Filter{}, c.offset, c.limit)
		if diff := pageDiff(page, wholePage(t, All, Filter{}, c.offset, c.limit)); diff != "" {
			t.Fatalf("ask %d: not every chunk's: %s", i, diff)
		}
		if *reached != c.reached {
			t.Fatalf("ask %d, %d rows from %d: paired %d times, want %d", i, c.limit, c.offset, *reached, c.reached)
		}
	}
}

// Rows from before cut are read again when what they were read of changed,
// and with the cells beside them when those are looked at again.
func TestOlderRowsReadAgainOnceChanged(t *testing.T) {
	now, settled, _, _ := pageHistory(t)
	reached := reaches(t)
	inputs := func(page RequestPage) (in []int) {
		for _, r := range page.Rows {
			in = append(in, r.Input)
		}
		return in
	}
	ask := func(what string, want ...int) {
		t.Helper()
		for range 2 {
			page := polled(All, Filter{}, 0, 100)
			if got := inputs(page); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: %v, want %v", what, got, want)
			}
			if diff := pageDiff(page, wholePage(t, All, Filter{}, 0, 100)); diff != "" {
				t.Fatalf("%s: not every chunk's: %s", what, diff)
			}
		}
	}
	polled(All, Filter{}, 0, 100)
	ask("read", 104, 103, 102, 101, 100)
	if *reached != 1 {
		t.Fatalf("paired %d times", *reached)
	}
	// a rollout of a day before, written since
	at := now.AddDate(0, 0, -15)
	path := filepath.Join(filepath.Dir(settled), "rollout-"+at.Format("2006-01-02T15-04-05")+"-z.jsonl")
	writeCodexCall(t, path, "z", "sz", `"vscode"`, "resp-z", "m", "low", at, 555, 10)
	ask("another day's rollout", 104, 103, 102, 555, 101, 100)
	was := heatOldFresh
	heatOldFresh = 0
	t.Cleanup(func() { heatOldFresh = was })
	*reached = 0
	ask("the cells looked at again", 104, 103, 102, 555, 101, 100)
	if *reached != 2 {
		t.Fatalf("paired %d times for two looks at the cells", *reached)
	}
}

// A session of the days before that is written to again has a chunk of its
// own on each ask, of the rows it had: they aren't read again for it.
func TestOlderRowsStandWhileTheirSessionIsWritten(t *testing.T) {
	_, settled, _, _ := pageHistory(t)
	polled(All, Filter{}, 0, 100) // counts them, from every chunk
	polled(All, Filter{}, 0, 100) // reads them
	reached := reaches(t)
	for i := range 3 {
		f, err := os.OpenFile(settled, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(`{"timestamp":"2026-09-30T04:00:00.000Z","type":"event_msg","payload":{"type":"agent_message","message":"on it"}}` + "\n")
		if closed := f.Close(); err != nil || closed != nil {
			t.Fatal(err, closed)
		}
		was := serialOf(settled)
		page := polled(All, Filter{}, 0, 100)
		if is := serialOf(settled); is == was || is == 0 {
			t.Fatalf("write %d: the session's chunk is %d, was %d: the test tests nothing", i, is, was)
		}
		if diff := pageDiff(page, wholePage(t, All, Filter{}, 0, 100)); diff != "" {
			t.Fatalf("write %d: not every chunk's: %s", i, diff)
		}
	}
	if *reached != 0 {
		t.Errorf("the rows were read again %d times for three writes", *reached)
	}
}

// serialOf is the serial of the chunk of the session file at path.
func serialOf(path string) uint64 {
	requestCache.Lock()
	defer requestCache.Unlock()
	for _, c := range requestCache.chunks {
		if c.Source.Path == path {
			return c.serial
		}
	}
	return 0
}

// A period whose first day a page reaches into has every chunk paired for
// it, once too.
func TestOlderRowsOfAPeriodsFirstDay(t *testing.T) {
	now, _, _, _ := pageHistory(t)
	since := Month.Since(now)
	r := recentCall(now, 0)
	r.Time = since.Add(time.Hour)
	Append(r)
	Append(recentCall(now, 0)) // in r's chunk, which has a call since cut then
	// counted from every chunk, again with the log's two calls read as one
	// chunk, and read then
	for range 3 {
		polled(Month, Filter{}, 0, 100)
	}
	paired := 0
	pageSplitting = func(n int) { paired++ }
	pageReaching = func(int) { paired++ }
	t.Cleanup(func() { pageSplitting, pageReaching = nil, nil })
	for i := range 4 {
		page := polled(Month, Filter{}, 0, 100)
		if diff := pageDiff(page, wholePage(t, Month, Filter{}, 0, 100)); diff != "" {
			t.Fatalf("ask %d: not every chunk's: %s", i, diff)
		}
		if len(page.Rows) != 6+i {
			t.Fatalf("ask %d: %d rows, want %d", i, len(page.Rows), 6+i)
		}
		Append(recentCall(now, i+1))
	}
	if paired != 4 {
		t.Errorf("paired %d times for four asks, want the days since cut alone", paired)
	}
}

// A call with its gateway half on one side of cut and its session's on the
// other is one row on every ask.
func TestOlderRowsAcrossCut(t *testing.T) {
	for _, side := range []time.Duration{-1, 1} {
		t.Run(side.String(), func(t *testing.T) {
			now, _, _, _ := pageHistory(t)
			cut := time.Date(now.Year(), now.Month(), now.Day()-heatRecent, 0, 0, 0, 0, now.Location())
			at := cut.Add(side * 20 * time.Second)
			path := filepath.Join(sessions.CodexDir(), "sessions", at.Format("2006/01/02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-x.jsonl")
			writeCodexCall(t, path, "x", "sx", `"vscode"`, "resp-x", "m", "high", at, 321, 10)
			Append(Record{Time: cut.Add(-side * 20 * time.Second), Agent: "codex", Provider: "openai", Model: "m", Input: 321, Output: 10, Status: 200, ResponseID: "resp-x", Session: "sx"})
			polled(All, Filter{}, 0, 100)
			want := wholePage(t, All, Filter{}, 0, 100)
			if len(want.Rows) != 6 {
				t.Fatalf("%d rows, want the call across cut as one of 6", len(want.Rows))
			}
			for i := range 3 {
				if page := polled(All, Filter{}, 0, 100); !reflect.DeepEqual(page.Rows, want.Rows) {
					t.Fatalf("ask %d: %+v, every chunk's %+v", i, page.Rows, want.Rows)
				}
			}
		})
	}
}

// readChunk is a chunk of the paired history with its newest rows read.
func readChunk(path string, rows ...newestRow) (*rowChunk, *chunkPart) {
	c, part := &rowChunk{}, &chunkPart{kept: len(rows)}
	c.Source.Path = path
	for _, r := range rows {
		if c.Latest.Before(r.at) {
			c.Latest = r.at
		}
	}
	part.newest.Store(&chunkNewest{all: true, rows: rows})
	return c, part
}

// The rows kept are each their own chunk's, the gateway's blocks having no
// path to tell them by, and hold none of the chunks they were read of; more
// than a page's worth, or of a thread since known as another's, they are
// read again.
func TestOlderRowsKeptAreTheirChunks(t *testing.T) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.Local)
	row := func(i int, at time.Time, in int, actor string) newestRow {
		return newestRow{i: int32(i), at: at, order: int64(i), row: codexIdentityRow(Row{Record: Record{Time: at, Input: in}}, actor, nil)}
	}
	recent, recentPart := readChunk("", row(0, cut.Add(time.Hour), 1, ""))
	grown, grownPart := readChunk("a.jsonl", row(3, cut.Add(2*time.Hour), 2, ""), row(2, cut.Add(-time.Hour), 3, ""), row(1, cut.Add(-time.Hour), 4, ""))
	one, onePart := readChunk("", row(0, cut.Add(-2*time.Hour), 5, ""))
	two, twoPart := readChunk("c.jsonl", row(6, cut.Add(-2*time.Hour), 6, "thread"))
	since, sincePart := readChunk("a.jsonl", row(3, cut.Add(2*time.Hour), 2, ""))
	ps := &pairedRows{all: []*rowChunk{recent, since}}
	parts := []*chunkPart{recentPart, sincePart}
	all := &pairedRows{all: []*rowChunk{recent, grown, one, two}}
	allParts := []*chunkPart{recentPart, grownPart, onePart, twoPart}
	b := keepBack(Filter{}, cut, 6, all, allParts, ps, parts)
	if b == nil || b.rows != 4 || len(b.chunks) != 3 || len(b.parts) != 3 {
		t.Fatalf("kept %+v, want four rows of three chunks", b)
	}
	for i, c := range b.chunks {
		for _, was := range all.all {
			if c == was {
				t.Errorf("chunk %d is held by its rows", i)
			}
		}
	}
	joined, joinedParts := b.with(ps, parts)
	if len(ps.all) != 2 || len(joined.all) != 5 {
		t.Fatalf("%d chunks joined to %d", len(joined.all), len(ps.all))
	}
	// however few of them a page has room for: rows of one time are in the
	// order of their chunks, and of their places in one
	for take := 1; take <= 6; take++ {
		want, of := all.newest(Filter{}, allParts, take)
		got, read := joined.newest(Filter{}, joinedParts, take)
		if len(want) != take || !samePage(want, got, of, read) {
			t.Errorf("the newest %d: got %d rows, not those of every chunk", take, len(got))
		}
		if samePage(want[:take-1], got, of, read) {
			t.Errorf("a page of %d is one of %d", take-1, take)
		}
	}
	if !b.has(4, nil) || b.has(5, nil) || (*pageBack)(nil).has(0, nil) {
		t.Errorf("four rows: has 4 %v, has 5 %v", b.has(4, nil), b.has(5, nil))
	}
	// a call's session half since cut, its gateway's before: one row to the
	// pairing of both, and one more to that of the days since
	half, halfPart := readChunk("b.jsonl", row(0, cut.Add(time.Minute), 5, ""))
	apart := &pairedRows{all: append(ps.all[:2:2], half)}
	for take := 6; take <= 7; take++ {
		if keepBack(Filter{}, cut, take, all, allParts, apart, append(parts[:2:2], halfPart)) != nil {
			t.Errorf("take %d: rows kept that with those since cut aren't the page", take)
		}
	}
	if keepBack(Filter{}, cut, pageBackMost+1, all, allParts, ps, parts) != nil {
		t.Error("more rows than are kept were")
	}
}

// What a Codex thread is can be learned after its rows were read: a row that
// would say another thing now isn't kept as the one it was.
func TestOlderRowsOfAThreadLearnedSince(t *testing.T) {
	type threads = map[string]sessions.CodexIdentity
	thread := func(role, parent, root string) threads {
		return threads{
			"thread": {ID: "thread", Role: role, ParentSession: parent, RootSession: root},
			"main":   {ID: "main", Role: "main", RootSession: "main"},
			"sub":    {ID: "sub", Role: "subagent", ParentSession: "main", RootSession: "main"},
		}
	}
	for name, was := range map[string][2]threads{
		"known at all":  {nil, thread("main", "", "")},
		"its session":   {thread("main", "", "a"), thread("main", "", "b")},
		"its parent":    {thread("subagent", "main", "main"), thread("subagent", "sub", "main")},
		"as a subagent": {thread("main", "", "main"), thread("subagent", "main", "main")},
	} {
		at := time.Now()
		_, part := readChunk("", newestRow{at: at, row: codexIdentityRow(Row{Record: Record{Time: at}}, "thread", was[0])})
		b := &pageBack{at: at, parts: []*chunkPart{part}, rows: 1}
		if !b.has(1, was[0]) {
			t.Errorf("%s: a row that says what it did isn't kept", name)
		}
		if b.has(1, was[1]) {
			t.Errorf("%s: learned since, and the row is the one it was", name)
		}
	}
}
