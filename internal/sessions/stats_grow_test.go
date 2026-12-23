package sessions

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/dirent"
)

// statsWorld is session files a test changes as agents do: written to,
// begun, forked, handed to subagents and removed.
type statsWorld struct {
	t             *testing.T
	r             *rand.Rand
	claude, codex string
	now           time.Time
	n             int // for ids
	main          []*statsFile
	spawned       [][2]*statsFile // Codex threads whose parent doesn't name them yet
	forked        []*statsFile
}

type statsFile struct {
	path, id, parent string // parent: the Codex thread that spawned it
	codex, side      bool
	lines            []string
	at               time.Time
	cwd, entry, last string // last: the uuid of its last message
	in, out          int    // Codex's running totals
	subs             []*statsFile
}

// id is a random uuid, as Claude Code's are: one that isn't tells no fork.
func (w *statsWorld) id() string {
	w.n++
	return fmt.Sprintf("%08x-0000-4000-8000-%012x", w.n, w.r.IntN(1<<40))
}

func (w *statsWorld) save(f *statsFile) {
	w.t.Helper()
	made := []string{filepath.Dir(f.path)}
	for d := made[0]; ; made = append(made, d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		d = filepath.Dir(d)
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(f.path, []byte(strings.Join(f.lines, "\n")+"\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
	// by when it was last worked in, as a real one's is
	if err := os.Chtimes(f.path, f.at, f.at); err != nil {
		w.t.Fatal(err)
	}
	dirent.Changed(made...)
}

// remove removes a file and says so (dirent.Changed), as save does of what
// it writes: these tests are about what follows from a change, and the
// system's word of one can come late on a busy machine. internal/dirent's
// tests hold the watch to hearing it.
func (w *statsWorld) remove(path string) {
	os.Remove(path)
	dirent.Changed(filepath.Dir(path))
}

func (w *statsWorld) step(f *statsFile) time.Time {
	d := time.Duration(1+w.r.IntN(400)) * time.Second
	if w.r.IntN(12) == 0 {
		d = time.Duration(w.r.IntN(60)) * time.Hour
	}
	if f.at = f.at.Add(d); f.at.After(w.now) {
		f.at = w.now
	}
	return f.at
}

// turn is a prompt and its reply.
func (w *statsWorld) turn(f *statsFile) {
	at := w.step(f).UTC().Format(time.RFC3339Nano)
	if f.codex {
		f.in, f.out = f.in+100+w.r.IntN(900), f.out+w.r.IntN(200)
		if f.parent == "" { // a thread spawned has its parent's name for it
			f.lines = append(f.lines, fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"user_message","message":"ask %d"}}`, at, w.r.IntN(1000)))
		}
		f.lines = append(f.lines,
			fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":0,"output_tokens":%d,"total_tokens":%d}}}}`, at, f.in, f.out, f.in+f.out),
			fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"agent_message","message":"done"}}`, at))
		return
	}
	models := []string{"claude-opus-5-5", "claude-haiku-4-5-20251001", "renamed-model"}
	ask, reply := w.id(), w.id()
	parent := "null"
	if f.last != "" {
		parent = `"` + f.last + `"`
	}
	entry := ""
	if f.entry != "" {
		entry = `"entrypoint":"` + f.entry + `",`
	}
	f.lines = append(f.lines,
		fmt.Sprintf(`{"parentUuid":%s,"isSidechain":%v,%s"type":"user","message":{"role":"user","content":"ask %d"},"uuid":%q,"timestamp":%q,"cwd":%q,"sessionId":%q}`, parent, f.side, entry, w.r.IntN(1000), ask, at, f.cwd, f.id),
		fmt.Sprintf(`{"parentUuid":%q,"isSidechain":%v,"message":{"model":%q,"id":"msg_%s","type":"message","role":"assistant","content":[{"type":"text","text":"done"},{"type":"tool_use","id":"tool_%s","name":"Read","input":{}}],"usage":{"input_tokens":%d,"output_tokens":%d}},"requestId":"req_%s","type":"assistant","uuid":%q,"timestamp":%q,"cwd":%q,"sessionId":%q}`,
			ask, f.side, models[w.r.IntN(len(models))], reply, reply, 1+w.r.IntN(5000), 1+w.r.IntN(900), reply, reply, at, f.cwd, f.id))
	f.last = reply
}

func (w *statsWorld) begin(codex bool, parent *statsFile) *statsFile {
	f := &statsFile{id: w.id(), codex: codex, cwd: fmt.Sprintf("/work/%d", w.r.IntN(4)), at: w.now.Add(-time.Duration(w.r.IntN(40*24)) * time.Hour)}
	if w.r.IntN(6) == 0 {
		f.at = w.now.Add(-time.Duration(200*24+w.n) * time.Hour) // before any other
	}
	switch {
	case codex:
		f.path = filepath.Join(w.codex, "sessions", "2026", "09", "20", "rollout-2026-09-20T10-00-00-"+f.id+".jsonl")
		source := `"cli"`
		if parent != nil {
			f.parent, f.at = parent.id, parent.at
			source = `{"subagent":{"thread_spawn":{"parent_thread_id":"` + parent.id + `"}}}`
		}
		at := f.at.UTC().Format(time.RFC3339Nano)
		f.lines = append(f.lines,
			fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"session_id":%q,"cwd":%q,"source":%s}}`, at, f.id, f.id, f.cwd, source),
			fmt.Sprintf(`{"timestamp":%q,"type":"turn_context","payload":{"model":"gpt-6-astra","cwd":%q}}`, at, f.cwd))
	case parent != nil:
		f.side, f.at, f.cwd = true, parent.at, parent.cwd
		f.path = filepath.Join(strings.TrimSuffix(parent.path, ".jsonl"), "subagents", "agent-"+f.id+".jsonl")
		f.id = parent.id
	default:
		if w.r.IntN(4) == 0 {
			f.entry = "claude-desktop"
		}
		f.path = filepath.Join(w.claude, "projects", "-work", f.id+".jsonl")
	}
	w.turn(f)
	return f
}

