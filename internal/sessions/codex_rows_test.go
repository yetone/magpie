package sessions

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// parsedIdentities is the identities read out of the parses, as they were
// before the table: every rollout parsed.
func parsedIdentities() map[string]CodexIdentity {
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	files := append(codexFiles(), wslFiles("codex")...)
	refresh(files, nil)
	return codexIdentitiesBuilt(codexIdentitiesFrom(files))
}

// noParses saves what is parsed and lets it go, and the table with table.
func noParses(t *testing.T, table bool) {
	t.Helper()
	saved()
	if gone, _ := dropParses(0, !table); !gone {
		t.Fatal("the parses weren't let go")
	}
	if table {
		codexRows.drop()
	}
}

// identitiesWithoutParses is CodexIdentities, which must not have loaded the
// parses.
func identitiesWithoutParses(t *testing.T) map[string]CodexIdentity {
	t.Helper()
	got := CodexIdentities()
	mu.Lock()
	defer mu.Unlock()
	if loaded {
		t.Fatal("the parses were loaded for the identities")
	}
	return got
}

func sameIdentities(t *testing.T, when string, got, want map[string]CodexIdentity) {
	t.Helper()
	if len(want) == 0 {
		t.Fatalf("%s: no identities to compare with", when)
	}
	if !maps.Equal(got, want) {
		t.Fatalf("%s:\n got %+v\nwant %+v", when, got, want)
	}
}

const spawnedBy = `{"subagent":{"thread_spawn":{"parent_thread_id":%q,"depth":1}}}`

