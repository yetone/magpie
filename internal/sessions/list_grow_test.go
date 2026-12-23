package sessions

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/settings"
)

// listInFull is the listing made anew, with nothing kept, and its rows'
// places.
func listInFull(limit int) ([]Session, []listPlace) {
	mu.Lock()
	held := keptList
	keptList = listKept{}
	mu.Unlock()
	out := listSessions(limit)
	mu.Lock()
	places := keptList.places
	keptList = held
	mu.Unlock()
	return out, places
}

// listedNow is the listing, whether the one kept was brought up to date for
// it rather than made anew, and what it differs in from one made anew.
func listedNow(limit int) (out []Session, followed bool, differ string) {
	mu.Lock()
	at := keptList.at
	mu.Unlock()
	out = listSessions(limit)
	mu.Lock()
	followed = !at.IsZero() && keptList.at.Equal(at)
	places := slices.Clone(keptList.places)
	mu.Unlock()
	want, wantPlaces := listInFull(limit)
	for i := range min(len(out), len(want)) {
		if !reflect.DeepEqual(out[i], want[i]) {
			return out, followed, fmt.Sprintf("row %d: %+v\nwant %+v", i, out[i], want[i])
		}
	}
	if len(out) != len(want) {
		return out, followed, fmt.Sprintf("%d rows, want %d", len(out), len(want))
	}
	if !reflect.DeepEqual(places, wantPlaces) {
		return out, followed, fmt.Sprintf("places %v\nwant %v", places, wantPlaces)
	}
	return out, followed, ""
}