// fork is f resumed in a session of its own: the same messages, each with
// the new session's id, and maybe a turn more.
func (w *statsWorld) fork(f *statsFile) *statsFile {
	g := *f
	g.id, g.subs = w.id(), nil
	g.path = filepath.Join(filepath.Dir(f.path), g.id+".jsonl")
	g.lines = nil
	for _, l := range f.lines {
		g.lines = append(g.lines, strings.ReplaceAll(l, `"sessionId":"`+f.id, `"sessionId":"`+g.id))
	}
	for range w.r.IntN(3) {
		w.turn(&g)
	}
	return &g
}

// change does one thing an agent or its user does to the files.
func (w *statsWorld) change() string {
	if len(w.main) == 0 {
		w.main = append(w.main, w.begin(false, nil))
		w.save(w.main[0])
		return "begin"
	}
	i := w.r.IntN(len(w.main))
	f := w.main[i]
	switch n := w.r.IntN(20); {
	case n < 9:
		w.turn(f)
		w.save(f)
		return "turn"
	case n < 11 && len(f.subs) > 0:
		g := f.subs[w.r.IntN(len(f.subs))]
		w.turn(g)
		w.save(g)
		return "subagent's turn"
	case n < 13:
		g := w.begin(w.r.IntN(2) == 0, nil)
		w.save(g)
		w.main = append(w.main, g)
		return "begin"
	case n < 15:
		by := f
		if f.codex && len(f.subs) > 0 && w.r.IntN(2) == 0 {
			by = f.subs[w.r.IntN(len(f.subs))] // a thread of its thread's
		}
		g := w.begin(f.codex, by)
		w.save(g)
		f.subs = append(f.subs, g)
		if f.codex {
			w.spawned = append(w.spawned, [2]*statsFile{by, g})
			if w.r.IntN(2) == 0 {
				w.name()
			}
		}
		return "spawn"
	case n < 16 && len(w.spawned) > 0:
		w.name()
		return "name"
	case n < 17 && !f.codex:
		g := w.fork(f)
		w.save(g)
		w.main, w.forked = append(w.main, g), append(w.forked, f)
		return "fork"
	case n < 18 && !f.codex && w.r.IntN(2) == 0:
		// opened in Claude Desktop since
		f.entry = "claude-desktop"
		w.turn(f)
		w.save(f)
		return "desktop"
	case n < 18:
		f.cwd = fmt.Sprintf("/work/%d", w.r.IntN(4))
		if !f.codex {
			// moved with /cd
			f.lines = append(f.lines, fmt.Sprintf(`{"type":"relocated","relocatedCwd":%q,"sessionId":%q}`, f.cwd, f.id))
		}
		w.turn(f)
		w.save(f)
		return "folder"
	case n < 19 && len(f.subs) > 0 && w.r.IntN(2) == 0:
		j := w.r.IntN(len(f.subs))
		w.remove(f.subs[j].path)
		f.subs = append(f.subs[:j], f.subs[j+1:]...)
		return "remove subagent"
	case n < 19 && len(w.main) > 6:
		if j := slices.Index(w.main, w.forkedOne()); j >= 0 {
			i, f = j, w.main[j]
		}
		w.remove(f.path)
		if w.r.IntN(2) == 0 {
			for _, g := range f.subs {
				w.remove(g.path)
			}
		}
		w.main = append(w.main[:i], w.main[i+1:]...)
		return "remove"
	case w.r.IntN(2) == 0:
		// written over with less of it, a day of it gone maybe
		f.lines = f.lines[:max(2, len(f.lines)/2)]
		w.save(f)
		return "cut"
	default:
		// the same line again: the file is another, what it says is not
		f.lines = append(f.lines, `{"type":"summary","leafUuid":"none"}`)
		w.save(f)
		return "nothing"
	}
}