// The identities come from a table of their own, with none of the parses
// loaded, and are what the parses give, whatever happens to the rollouts.
func TestCodexIdentitiesWithoutParses(t *testing.T) {
	d := setupCalls(t)
	roll := func(id, source, parent string, more ...string) string {
		return codexIdentityRollout(t, d.codex, id, append([]string{codexIdentityMeta(t, id, "s", source, parent, ""), codexIdentityUsage(1, "r-"+id, "s", "")}, more...)...)
	}
	main := roll("main", `"cli"`, "")
	child := roll("child", fmt.Sprintf(spawnedBy, "main"), "")
	gone := roll("gone", `"exec"`, "")
	roll("disagrees", fmt.Sprintf(spawnedBy, "main"), "other")
	plain := codexIdentityRollout(t, d.codex, "plain", codexIdentityUsage(2, "r-plain", "s", ""))
	noID := codexIdentityRollout(t, d.codex, "no-id", codexIdentityMeta(t, "", "s", `"cli"`, "", ""), codexIdentityUsage(3, "r-no", "s", ""))

	want := parsedIdentities()
	noParses(t, true)
	first := identitiesWithoutParses(t)
	sameIdentities(t, "filled from sessions.json", first, want)
	if first["child"].RootSession != "main" || first["disagrees"].Role != codexRoleUnknown {
		t.Fatalf("the rollouts don't say what the test is about: %+v", first)
	}

	add := func(path string, lines ...string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	var newer string
	steps := []struct {
		name string
		do   func()
	}{
		{"a rollout grew", func() { add(main, codexIdentityUsage(4, "r-4", "s", "")) }},
		{"one grew by another thread's session_meta", func() { add(child, codexIdentityMeta(t, "copied", "s", `"cli"`, "", "")) }},
		{"one said who it is later on", func() { add(plain, codexIdentityMeta(t, "plain", "s", fmt.Sprintf(spawnedBy, "child"), "", "")) }},
		{"one with an empty id grew", func() { add(noID, codexIdentityUsage(5, "r-5", "s", "")) }},
		{"one is gone", func() {
			if err := os.Remove(gone); err != nil {
				t.Fatal(err)
			}
		}},
		{"new ones", func() {
			newer = roll("aaa-new", fmt.Sprintf(spawnedBy, "child"), "")
			roll("zzz-new", `"cli"`, "")
		}},
		{"a new one grew", func() { add(newer, codexIdentityUsage(5, "r-6", "s", "")) }},
		{"a second rollout of one thread, disagreeing", func() {
			codexIdentityRollout(t, d.codex, "child-2", codexIdentityMeta(t, "child", "s", fmt.Sprintf(spawnedBy, "aaa-new"), "", ""))
		}},
		{"one written over by another thread", func() {
			writeLines(t, main, codexIdentityMeta(t, "other-main", "s", `"cli"`, "", ""), codexIdentityUsage(6, "r-6", "s", ""), codexIdentityUsage(7, "r-7", "s", ""))
		}},
		{"one cut short", func() { writeLines(t, child, codexIdentityMeta(t, "child-cut", "s", `"cli"`, "", "")) }},
	}
	for _, s := range steps {
		s.do()
		got := identitiesWithoutParses(t)
		if again := identitiesWithoutParses(t); reflect.ValueOf(got).UnsafePointer() != reflect.ValueOf(again).UnsafePointer() {
			t.Fatalf("%s: built again with nothing changed", s.name)
		}
		want := parsedIdentities()
		sameIdentities(t, s.name, got, want)
		noParses(t, false)
	}
	if !maps.Equal(first, want) {
		t.Fatal("identities handed out were written to")
	}
}

// A rollout that grows isn't read again: not its start once it said who it
// is, not what was looked through before.
func TestCodexIdentityOfAGrowingRolloutIsNotReadAgain(t *testing.T) {
	d := setupCalls(t)
	known := codexIdentityRollout(t, d.codex, "known", codexIdentityMeta(t, "known", "s", `"cli"`, "", ""), codexIdentityUsage(1, "r-1", "s", ""))
	unsaid := codexIdentityRollout(t, d.codex, "unsaid", codexIdentityUsage(1, "r-2", "s", ""))
	codexIdentityRollout(t, d.codex, "still", codexIdentityMeta(t, "still", "s", `"cli"`, "", ""))
	parsedIdentities()
	noParses(t, true)
	read := map[string]int64{}
	scanHook = func(path string, off int64) { read[path] = off }
	t.Cleanup(func() { scanHook = nil })
	identitiesWithoutParses(t)
	if len(read) != 0 {
		t.Fatalf("read with every rollout in sessions.json: %v", read)
	}
	size := func(path string) int64 {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	for i := range 3 {
		before := size(unsaid)
		for _, path := range []string{known, unsaid} {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(f, codexIdentityUsage(2+i, "r", "s", ""))
			f.Close()
		}
		clear(read)
		identitiesWithoutParses(t)
		if want := map[string]int64{unsaid: before}; !maps.Equal(read, want) {
			t.Fatalf("growth %d: read %v, want %v", i, read, want)
		}
	}
	if err := os.Remove(known); err != nil {
		t.Fatal(err)
	}
	clear(read)
	if got := identitiesWithoutParses(t); len(got) != 2 || len(read) != 0 {
		t.Fatalf("with one gone: %v, and read %v", got, read)
	}
}

// With no index to fill the table from, or one a table can't be read from,
// the rollouts are parsed, and what they say is the same.
func TestCodexIdentitiesParsedWithNoIndex(t *testing.T) {
	d := setupCalls(t)
	codexIdentityRollout(t, d.codex, "main", codexIdentityMeta(t, "main", "s", `"cli"`, "", ""))
	codexIdentityRollout(t, d.codex, "child", codexIdentityMeta(t, "child", "s", fmt.Sprintf(spawnedBy, "main"), "", ""))
	want := parsedIdentities()
	noParses(t, true)
	good, err := os.ReadFile(CachePath())
	if err != nil {
		t.Fatal(err)
	}
	index, ok := readCacheBinary(good)
	if !ok {
		t.Fatal("the index wasn't read")
	}
	encoded := func(change func(*cacheFile)) []byte {
		c := index
		c.Parsers = maps.Clone(index.Parsers)
		change(&c)
		var b bytes.Buffer
		if err := encodeCache(&b, c); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for name, b := range map[string][]byte{
		"none":                   nil,
		"json":                   []byte(`{"version":30,"files":{}}`),
		"cut short":              good[:len(good)-3],
		"with bytes after it":    append(slices.Clone(good), 0),
		"another version's":      encoded(func(c *cacheFile) { c.Version = cacheBeforePeaks - 1 }),
		"another codex parser's": encoded(func(c *cacheFile) { c.Parsers["codex"]-- }),
	} {
		t.Run(name, func(t *testing.T) {
			noParses(t, true)
			os.Remove(CachePath())
			if b != nil {
				if err := os.WriteFile(CachePath(), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := CodexIdentities()
			if !loaded {
				t.Fatal("the rollouts weren't parsed")
			}
			sameIdentities(t, name, got, want)
		})
	}
	// another time zone's index says who the rollouts are all the same
	noParses(t, true)
	if err := os.WriteFile(CachePath(), encoded(func(c *cacheFile) { c.Zone = "elsewhere" }), 0o600); err != nil {
		t.Fatal(err)
	}
	sameIdentities(t, "another zone", identitiesWithoutParses(t), want)
}

// Many new rollouts are read side by side, and too many are parsed, as a page
// of sessions will want them.
func TestCodexIdentitiesOfManyNewRollouts(t *testing.T) {
	d := setupCalls(t)
	add := func(from, to int) {
		for i := from; i < to; i++ {
			id := fmt.Sprintf("t%04d", i)
			codexIdentityRollout(t, d.codex, id, codexIdentityMeta(t, id, "s", fmt.Sprintf(spawnedBy, fmt.Sprintf("t%04d", i/2)), "", ""))
		}
	}
	add(0, 3)
	parsedIdentities()
	noParses(t, true)
	add(3, 60)
	got := identitiesWithoutParses(t)
	sameIdentities(t, "57 new ones", got, parsedIdentities())
	noParses(t, false)
	add(60, 61+codexRowsReadMost)
	got = CodexIdentities()
	mu.Lock()
	parsed := loaded
	mu.Unlock()
	if !parsed {
		t.Fatalf("%d new rollouts weren't parsed", codexRowsReadMost+1)
	}
	sameIdentities(t, "many new ones", got, parsedIdentities())
}

// A rollout that can't be read keeps what it said, and is read once it can
// be.
func TestCodexIdentityKeptWhileUnreadable(t *testing.T) {
	d := setupCalls(t)
	path := codexIdentityRollout(t, d.codex, "main", codexIdentityMeta(t, "main", "s", `"cli"`, "", ""))
	parsedIdentities()
	noParses(t, true)
	identitiesWithoutParses(t)
	files := slices.Clone(codexFiles())
	writeLines(t, path, codexIdentityMeta(t, "someone-else", "s", `"cli"`, "", ""), codexIdentityUsage(1, "r", "s", ""))
	grown := codexFiles()
	aside := path + ".aside"
	if err := os.Rename(path, aside); err != nil {
		t.Fatal(err)
	}
	if got := codexIdentitiesOf(grown); got["main"].Role != codexRoleMain {
		t.Fatalf("forgotten while its file couldn't be read: %+v", got)
	}
	if err := os.Rename(aside, path); err != nil {
		t.Fatal(err)
	}
	if got := codexIdentitiesOf(grown); got["someone-else"].Role != codexRoleMain || len(got) != 1 {
		t.Fatalf("not read once it could be: %+v", got)
	}
	// one kept as it was by a distro that isn't running isn't opened
	files[0].cold, files[0].size = true, 1
	codexRows.drop()
	codexIdentitiesOf(grown)
	scanHook = func(path string, _ int64) { t.Errorf("read %s, whose distro is off", path) }
	t.Cleanup(func() { scanHook = nil })
	if got := codexIdentitiesOf(files); len(got) != 1 {
		t.Fatalf("a cold rollout: %+v", got)
	}
}

// The walk over sessions.json reads of a record what state reads of it.
func TestCodexRowsReadWhatStateReads(t *testing.T) {
	setupCalls(t)
	c := richCache(t)
	c.Parsers = parseVersions
	want := make([]file, 0, len(c.Files))
	for path, s := range c.Files {
		if s != nil {
			s.Agent = "codex"
			s.Mod = max(s.Mod, 1) // a file's time is never 0
		}
		want = append(want, file{agent: "codex", key: "codex:" + filepath.Base(path), path: path})
	}
	conflict := *c.Files["/full"]
	conflict.StateMore = &StateMore{CodexIdentityConflict: true}
	c.Files["/conflict"] = &conflict
	want = append(want, file{agent: "codex", key: "codex:conflict", path: "/conflict"})
	c.Files["/another's"] = &state{Agent: "claude", Size: 1, Mod: 2, Last: time.Unix(9, 0)}
	want = append(want, file{agent: "codex", key: "codex:x", path: "/another's"})
	var b bytes.Buffer
	if err := encodeCache(&b, c); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	table := &codexTable{}
	if !table.fill(want) {
		t.Fatal("not filled")
	}
	known, conflicts, late := 0, 0, 0
	for i, f := range want {
		s := c.Files[f.path]
		row, from := table.rows[i], table.ids.from[i]
		wantRow, wantFrom := codexRow{path: f.path, size: -1}, codexIdentityFrom{key: f.key}
		if s != nil && s.Agent == "codex" {
			wantRow = codexRow{path: f.path, size: s.Size, mod: s.Mod, off: s.Off, head: s.Head, headSize: s.HeadSize}
			if s.CodexIdentity != nil {
				wantRow.off, wantFrom.identity, wantFrom.known, wantFrom.conflict = -1, *s.CodexIdentity, true, s.more().CodexIdentityConflict
				known++
			}
			if wantFrom.conflict {
				conflicts++
			}
		}
		if row != wantRow || from != wantFrom {
			t.Fatalf("%q:\n got %+v %+v\nwant %+v %+v", f.path, row, from, wantRow, wantFrom)
		}
		if s == nil {
			continue
		}
		f.size, f.mod = s.Size, modOf(time.Unix(0, s.Mod))
		wantLate := time.Time{}
		if !s.Last.IsZero() && s.Last.Sub(time.Unix(0, s.Mod)) >= time.Second {
			wantLate = s.Last
			late++
		}
		if got := lateLineOf(&f); !got.Equal(wantLate) {
			t.Fatalf("%q: last line %v, want %v", f.path, got, wantLate)
		}
	}
	if known < 2 || conflicts != 1 || late < 3 {
		t.Fatalf("%d identities, %d conflicts and %d late files: the fixture says too little", known, conflicts, late)
	}
}

// A file whose time is before its last line is known for one without the
// parses too, and a rollout just grown with its time held back is taken to
// be.
func TestLateLinesKnownWithoutParses(t *testing.T) {
	d := setupCalls(t)
	path := codexIdentityRollout(t, d.codex, "late", codexIdentityMeta(t, "late", "s", `"cli"`, "", ""), codexIdentityUsage(60, "r-1", "s", ""))
	old := callT0.Add(-48 * time.Hour)
	hold := func() {
		t.Helper()
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	hold()
	latest := func() time.Time {
		t.Helper()
		resetCalls() // which know when a rollout's last call was
		sources, _ := CallSourcesAndCodexIdentities()
		for _, s := range sources {
			if s.Path == path {
				return s.Latest
			}
		}
		t.Fatal("the rollout isn't a source")
		return time.Time{}
	}
	parsedIdentities()
	want := latest()
	if !want.After(callT0) {
		t.Fatalf("the parses say %v", want)
	}
	noParses(t, true)
	if got := latest(); !got.Equal(want) {
		t.Fatalf("filled from sessions.json: %v, want %v", got, want)
	}
	parsedIdentities()
	lateLines.Lock()
	lateLines.at = nil
	lateLines.Unlock()
	noParses(t, false)
	if got := latest(); !got.Equal(want) {
		t.Fatalf("after the parses went: %v, want %v", got, want)
	}
	grow := func(at int) time.Time {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(f, codexIdentityUsage(at, "r-2", "s", ""))
		f.Close()
		hold()
		return time.Now()
	}
	// grown since its parse, which then goes
	parsedIdentities()
	before := grow(120)
	CodexIdentities()
	noParses(t, false)
	if got := latest(); got.Before(before) {
		t.Fatalf("grown since its parse: %v, want then", got)
	}
	before = grow(180)
	got := latest()
	if got.Before(before) {
		t.Fatalf("grown with its time held back: %v, want now", got)
	}
	if again := latest(); !again.Equal(got) {
		t.Fatalf("another answer with nothing changed: %v, then %v", got, again)
	}
	mu.Lock()
	defer mu.Unlock()
	if loaded {
		t.Fatal("the parses were loaded")
	}
}

// A disk that keeps whole seconds says nearly every file's last line is after
// its time. Those aren't noted one by one, and a call in that second is found
// all the same.
func TestCallInTheSecondOfAWholeSecondFile(t *testing.T) {
	d := setupCalls(t)
	at := callT0.Add(700 * time.Millisecond)
	path := codexIdentityRollout(t, d.codex, "whole", codexIdentityMeta(t, "whole", "s", `"cli"`, "", ""),
		strings.Replace(codexIdentityUsage(0, "r-1", "s", ""), stamp(0), at.Format(time.RFC3339Nano), 1))
	if err := os.Chtimes(path, callT0, callT0); err != nil {
		t.Fatal(err)
	}
	parsedIdentities()
	mu.Lock()
	s := cache[path]
	mu.Unlock()
	if s == nil || !s.Last.Equal(at) {
		t.Fatalf("the rollout's last line isn't in its time's second: %+v", s)
	}
	for name, drop := range map[string]bool{"after the parses went": false, "filled from sessions.json": true} {
		noParses(t, drop)
		CodexIdentities()
		if n := len(lateLines.at); n != 0 {
			t.Fatalf("%s: %d files noted", name, n)
		}
		resetCalls()
		if err := os.RemoveAll(callCacheDir()); err != nil {
			t.Fatal(err)
		}
		if got := Calls(callT0.Add(600 * time.Millisecond)); len(got) != 1 {
			t.Fatalf("%s: %d calls, want the one in the file's second", name, len(got))
		}
		parsedIdentities()
	}
}

// The identities and the folders' listings stay while a page asks for them,
// though the parses have rested and go; ForgetParses lets go of them too.
func TestCodexRowsStayWhileAsked(t *testing.T) {
	d := setupCalls(t)
	codexIdentityRollout(t, d.codex, "main", codexIdentityMeta(t, "main", "s", `"cli"`, "", ""))
	parsedIdentities()
	saved()
	cacheKept.off = false
	cacheArmed, rowsArmed := cacheKept.armed.Swap(true), codexRowsKept.armed.Swap(true) // no timers
	t.Cleanup(func() {
		cacheKept.off = true
		cacheKept.armed.Store(cacheArmed)
		codexRowsKept.armed.Store(rowsArmed)
		codexRowsKept.last.Store(0)
	})
	filled := func() bool {
		codexRows.Lock()
		defer codexRows.Unlock()
		return codexRows.filled
	}
	first := CodexIdentities()
	rested := time.Now().Add(-2 * cacheIdle).UnixNano()
	cacheKept.last.Store(rested)
	if !dropIdleCache() || loaded {
		t.Fatal("rested parses kept")
	}
	if !filled() || len(codexIdentityMemo.kept) == 0 {
		t.Fatal("the identities went with the parses, though just asked")
	}
	if again := CodexIdentities(); reflect.ValueOf(again).UnsafePointer() != reflect.ValueOf(first).UnsafePointer() {
		t.Fatal("read again")
	}
	if RestParses() {
		t.Fatal("RestParses let go of nothing, and says it did")
	}
	parsedIdentities()
	CodexIdentities()
	if !RestParses() || loaded {
		t.Fatal("RestParses kept the parses")
	}
	if !filled() || len(codexIdentityMemo.kept) == 0 {
		t.Fatal("RestParses let go of the identities, though just asked")
	}
	if !ForgetParses() || filled() || len(codexIdentityMemo.kept) != 0 {
		t.Fatal("ForgetParses kept the identities")
	}
	if ForgetParses() {
		t.Fatal("ForgetParses let go of nothing, and says it did")
	}
	// rested themselves, they go with the parses
	parsedIdentities()
	CodexIdentities()
	cacheKept.last.Store(rested)
	codexRowsKept.last.Store(rested)
	if !dropIdleCache() || filled() || len(codexIdentityMemo.kept) != 0 {
		t.Fatal("rested identities kept")
	}
	// or alone
	CodexIdentities()
	codexRowsKept.last.Store(rested)
	codexRowsIdleCheck()
	if filled() || len(codexIdentityMemo.kept) != 0 {
		t.Fatal("rested identities kept with no parses loaded")
	}
	codexRowsKept.armed.Store(true)
	CodexIdentities()
	Reset()
	if filled() {
		t.Fatal("Reset kept the identities")
	}
}
