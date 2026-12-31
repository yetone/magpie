package usage

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// daysHome is a history of a call on each of some days before noon of
// 2026-09-30, each a Codex session of its own, and what a restart forgets.
type daysHome struct {
	t       *testing.T
	now     time.Time
	counted *[]int32 // the days counted since it was last emptied
}

func daysHistory(t *testing.T, days ...int) *daysHome {
	t.Helper()
	pageHome(t)
	h := &daysHome{t: t, counted: new([]int32)}
	h.at(time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	for _, d := range days {
		h.call(d, fmt.Sprintf("d%d", d), 100+d)
	}
	dayCounting = func(from, to int32) {
		for day := from; day < to; day++ {
			*h.counted = append(*h.counted, day)
		}
	}
	h.restart()
	t.Cleanup(func() {
		dayCounting = nil
		h.restart()
	})
	return h
}

func (h *daysHome) at(now time.Time) { h.now = holdClock(h.t, now) }

// day is the day so many before 2026-09-30.
func (h *daysHome) day(before int) int32 {
	return dayNumber(time.Date(2026, 9, 30-before, 12, 0, 0, 0, time.Local))
}

func (h *daysHome) path(before int, id string) string {
	at := time.Date(2026, 9, 30-before, 11, 0, 0, 0, time.Local)
	return filepath.Join(sessions.CodexDir(), "sessions", at.Format("2006/01/02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
}

func (h *daysHome) call(before int, id string, input int) string {
	at := time.Date(2026, 9, 30-before, 11, 0, 0, 0, time.Local)
	path := h.path(before, id)
	writeCodexCall(h.t, path, id, "s"+id, `"vscode"`, "resp-"+id, "m", "low", at, input, 10)
	Append(Record{Time: at.Add(time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: input, Output: 10, Status: 200, ResponseID: "resp-" + id, Session: "s" + id})
	return path
}

// more adds a call to the session file of a day.
func (h *daysHome) more(before int, id, response string, at time.Time) {
	h.t.Helper()
	path, one := h.path(before, id), filepath.Join(h.t.TempDir(), "one.jsonl")
	writeCodexCall(h.t, one, id, "s"+id, `"vscode"`, response, "m", "low", at, 7, 10)
	Append(Record{Time: at.Add(time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: 7, Output: 10, Status: 200, ResponseID: response, Session: "s" + id})
	old, err := os.ReadFile(path)
	more, err2 := os.ReadFile(one)
	if err != nil || err2 != nil {
		h.t.Fatal(err, err2)
	}
	_, more, _ = bytes.Cut(more, []byte("\n")) // but its session_meta
	if err := os.WriteFile(path, append(old, more...), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// restart forgets what a process does, and the whole pages and efforts on
// disk: the days are left.
func (h *daysHome) restart() {
	requestCache.Lock()
	requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = nil, nil, nil, map[pageKey]RequestPage{}
	requestCache.Unlock()
	codexEffort.Lock()
	codexEffort.periods = map[Period]*effortEntry{}
	codexEffort.Unlock()
	codexEffortBuilding.Lock()
	effortOlds = map[Period]*effortOld{}
	codexEffortBuilding.Unlock()
	os.Remove(pageDiskPath())
	os.Remove(effortDiskPath())
	*h.counted = nil
}

// page is p's page after a restart, the page a pairing of every chunk
// builds, and the days counted for it.
func (h *daysHome) page(p Period, f Filter) (RequestPage, []int32) {
	h.t.Helper()
	h.restart()
	page := QueryPage(p, f, 0, 100)
	counted := slices.Sorted(slices.Values(*h.counted))
	span := coldSpan
	coldSpan = 0
	whole := wholePage(h.t, p, f, 0, 100)
	coldSpan = span
	if diff := pageDiff(page, whole); diff != "" {
		h.t.Errorf("%s %+v: not every chunk's: %s", p, f, diff)
	}
	return page, counted
}

func (h *daysHome) counts(what string, p Period, f Filter, days ...int32) RequestPage {
	h.t.Helper()
	page, counted := h.page(p, f)
	slices.Sort(days)
	if !slices.Equal(counted, days) {
		h.t.Errorf("%s, %s: counted the days %v, want %v", what, p, counted, days)
	}
	return page
}

// The page of 30 days begins a day later each day, and counted the 30 days
// again on each: the first ask of a day now counts the day that is new.
func TestNewDayCountsThatDay(t *testing.T) {
	h := daysHistory(t, 40, 29, 20, 10, 9, 5, 3, 2, 1, 0)
	day := h.day
	h.counts("the first", Month, Filter{}, day(29), day(20), day(10), day(9), day(5), day(3))
	h.counts("again", Month, Filter{}) // cut is 09-28
	h.at(h.now.AddDate(0, 0, 1))
	page := h.counts("the next day", Month, Filter{}, day(2))
	if page.Total != 8 { // 09-01 has gone
		t.Errorf("the next day: %d calls", page.Total)
	}
	h.counts("the next day again", Month, Filter{})
	h.counts("a week of it", Week, Filter{})
	h.at(h.now.AddDate(0, 0, 2))
	h.counts("two days on", Month, Filter{}, day(1), day(0))
	h.counts("two days on, a week", Week, Filter{})
}

// A day counted before the ones after it were takes them as they come, and
// is counted again when one of them is another's from then on.
func TestDayTakesWhatCameAfterIt(t *testing.T) {
	h := daysHistory(t, 9, 5, 3, 2, 0)
	day := h.day
	h.counts("the first", Month, Filter{}, day(9), day(5), day(3))
	h.at(h.now.AddDate(0, 0, 1))
	h.counts("the next day", Month, Filter{}, day(2))
	h.call(2, "late", 9)
	h.counts("a session more on it", Month, Filter{}, day(5), day(3), day(2))
}

// A page from further back sees the days before one that began on it: a
// call is paired with those of the days around it, so that day is counted
// again, and those further on aren't.
func TestLongerPeriodCountsWhatItSees(t *testing.T) {
	h := daysHistory(t, 40, 31, 29, 20, 6, 4, 3, 0)
	day := h.day
	h.counts("a week", Week, Filter{}, day(6), day(4), day(3))
	h.counts("30 days", Month, Filter{}, day(29), day(20), day(6), day(4))
	h.counts("all", All, Filter{}, day(40), day(31), day(29))
	h.counts("all again", All, Filter{})
	h.counts("30 days again", Month, Filter{})
	h.counts("a week again", Week, Filter{})
}

// A session taken up again after days had the whole period counted again,
// for its file is another: its old days say what they did.
func TestResumedSessionCountsNoOldDay(t *testing.T) {
	h := daysHistory(t, 29, 20, 12, 10, 5, 3, 0)
	h.page(Month, Filter{})
	h.more(10, "d10", "resp-more", h.now.Add(-time.Hour))
	page := h.counts("resumed", Month, Filter{})
	if page.Total != 8 {
		t.Errorf("resumed: %d calls", page.Total)
	}
	// a day of the last ones kept: those after it aren't the page's yet
	h.more(3, "d3", "resp-again", h.now.AddDate(0, 0, -1))
	h.counts("the last one resumed", Month, Filter{})
	h.more(3, "d3", "resp-then", h.now.Add(-time.Hour))
	if page = h.counts("the last one resumed again", Month, Filter{}); page.Total != 10 {
		t.Errorf("resumed again: %d calls", page.Total)
	}
}

// What changes a day's calls has it counted again, and the days its calls
// can be paired with, not the period.
func TestChangedDayIsCountedAgain(t *testing.T) {
	h := daysHistory(t, 29, 20, 13, 12, 10, 6, 5, 0)
	day := h.day
	h.page(Month, Filter{})
	path := h.path(10, "d10")
	writeCodexCall(t, path, "d10", "sd10", `"vscode"`, "resp-d10", "m2", "high", h.now.AddDate(0, 0, -10).Add(-time.Hour), 5000, 10)
	h.counts("rewritten", Month, Filter{}, day(13), day(12), day(10))
	h.call(11, "new", 9)
	h.counts("a session more", Month, Filter{}, day(13), day(12), day(11), day(10))
	os.Remove(path)
	h.counts("one gone", Month, Filter{}, day(13), day(12), day(11), day(10))
	h.counts("again", Month, Filter{})
}

// A day's calls are in the page of the filter they were counted for only.
func TestDaysAreTheirFilters(t *testing.T) {
	h := daysHistory(t, 20, 10, 5, 0)
	day := h.day
	at := h.now.AddDate(0, 0, -10)
	Append(Record{Time: at, Agent: "opencode", Provider: "openai", Model: "other", Input: 7, Output: 1, Status: 200})
	all := []int32{day(20), day(10), day(5)}
	for _, f := range []Filter{{}, {Model: "other"}, {Agent: "codex"}, {Query: "other"}} {
		h.counts(fmt.Sprintf("%+v first", f), Month, f, all...)
		h.counts(fmt.Sprintf("%+v again", f), Month, f)
	}
	names := map[string]bool{}
	d := heatDiskRef{root: "r", meta: "m"}
	for _, k := range []string{
		dayFileKey("cells", d, "z", Filter{}, true), dayFileKey("effort", d, "z", Filter{}, true), dayFileKey("cells", d, "y", Filter{}, true),
		dayFileKey("cells", d, "z", Filter{Model: "m"}, true), dayFileKey("cells", d, "z", Filter{}, false),
		dayFileKey("cells", d, "z", Filter{Zone: time.UTC}, true), dayFileKey("cells", d, "z", Filter{Zone: time.FixedZone("a", 60)}, true),
		dayFileKey("cells", heatDiskRef{root: "r", meta: "n"}, "z", Filter{}, true), dayFileKey("cells", heatDiskRef{root: "s", meta: "m"}, "z", Filter{}, true),
	} {
		names[k] = true
	}
	if len(names) != 9 {
		t.Errorf("%d files for nine counts", len(names))
	}
}

// Codex's effort is counted along with the page, and from the days kept as
// it is.
func TestEffortFromDays(t *testing.T) {
	h := daysHistory(t, 40, 20, 10, 5, 2, 0)
	day := h.day
	effort := func(p Period) map[string][]sessions.ModelEffort {
		t.Helper()
		got := CodexModelEffort(p)
		counted := slices.Clone(*h.counted)
		h.restart()
		span := coldSpan
		coldSpan = 0
		whole := CodexModelEffort(p)
		coldSpan = span
		if !reflect.DeepEqual(got, whole) || len(got) == 0 {
			t.Errorf("%s: effort %+v, want %+v", p, got, whole)
		}
		h.restart()
		*h.counted = counted
		return got
	}
	QueryPage(Month, Filter{}, 0, 100)
	*h.counted = nil
	os.Remove(effortDiskPath())
	effort(Month)
	if len(*h.counted) != 0 {
		t.Errorf("after the page: counted %v", *h.counted)
	}
	h.at(h.now.AddDate(0, 0, 1))
	h.restart()
	effort(Month)
	if !slices.Equal(*h.counted, []int32{day(2)}) {
		t.Errorf("the next day: counted %v", *h.counted)
	}
	h.counts("the page after", Month, Filter{})
	h.restart()
	effort(All)
	if !slices.Equal(*h.counted, []int32{day(40)}) {
		t.Errorf("all: counted %v", *h.counted)
	}
}

// Whose a day's calls are is of its name: a thread learned since is a
// change of its days, and of no other.
func TestDayNamesWhoseItIs(t *testing.T) {
	at := time.Date(2026, 9, 25, 11, 0, 0, 0, time.Local)
	chunk := func(at time.Time, thread string) *rowChunk {
		c := &rowChunk{}
		c.add(Row{Record: Record{Time: at, Agent: "codex", Model: "m", Input: 80}}, "", 0, false)
		c.codexActors.set(1, 0, thread)
		c.serial = nextChunkSerial()
		return c
	}
	sets := [3][]*rowChunk{1: {chunk(at, "thread"), chunk(at.AddDate(0, 0, -5), "other")}}
	zone := &dayZone{loc: time.Local}
	named := func(ids map[string]sessions.CodexIdentity) map[int32]string {
		names, _ := dayNames(&chunkDays{zone: zone, made: map[uint64][]chunkDay{}, asked: map[uint64]struct{}{}}, sets, ids)
		return names
	}
	was := named(nil)
	now := named(map[string]sessions.CodexIdentity{"thread": {ID: "thread", Role: "subagent", ParentSession: "main", RootSession: "main"}})
	if len(was) != 2 || was[dayNumber(at)] == now[dayNumber(at)] || was[dayNumber(at)-5] != now[dayNumber(at)-5] {
		t.Errorf("a thread learned: %v, before %v", now, was)
	}
	if !maps.Equal(was, named(nil)) {
		t.Error("the same days have other names")
	}

	// the same rows of another file, computer or kind of record
	one := func(k int, computer, path string) string {
		c := chunk(at, "thread")
		c.Computer, c.Source.Path = computer, path
		c.serial = 0 // read as it is, whatever its serial says
		sets = [3][]*rowChunk{}
		sets[k] = []*rowChunk{c}
		return named(nil)[dayNumber(at)]
	}
	names := []string{one(1, "", ""), one(2, "", ""), one(1, "mote", ""), one(1, "", "a.jsonl")}
	slices.Sort(names)
	if len(slices.Compact(names)) != 4 {
		t.Errorf("a day's name doesn't say whose it is: %q", names)
	}

	// a call out of the order of time is of its day too
	late := func(input int) map[int32]string {
		c := chunk(at, "thread")
		c.add(Row{Record: Record{Time: at.AddDate(0, 0, 1), Agent: "codex", Model: "m", Input: 1}}, "", 1, false)
		c.add(Row{Record: Record{Time: at.Add(time.Minute), Agent: "codex", Model: "m", Input: input}}, "", 2, false)
		sets = [3][]*rowChunk{1: {c}}
		return named(nil)
	}
	was, now = late(5), late(6)
	if len(was) != 2 || was[dayNumber(at)] == now[dayNumber(at)] || was[dayNumber(at)+1] != now[dayNumber(at)+1] {
		t.Errorf("a late call: %v, before %v", now, was)
	}

	// two files of the same rows aren't none
	var none, two daySum
	two.add(sha256.Sum256([]byte("a")))
	two.add(sha256.Sum256([]byte("a")))
	if none.name() == two.name() {
		t.Error("the same twice is nothing")
	}
}

// A day whose calls are all of a day beside it, a call sent before a
// midnight and answered after it, is known to have none.
func TestDayOfNoCallsIsCountedOnce(t *testing.T) {
	h := daysHistory(t, 9, 3, 0)
	at := time.Date(2026, 9, 23, 0, 0, 5, 0, time.Local)
	writeCodexCall(t, h.path(7, "night"), "night", "snight", `"vscode"`, "resp-night", "m", "low", at, 50, 10)
	Append(Record{Time: at.Add(-10 * time.Second), Agent: "codex", Provider: "openai", Model: "m", Input: 50, Output: 10, Status: 200, ResponseID: "resp-night", Session: "snight"})
	if page := h.counts("the first", Month, Filter{}, h.day(9), h.day(8), h.day(7), h.day(3)); page.Total != 4 {
		t.Fatalf("%d calls", page.Total)
	}
	h.counts("again", Month, Filter{})
}

// What isn't of whole days isn't put together of them, and the days are
// written after the catalog's answers they were priced by.
func TestDaysAreWhole(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	d := heatDiskRef{root: "r", meta: "m"}
	cut, since := time.Date(2026, 9, 28, 0, 0, 0, 0, time.Local), time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	of := func(d heatDiskRef, cut, since time.Time, hours bool) bool {
		pass := newCellPass(Month, Filter{}, now, true)
		pass.hours = hours
		_, _, ok := byDays(d, cut, since, Filter{}, pass, false, nil, [3][]*rowChunk{})
		return ok
	}
	if !of(d, cut, since, false) || !of(d, cut, time.Time{}, false) {
		t.Error("days of no calls aren't put together")
	}
	if of(d, cut, since, true) || of(d, cut, since.Add(time.Hour), false) || of(d, cut.Add(time.Hour), since, false) || of(heatDiskRef{}, cut, since, false) {
		t.Error("put together of days")
	}
	asks.Lock()
	path, dirty := asks.path, asks.dirty
	asks.path, asks.dirty = filepath.Join(t.TempDir(), "asks.json"), true
	asks.Unlock()
	of(d, cut, since, false)
	asks.Lock()
	written := !asks.dirty
	asks.path, asks.dirty = path, dirty
	asks.Unlock()
	if !written {
		t.Error("the days are written without the catalog's answers")
	}
}

// The chunks' days of files a page didn't ask for (another period's) are
// kept, up to a bound.
func TestChunkDaysOfOthersAreKept(t *testing.T) {
	pageHome(t)
	zone := &dayZone{loc: time.Local}
	name := zone.name()
	saved := func(d *chunkDays) int {
		d.zone = zone
		d.save(name)
		return len(chunkDaysRead(name).at)
	}
	first := &chunkDays{made: map[uint64][]chunkDay{}}
	for i := range uint64(100) {
		first.made[i+1] = []chunkDay{{day: 7}}
	}
	if n := saved(first); n != 100 {
		t.Fatalf("%d chunks written, want 100", n)
	}
	if n := saved(&chunkDays{kept: chunkDaysRead(name), made: map[uint64][]chunkDay{200: {{day: 7}}}}); n != 101 {
		t.Errorf("%d chunks after one more, want 101", n)
	}
	for i := range uint64(chunkDaysKept + 50) {
		first.made[1000+i] = []chunkDay{{day: 7}}
	}
	saved(first)
	asked := map[uint64]struct{}{1: {}}
	if n := saved(&chunkDays{kept: chunkDaysRead(name), asked: asked, made: map[uint64][]chunkDay{200: {{day: 7}}}}); n != chunkDaysKept+2 {
		t.Errorf("%d chunks kept, want %d", n, chunkDaysKept+2)
	}
	if _, ok := func() ([]chunkDay, bool) { f := chunkDaysRead(name); return f.get(1) }(); !ok {
		t.Error("the chunk asked for is gone")
	}
}

// Files damaged, cut short or another build's are counted again, and right.
func TestDamagedDaysAreCountedAgain(t *testing.T) {
	h := daysHistory(t, 20, 10, 5, 0)
	all := []int32{h.day(20), h.day(10), h.day(5)}
	h.page(Month, Filter{})
	files := func() []string {
		paths, _ := filepath.Glob(filepath.Join(dayFileDir(), "*"))
		return paths
	}
	if n := len(files()); n != 2 { // the page's and the effort's
		t.Fatalf("%d files of days", n)
	}
	for name, damage := range map[string]func([]byte) []byte{
		"cut":     func(b []byte) []byte { return b[:len(b)*2/3] },
		"empty":   func([]byte) []byte { return nil },
		"changed": func(b []byte) []byte { b[len(b)-9] ^= 1; return b },
		"older":   func(b []byte) []byte { return bytes.Replace(b, []byte("-1 "), []byte("-0 "), 1) },
	} {
		for _, path := range files() {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, damage(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h.counts(name, Month, Filter{}, all...)
		h.counts(name+" again", Month, Filter{})
	}
	for name, damage := range map[string]func([]byte) []byte{
		"cut":     func(b []byte) []byte { return b[:len(b)-5] },
		"empty":   func([]byte) []byte { return nil },
		"changed": func(b []byte) []byte { b[len(b)-8] ^= 1; return b }, // a day's number: only the sum tells
	} {
		b, err := os.ReadFile(chunkDaysPath())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chunkDaysPath(), damage(slices.Clone(b)), 0o600); err != nil {
			t.Fatal(err)
		}
		if n := len(chunkDaysRead((&dayZone{loc: time.Local}).name()).at); n != 0 {
			t.Errorf("the chunks' days %s: %d chunks read of it", name, n)
		}
		h.counts("the chunks' days "+name, Month, Filter{}) // read again: they say the same
		again, _ := os.ReadFile(chunkDaysPath())            // in another order
		if n := len(chunkDaysRead((&dayZone{loc: time.Local}).name()).at); len(again) != len(b) || n == 0 {
			t.Errorf("the chunks' days %s: %d of %d bytes written again, %d chunks", name, len(again), len(b), n)
		}
	}
}

// Only so many filters' days are kept, those asked last.
func TestDayFilesAreBounded(t *testing.T) {
	pageHome(t)
	var keys []string
	for i := range dayFilesKept + 3 {
		f := &dayFile{key: dayFileKey(fmt.Sprint(i), heatDiskRef{}, "", Filter{}, false), days: map[int32]*dayLine{}, dirty: true}
		f.save()
		at := time.Unix(int64(1_700_000_000+i), 0)
		if err := os.Chtimes(dayFilePath(f.key), at, at); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, f.key)
	}
	other := filepath.Join(dayFileDir(), "notes.txt")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &dayFile{key: keys[0], days: map[int32]*dayLine{}, dirty: true}
	f.save()
	kept := 0
	for i, key := range keys {
		_, err := os.Stat(dayFilePath(key))
		if err == nil {
			kept++
		}
		if want := i == 0 || i >= len(keys)-dayFilesKept+1; (err == nil) != want {
			t.Errorf("file %d: kept %v, want %v", i, err == nil, want)
		}
	}
	if _, err := os.Stat(other); err != nil || kept != dayFilesKept {
		t.Errorf("%d files kept, the other's %v", kept, err)
	}
}

// The days of a zone follow each other from midnight to midnight as a
// period's start and cut are read (time.Date), also where the clocks skip
// one or have it twice: every moment is of one day, the one around it.
func TestDayZoneDays(t *testing.T) {
	for _, name := range []string{"UTC", "Asia/Shanghai", "America/New_York", "America/Santiago", "America/Havana", "Asia/Beirut", "Australia/Lord_Howe", "Africa/Cairo", "Pacific/Apia", "Asia/Amman"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skip(err)
		}
		z := &dayZone{loc: loc}
		from := 2025
		if name == "Asia/Amman" { // its midnights came twice until 2021
			from = 2020
		}
		for at := time.Date(from, 1, 1, 0, 0, 0, 0, loc); at.Year() < from+2; at = at.Add(30 * time.Minute) {
			for _, x := range []time.Time{at, at.Add(-time.Nanosecond)} {
				day := z.of(x)
				y, m, d := x.Date()
				midnight := time.Date(y, m, d, 0, 0, 0, 0, loc)
				if want := dayNumber(x); day != want && midnight.Day() == d && midnight.Hour() == 0 && x.Sub(midnight) < 22*time.Hour && !x.Before(midnight) {
					t.Fatalf("%s: %s is of day %d, want %d", name, x, day, want)
				}
				if lo, hi := z.start(day), z.start(day+1); x.Before(lo) || !x.Before(hi) {
					t.Fatalf("%s: %s isn't in its day, %s to %s", name, x, lo, hi)
				}
			}
		}
	}
	if (&dayZone{loc: time.UTC}).name() == (&dayZone{loc: time.FixedZone("x", 3600)}).name() {
		t.Error("two zones of one name")
	}
}

// The day's warm-up runs again after an update that keeps the days in
// another form.
func TestIndexFormatsNameTheDays(t *testing.T) {
	for _, magic := range []string{chunkDaysMagic, pageDaysMagic} {
		if !strings.Contains(IndexFormats(), strings.TrimSpace(magic)) {
			t.Errorf("%q isn't among %q", magic, IndexFormats())
		}
	}
}