// name has a Codex thread's parent say what it spawned it for.
func (w *statsWorld) name() {
	by, g := w.spawned[0][0], w.spawned[0][1]
	w.spawned = w.spawned[1:]
	w.nameIt(by, g)
}

func (w *statsWorld) nameIt(by, g *statsFile) {
	if _, err := os.Stat(by.path); err != nil {
		return // removed since
	}
	at, call := w.step(by).UTC().Format(time.RFC3339Nano), w.id()
	by.lines = append(by.lines,
		fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"function_call","name":"spawn_agent","call_id":%q,"arguments":"{\"task_name\":\"task_%d\",\"message\":\"go\"}"}}`, at, call, w.r.IntN(100)),
		fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"item_completed","item":{"type":"SubAgentActivity","kind":"started","id":%q,"agent_thread_id":%q}}}`, at, call, g.id))
	w.save(by)
}

// forkedOne is, half the time, a session another was forked from.
func (w *statsWorld) forkedOne() *statsFile {
	if len(w.forked) == 0 || w.r.IntN(2) == 0 {
		return nil
	}
	return w.forked[w.r.IntN(len(w.forked))]
}

// statsInFull is what reading the ranges again, with nothing kept, gives.
func statsInFull(ranges []int, now time.Time, alias func(string) string) ([]Stats, map[string]bool) {
	mu.Lock()
	held := keptStats
	keptStats = statsHeld{}
	mu.Unlock()
	st, native := statsKept(ranges, now, true, alias, "names")
	mu.Lock()
	keptStats = held
	mu.Unlock()
	return st, native
}