// TestListGrown: the listing brought up to date from the files that changed
// is the one made of every file, whatever agents did to the files, and most
// changes are followed without listing them all again (#2278).
func TestListGrown(t *testing.T) {
	steps := 30
	if raceOn || testing.Short() {
		steps = 10
	}
	for seed := range uint64(6) {
		limit := All
		if seed%2 == 1 {
			limit = 12 // cut: there are more
		}
		claude, codex := setup(t)
		w := &statsWorld{t: t, r: rand.New(rand.NewPCG(seed, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
		for range 25 {
			w.change()
		}
		listSessions(limit)
		follow, did := 0, map[string]int{}
		for i := range steps {
			var what []string
			for range 1 + w.r.IntN(3)/2 {
				what = append(what, w.change())
			}
			_, followed, d := listedNow(limit)
			if d != "" {
				t.Fatalf("seed %d, change %d %v: %s", seed, i, what, d)
			}
			if followed {
				follow++
			}
			for _, k := range what {
				did[k]++
			}
		}
		if follow < steps*3/4 {
			t.Errorf("seed %d: %d of %d listings were brought up to date, the rest made anew", seed, follow, steps)
		}
		t.Logf("seed %d: %d of %d listings followed: %v", seed, follow, steps, did)
	}
}

// TestListGrownCases: the changes few files make, each followed and listed
// as listing every file again lists it.
func TestListGrownCases(t *testing.T) {
	for _, c := range []struct {
		name string
		// set makes the files, and what it gives changes them
		set func(w *statsWorld) func()
	}{
		{"a branch whose first session went", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			for _, f := range []*statsFile{f, g} { // both went on
				w.turn(f)
				w.save(f)
			}
			return func() { w.remove(f.path) }
		}},
		{"a branch whose first session was named", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			for _, f := range []*statsFile{f, g} {
				w.turn(f)
				w.save(f)
			}
			return func() {
				f.lines = append(f.lines, fmt.Sprintf(`{"type":"custom-title","customTitle":"Named since","sessionId":%q}`, f.id))
				w.save(f)
			}
		}},
		{"a branch whose first session is in one folder less", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			for _, f := range []*statsFile{f, g} {
				w.turn(f)
				w.save(f)
			}
			twin := *f
			twin.path = filepath.Join(w.claude, "projects", "-a", f.id+".jsonl")
			w.save(&twin)
			return func() { w.remove(twin.path) }
		}},
		{"a copy that went on", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			g.lines = g.lines[:len(f.lines)]
			w.save(g)
			return func() {
				for range 2 {
					w.turn(f)
					w.turn(g)
				}
				w.save(f)
				w.save(g)
			}
		}},
		{"the session a copy is kept in gone", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			g.lines = g.lines[:len(f.lines)]
			w.save(g)
			return func() { w.remove(f.path) }
		}},
		{"the copy gone", func(w *statsWorld) func() {
			f := w.of(false, 3)
			g := w.fork(f)
			g.lines = g.lines[:len(f.lines)]
			w.save(g)
			return func() { w.remove(g.path) }
		}},
		{"a thread named by its parent", func(w *statsWorld) func() {
			f := w.of(true, 2)
			g := w.begin(true, f)
			w.save(g)
			return func() { w.nameIt(f, g) }
		}},
		{"a thread whose parent, a thread itself, went", func(w *statsWorld) func() {
			f := w.of(true, 2)
			g := w.begin(true, f)
			h := w.begin(true, g)
			w.save(g)
			w.save(h)
			return func() { w.remove(g.path) }
		}},
		{"the last active cut to before the rest", func(w *statsWorld) func() {
			f := w.begin(false, nil)
			f.lines, f.last, f.at = nil, "", w.now.Add(-300*24*time.Hour)
			w.turn(f)
			n, at := len(f.lines), f.at
			f.at = w.now
			w.turn(f)
			w.save(f)
			return func() {
				f.lines, f.at = f.lines[:n], at
				w.save(f)
			}
		}},
		{"sessions last active together", func(w *statsWorld) func() {
			f := w.of(false, 1)
			var twins []*statsFile
			for range 6 {
				g := *f
				g.id = w.id()
				g.path = filepath.Join(filepath.Dir(f.path), g.id+".jsonl")
				g.lines = nil
				for _, l := range f.lines { // no fork of f: its messages are its own
					l = strings.ReplaceAll(l, f.id, g.id)
					g.lines = append(g.lines, strings.ReplaceAll(l, f.last, w.id()))
				}
				twins = append(twins, &g)
			}
			w.save(twins[0])
			w.save(twins[3])
			w.save(twins[5])
			return func() {
				w.save(twins[4])
				w.save(twins[1])
				w.save(twins[2])
				w.remove(twins[3].path)
				// by when its file changed, not its key
				twins[5].at = twins[5].at.Add(time.Hour)
				w.save(twins[5])
			}
		}},
		{"every session gone but one", func(w *statsWorld) func() {
			var fs []*statsFile
			for range 5 {
				fs = append(fs, w.of(false, 1))
			}
			return func() {
				for _, f := range fs {
					w.remove(f.path)
				}
			}
		}},
		{"many begun at once", func(w *statsWorld) func() {
			return func() {
				for i := range 40 {
					w.save(w.begin(i%3 == 0, nil))
				}
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude, codex := setup(t)
			w := &statsWorld{t: t, r: rand.New(rand.NewPCG(4, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
			w.of(false, 4) // which nothing changes
			change := c.set(w)
			before := treesAsWere(t, claude, codex)
			was, made, _ := listing(All, -1)
			change()
			// a page that has the one before is given this one, and one that
			// has this one isn't again
			_, now, same := listing(All, made)
			if same {
				t.Error("the listing is said to be the one before")
			}
			if _, _, same := listing(All, now); !same {
				t.Error("made again though nothing changed since")
			}
			got, followed, d := listedNow(All)
			if d != "" {
				t.Error(d)
			}
			if reflect.DeepEqual(got, was) {
				t.Error("nothing changed")
			}
			if !followed {
				t.Error("every session was listed again")
			}
			if len(keptList.files) != len(allFiles()) {
				t.Errorf("%d files kept of %d", len(keptList.files), len(allFiles()))
			}
			// and back: from what it is made of now, not from what it was
			before()
			got, followed, d = listedNow(All)
			if d != "" {
				t.Errorf("the files as they were: %s", d)
			}
			if !reflect.DeepEqual(got, was) {
				t.Error("the files as they were aren't listed as they were")
			}
			if !followed {
				t.Error("every session was listed again for the files as they were")
			}
		})
	}
}

// treesAsWere gives what puts the files under dirs back as they are now.
func treesAsWere(t *testing.T, dirs ...string) func() {
	t.Helper()
	type was struct {
		b  []byte
		at time.Time
	}
	read := func() map[string]was {
		files := map[string]was{}
		for _, dir := range dirs {
			err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				b, err := os.ReadFile(path)
				files[path] = was{b, fi.ModTime()}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		return files
	}
	before := read()
	return func() {
		t.Helper()
		now := read()
		for path := range now {
			if _, ok := before[path]; !ok {
				os.Remove(path)
				dirent.Changed(filepath.Dir(path))
			}
		}
		for path, f := range before {
			if n, ok := now[path]; ok && bytes.Equal(n.b, f.b) && n.at.Equal(f.at) {
				continue
			}
			if err := os.WriteFile(path, f.b, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, f.at, f.at); err != nil {
				t.Fatal(err)
			}
			dirent.Changed(filepath.Dir(path))
		}
	}
}

// A copy is told of in the row of the session it is kept in and has none of
// its own, in a listing made anew and in one followed.
func TestListGrownCopyHasNoRow(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(4, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	w.of(false, 4)
	f := w.of(false, 3)
	listing(All, -1)
	g := w.fork(f)
	g.lines = g.lines[:len(f.lines)] // and no turn more
	w.save(g)
	check := func(how string) {
		t.Helper()
		out, _, _ := listing(All, -1)
		var rows []string
		for _, s := range out {
			if s.ID == f.id || s.ID == g.id {
				rows = append(rows, s.ID+" also "+strings.Join(s.Copies, ","))
			}
		}
		// of two that hold each other's messages the later is the row
		if !slices.Equal(rows, []string{g.id + " also " + f.id}) {
			t.Errorf("%s: rows %q, want %s's alone, naming %s", how, rows, g.id, f.id)
		}
	}
	made := keptList.made
	check("followed")
	if keptList.made != made+1 {
		t.Errorf("listed anew, not followed")
	}
	forgetKeptList()
	check("anew")
}

// TestListGrownAntigravityGone: two Antigravity databases holding one
// response count it once, and the one left counts it once the other goes.
func TestListGrownAntigravityGone(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(8, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	w.of(false, 1)
	home := filepath.Join(filepath.Dir(claude), "home")
	const first, second = "b9eace9a-b15a-4dde-a440-b52e02016fa5", "b9eace9a-b15a-4dde-a440-b52e02016fa6"
	a, b := antigravityFixture(t, home, first), antigravityFixture(t, home, second)
	for i, path := range []string{a, b} {
		at := w.now.Add(time.Duration(i-10) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	listSessions(All)
	out, _, d := listedNow(All) // both are read again once
	if d != "" {
		t.Fatal(d)
	}
	// the one written to first counts it, and reading them makes each a
	// write-ahead log, in either order
	gone, left := a, "antigravity:"+second
	was := keptRow(t, out, left).Tokens
	if one := keptRow(t, out, "antigravity:"+first).Tokens; one == was {
		t.Fatalf("each counts %+v, the response both hold too", was)
	} else if one.sum() < was.sum() {
		gone, left, was = b, "antigravity:"+first, one
	}
	w.remove(gone)
	out, _, d = listedNow(All)
	if d != "" {
		t.Fatal(d)
	}
	if now := keptRow(t, out, left).Tokens; now.sum() <= was.sum() {
		t.Fatalf("counts %+v, and %+v with the other there", now, was)
	}
}

// TestListGrownAtItsLimit: a listing cut at its limit is brought up to date
// while it stays full, made anew when it doesn't, as what comes after it
// isn't known, and one that grows past it is cut.
func TestListGrownAtItsLimit(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(5, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	var fs []*statsFile
	for range 5 {
		fs = append(fs, w.of(false, 1))
	}
	limit := len(listSessions(All)) - 2
	listSessions(limit)
	next := func(what string, follow bool) []Session {
		t.Helper()
		out, followed, d := listedNow(limit)
		if d != "" {
			t.Fatalf("%s: %s", what, d)
		}
		if followed != follow {
			t.Fatalf("%s: brought up to date %v, want %v", what, followed, follow)
		}
		return out
	}
	write := func(f *statsFile, at time.Time) {
		f.at = at
		w.turn(f)
		w.save(f)
	}
	last := func() string { return keptList.last.key }

	write(fs[0], w.now)
	next("one listed went on", true)
	f := w.begin(false, nil)
	f.lines, f.last = nil, ""
	was := last()
	write(f, w.now.Add(time.Second))
	next("one begun, the last left out for it", true)
	if last() == was {
		t.Fatalf("%s is the last still", was)
	}
	g := w.begin(false, nil)
	g.lines, g.last = nil, ""
	write(g, w.now.Add(-900*24*time.Hour))
	next("one begun after the last", true)
	write(g, w.now.Add(2*time.Second))
	next("one left out went on", true)
	w.remove(g.path)
	next("one listed gone", false)
	h := w.begin(false, nil)
	h.lines, h.last = nil, ""
	write(h, w.now.Add(3*time.Second))
	next("one more begun", true)
	w.remove(h.path)
	g.lines, g.last = nil, ""
	write(g, w.now.Add(-900*24*time.Hour))
	next("one listed gone, and one written to after the last", false)
	w.remove(g.path)
	for _, f := range fs[:3] {
		w.remove(f.path)
	}
	if out := next("all listed now", false); len(out) != limit {
		t.Fatalf("%d rows, want %d", len(out), limit)
	}
	w.remove(f.path)
	if out := next("fewer than its limit", false); len(out) != limit-1 {
		t.Fatalf("%d rows, want %d", len(out), limit-1)
	}
	for i, n := range []int{limit, limit, limit} {
		w.of(false, 1)
		if out := next(fmt.Sprintf("%d begun since", i+1), true); len(out) != n || keptList.cut != (i > 0) {
			t.Fatalf("%d rows, want %d, cut %v", len(out), n, keptList.cut)
		}
	}
}

// TestListGrownAsksAgain: what the rows made again got from the prices and
// from Codex's names, and what starts agy's, is asked again as the whole
// listing's is.
func TestListGrownAsksAgain(t *testing.T) {
	claude, codex := setup(t)
	AgyStart = nil
	t.Cleanup(func() { AgyStart = nil })
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(6, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	listSessions(All)

	f := w.begin(false, nil)
	for i := range f.lines {
		f.lines[i] = strings.NewReplacer("claude-opus-5-5", "new-model", "claude-haiku-4-5-20251001", "new-model", "renamed-model", "new-model").Replace(f.lines[i])
	}
	w.save(f)
	g := w.of(true, 1)
	listed := func(key string) Session {
		t.Helper()
		out, _, d := listedNow(All)
		if d != "" {
			t.Fatal(d)
		}
		return keptRow(t, out, key)
	}
	out, followed, d := listedNow(All)
	if d != "" || !followed {
		t.Fatalf("followed %v: %s", followed, d)
	}
	row := keptRow(t, out, "claude:"+f.id)
	if row.Cost != 0 {
		t.Fatalf("cost %v with no price", row.Cost)
	}

	was := PriceOf
	PriceOf = func(s settings.Settings, m string) (catalog.Price, bool) {
		if m == "new-model" {
			return catalog.Price{Input: 1, Output: 1}, true
		}
		return was(s, m)
	}
	if c := listed("claude:" + f.id).Cost; c == 0 {
		t.Error("a price known since isn't asked for")
	}
	// each let go of what was kept: grown again before the next
	again := func() {
		t.Helper()
		w.turn(g)
		w.save(g)
		if _, followed, d := listedNow(All); d != "" || !followed {
			t.Fatalf("followed %v: %s", followed, d)
		}
	}
	again()
	line := fmt.Sprintf("{\"id\":%q,\"thread_name\":\"Named in Codex\",\"updated_at\":%q}\n", g.id, time.Now().UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(filepath.Join(codex, "session_index.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := listed("codex:" + g.id).Title; got != "Named in Codex" {
		t.Errorf("Codex's thread is titled %q", got)
	}
	again()
	// the first of agy's come since
	copyTree(t, "testdata/agy-sessions", filepath.Join(filepath.Dir(claude), "home", ".gemini", "antigravity-cli"))
	again()
	AgyStart = func() string { return "agy --model 'magpie/x'" }
	if got := listed("agy:" + agyNoRow).Resume; got != "agy --model 'magpie/x' --conversation "+agyNoRow {
		t.Errorf("agy resumes with %q", got)
	}
}

// TestListGrownKeepsCallersRows: a listing given out isn't the kept one,
// and doesn't change as that is brought up to date.
func TestListGrownKeepsCallersRows(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(7, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	var fs []*statsFile
	for range 8 {
		fs = append(fs, w.of(false, 1))
	}
	made := listSessions(All) // the one made anew
	kept := listSessions(All) // the one kept
	was := slices.Clone(made)
	f := fs[len(fs)-1]
	f.at = w.now
	w.turn(f)
	w.save(f)
	w.remove(fs[2].path)
	if _, followed, d := listedNow(All); d != "" || !followed {
		t.Fatalf("followed %v: %s", followed, d)
	}
	if !reflect.DeepEqual(made, was) || !reflect.DeepEqual(kept, was) {
		t.Fatal("the rows a caller has changed")
	}
}

// TestListGrownCheaply: a session written to between two listings costs its
// own row, not every session's (#2278). The rows made are counted, not the
// objects: those are the whole process's, and reading the folder and the
// cache's save behind the listing made more of them than the bar left on
// Linux (#11189).
func TestListGrownCheaply(t *testing.T) {
	claude, codex := setup(t)
	w := &statsWorld{t: t, r: rand.New(rand.NewPCG(1, 2278)), claude: claude, codex: codex, now: time.Now().Add(-time.Minute)}
	const others = 40
	for range others {
		w.save(w.begin(false, nil))
	}
	f := w.begin(false, nil)
	w.save(f)
	listSessions(All)
	made := func(read func()) int {
		mu.Lock()
		was := rowsMade
		mu.Unlock()
		read()
		mu.Lock()
		defer mu.Unlock()
		return rowsMade - was
	}
	if n := made(func() { listInFull(All) }); n <= others {
		t.Fatalf("%d rows made listing every session, want over %d", n, others)
	}
	for range 5 {
		w.turn(f)
		w.save(f)
		if n := made(func() { listSessions(All) }); n != 1 {
			t.Fatalf("%d rows made for one session that grew, want 1", n)
		}
	}
}