// TestStatsGrown: the ranges brought up to date from the files that changed
// are the ranges read from every file again, whatever agents did to the
// files, and most changes are followed without reading them all again
// (#2278).
func TestStatsGrown(t *testing.T) {
	steps := 60
	if raceOn || testing.Short() {
		steps = 20
	}
	alias := func(m string) string { return strings.TrimPrefix(m, "renamed-") }
	ranges := []int{0, 7, 30}
	for seed := range uint64(4) {
		claude, codex := setup(t)
		now := time.Now()
		w := &statsWorld{t: t, r: rand.New(rand.NewPCG(seed, 2278)), claude: claude, codex: codex, now: now.Add(-time.Minute)}
		for range 25 {
			w.change()
		}
		was, _ := statsKept(ranges, now, true, alias, "names")
		followed, did := 0, map[string]int{}
		for i := range steps {
			var what []string
			for range 1 + w.r.IntN(3)/2 {
				what = append(what, w.change())
			}
			got, native := statsKept(ranges, now, true, alias, "names")
			for j := range ranges {
				if sharesDays(got[j], was[j]) {
					followed++
				}
			}
			for _, k := range what {
				did[k]++
			}
			was = got
			want, wantNative := statsInFull(ranges, now, alias)
			for j := range ranges {
				if d := statsDiffer(got[j], want[j]); d != "" {
					t.Fatalf("seed %d, change %d %v, range %d: %s", seed, i, what, ranges[j], d)
				}
			}
			if !reflect.DeepEqual(native, wantNative) {
				t.Fatalf("seed %d, change %d %v: native %v\nread again %v", seed, i, what, native, wantNative)
			}
		}
		if all := steps * len(ranges); followed < all/2 {
			t.Errorf("seed %d: %d of %d ranges were brought up to date, the rest read again", seed, followed, all)
		}
		t.Logf("seed %d: %d ranges of %d reads followed: %v", seed, followed, steps, did)
	}
}

// sharesDays reports whether a has a day that is b's own, not one read
// again.
func sharesDays(a, b Stats) bool {
	for _, d := range a.Days {
		if i, ok := slices.BinarySearchFunc(b.Days, d.Date, func(d Day, date string) int { return strings.Compare(d.Date, date) }); ok &&
			len(d.Usage) > 0 && len(b.Days[i].Usage) > 0 && &d.Usage[0] == &b.Days[i].Usage[0] {
			return true
		}
	}
	return false
}

// statsDiffer says where two ranges' Stats differ, "" when nowhere.
func statsDiffer(a, b Stats) string {
	if a.From != b.From || a.To != b.To {
		return fmt.Sprintf("%s to %s, want %s to %s", a.From, a.To, b.From, b.To)
	}
	if !reflect.DeepEqual(a.Keys, b.Keys) {
		return fmt.Sprintf("sessions %v\nwant %v", a.Keys, b.Keys)
	}
	for i := range a.Sessions {
		if !reflect.DeepEqual(a.Sessions[i], b.Sessions[i]) {
			return fmt.Sprintf("session %+v\nwant %+v", a.Sessions[i], b.Sessions[i])
		}
	}
	if len(a.Days) != len(b.Days) {
		return fmt.Sprintf("%d days, want %d", len(a.Days), len(b.Days))
	}
	for i := range a.Days {
		if !reflect.DeepEqual(a.Days[i], b.Days[i]) {
			return fmt.Sprintf("day %+v\nwant %+v", a.Days[i], b.Days[i])
		}
	}
	if !reflect.DeepEqual(a, b) {
		return "elsewhere"
	}
	return ""
}

// TestStatsGrownCheaply: a session written to between two reads costs what
// is said of it and its day, not every session put together again (#2278).
func TestStatsGrownCheaply(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	claude, codex := setup(t)
	now := time.Now()
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(1, 2278)), claude: claude, codex: codex, now: now.Add(-time.Minute)}
	// enough of them that what a pass makes whatever changed is little of it
	for range 1500 {
		w.save(w.begin(false, nil))
	}
	f := w.begin(false, nil)
	w.save(f)
	ranges := []int{0, 7, 30}
	statsKept(ranges, now, true, nil, "")
	made := func(read func()) uint64 {
		var a, z runtime.MemStats
		runtime.ReadMemStats(&a)
		read()
		runtime.ReadMemStats(&z)
		return z.Mallocs - a.Mallocs
	}
	full := made(func() { statsInFull(ranges, now, nil) })
	grown := ^uint64(0)
	for range 5 {
		w.turn(f)
		w.save(f)
		grown = min(grown, made(func() { statsKept(ranges, now, true, nil, "") }))
	}
	t.Logf("%d objects for a session that grew, %d for every one", grown, full)
	if grown*3 > full {
		t.Fatalf("%d objects made for a session that grew, %d reading every one", grown, full)
	}
}

// TestStatsGrownCases: the changes few files make, each followed and read
// as reading every file again reads it.
func TestStatsGrownCases(t *testing.T) {
	ranges := []int{0, 7, 30}
	for _, c := range []struct {
		name string
		// set makes the files, and what it gives changes them
		set    func(w *statsWorld) func()
		copies int // there are then
	}{
		{"a branch whose first session went", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			for _, f := range []*statsFile{f, g} { // both went on
				w.turn(f)
				w.save(f)
			}
			return func() { w.remove(f.path) }
		}, 0},
		{"a copy kept in another session", func(w *statsWorld) func() {
			f := w.of(false, 2)
			w.save(w.begin(false, f))
			a, b := w.fork(f), w.fork(f)
			for _, g := range []*statsFile{a, b} {
				w.turn(g)
				w.save(g)
			}
			return func() {
				g := w.fork(a)
				w.turn(g)
				w.save(g)
			}
		}, 2},
		{"a subagent left when its session went", func(w *statsWorld) func() {
			f := w.begin(false, nil)
			f.lines, f.last, f.at, f.entry = nil, "", w.now.Add(-90*time.Hour), "claude-desktop"
			w.turn(f)
			w.save(f)
			g := w.begin(false, f)
			g.at = w.now // on a day its session has nothing on
			w.turn(g)
			w.save(g)
			return func() { w.remove(f.path) }
		}, 0},
		{"a thread named again", func(w *statsWorld) func() {
			f := w.of(true, 2)
			g := w.begin(true, f)
			w.save(g)
			w.nameIt(f, g)
			return func() { w.nameIt(f, g) }
		}, 0},
		{"a thread whose parent, a thread itself, went", func(w *statsWorld) func() {
			f := w.of(true, 2)
			g := w.begin(true, f)
			h := w.begin(true, g)
			w.save(g)
			w.save(h)
			return func() { w.remove(g.path) }
		}, 0},
		{"a day gone from a file", func(w *statsWorld) func() {
			f := w.begin(false, nil)
			f.lines, f.last, f.at = nil, "", w.now.Add(-50*time.Hour)
			w.turn(f)
			n := len(f.lines)
			f.at = w.now
			w.turn(f)
			w.save(f)
			return func() {
				f.lines = f.lines[:n]
				w.save(f)
			}
		}, 0},
		{"the first day gone", func(w *statsWorld) func() {
			f := w.begin(false, nil)
			f.lines, f.last, f.at = nil, "", w.now.Add(-200*24*time.Hour)
			w.turn(f)
			w.save(f)
			return func() { w.remove(f.path) }
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude, codex := setup(t)
			now := time.Now()
			w := &statsWorld{t: t, r: rand.New(rand.NewPCG(4, 2278)), claude: claude, codex: codex, now: now.Add(-time.Minute)}
			w.of(false, 4) // which nothing changes
			change := c.set(w)
			was, _ := statsKept(ranges, now, true, nil, "")
			change()
			got, _ := statsKept(ranges, now, true, nil, "")
			want, _ := statsInFull(ranges, now, nil)
			for i := range want {
				if d := statsDiffer(got[i], want[i]); d != "" {
					t.Errorf("range %d: %s", ranges[i], d)
				}
			}
			if reflect.DeepEqual(want, was) {
				t.Error("nothing changed")
			}
			if !sharesDays(got[2], was[2]) {
				t.Error("every file was read again")
			}
			if n := len(keptStats.from.copies); c.copies != n {
				t.Errorf("%d copies, want %d", n, c.copies)
			}
		})
	}
}

// of is a session of n turns.
func (w *statsWorld) of(codex bool, n int) *statsFile {
	f := w.begin(codex, nil)
	f.at = w.now.Add(-30 * time.Hour)
	for range n - 1 {
		w.turn(f)
	}
	w.save(f)
	return f
}

// TestStatsGrownLastMoved: a range leaves out a file last at work before
// it, whatever its days: as that moves in or out of the range, every day of
// the file does, not only those that changed.
func TestStatsGrownLastMoved(t *testing.T) {
	claude, codex := setup(t)
	now := time.Now()
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(3, 2278)), claude: claude, codex: codex, now: now.Add(-time.Minute)}
	f := w.of(false, 1)
	f.lines, f.last, f.at = nil, "", now.Add(-50*time.Hour)
	w.turn(f)
	w.save(f)
	ranges := []int{7, 0}
	statsKept(ranges, now, true, nil, "")
	for _, last := range []time.Time{now.AddDate(0, 0, -20), now.Add(-time.Hour)} {
		mu.Lock()
		c := *cache[f.path]
		c.Last = last
		cache[f.path] = &c
		mu.Unlock()
		got, _ := statsKept(ranges, now, true, nil, "")
		want, _ := statsInFull(ranges, now, nil)
		for i := range want {
			if d := statsDiffer(got[i], want[i]); d != "" {
				t.Fatalf("last at work %s, range %d: %s", last.Format(time.DateOnly), ranges[i], d)
			}
		}
	}
}

// TestStatsRangeLetGo: a range no read asks for any more isn't brought up
// to date with the others.
func TestStatsRangeLetGo(t *testing.T) {
	claude, codex := setup(t)
	now := time.Now()
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(2, 2278)), claude: claude, codex: codex, now: now.Add(-time.Minute)}
	f := w.begin(false, nil)
	w.save(f)
	statsKept([]int{0, 7, 30}, now, true, nil, "")
	mu.Lock()
	r := keptStats.ranges[30]
	r.asked = r.asked.Add(-2 * rangeKeptFor)
	keptStats.ranges[30] = r
	mu.Unlock()
	w.turn(f)
	w.save(f)
	statsKept([]int{0}, now, true, nil, "")
	mu.Lock()
	defer mu.Unlock()
	if _, ok := keptStats.ranges[30]; ok || len(keptStats.ranges) != 2 {
		t.Fatalf("%d ranges kept, the one let go among them: %v", len(keptStats.ranges), ok)
	}
}

// TestChangedFiles: what came, went and changed between two listings, and a
// listing in another order, which is read again.
func TestChangedFiles(t *testing.T) {
	of := func(s string) (fs []file) {
		for _, p := range strings.Fields(s) {
			// a letter, and how large it is
			fs = append(fs, file{agent: "claude", key: "claude:" + p[:1], path: p[:1], size: int64(len(p)), main: true})
		}
		return
	}
	for _, c := range []struct {
		was, now, gone, came string
		moved, not           bool
	}{
		{was: "a b c", now: "a b c"},
		{was: "a b c", now: "a bb c", gone: "b", came: "bb"},
		{was: "a b c", now: "a b c d", came: "d", moved: true},
		{was: "a b c", now: "d a b c", came: "d", moved: true},
		{was: "a b c", now: "a c", gone: "b", moved: true},
		{was: "a b c", now: "a b", gone: "c", moved: true},
		{was: "a b c d", now: "a e f cc d", gone: "b c", came: "e f cc", moved: true},
		{was: "a b c", now: "", gone: "a b c", moved: true},
		{was: "", now: "a", came: "a", moved: true},
		{was: "a b c", now: "b a c", not: true},
		{was: "a b c", now: "b c a", not: true},
	} {
		var kept []keptFile
		for _, f := range of(c.was) {
			kept = append(kept, keptFileOf(f))
		}
		files := of(c.now)
		got, ok := changedFiles(kept, files)
		if ok == c.not {
			t.Errorf("%q to %q: followed %v", c.was, c.now, ok)
			continue
		}
		if c.not {
			continue
		}
		var gone, came []string
		for _, f := range got.was {
			gone = append(gone, strings.Repeat(f.path, int(f.size)))
		}
		for _, j := range got.now {
			came = append(came, strings.Repeat(files[j].path, int(files[j].size)))
		}
		if strings.Join(gone, " ") != c.gone || strings.Join(came, " ") != c.came || got.moved != c.moved {
			t.Errorf("%q to %q: %q went, %q came, moved %v", c.was, c.now, gone, came, got.moved)
		}
	}
}
