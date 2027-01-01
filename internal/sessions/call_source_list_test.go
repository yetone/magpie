package sessions

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/testenv"
)

// sortedCallSources is CallSources as ListCallSources gives them.
func sortedCallSources() []*CallSource {
	var out []*CallSource
	for _, s := range CallSources() {
		out = append(out, &s)
	}
	slices.SortFunc(out, callSourceOrder)
	return out
}

func listedFiles(n int) []file {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).UnixNano()
	var fs []file
	for i := range n {
		// written in another order than they are listed in, some at one time
		fs = append(fs, file{agent: "claude", key: fmt.Sprint("claude:", i), path: fmt.Sprintf("/none/%05d.jsonl", i),
			size: int64(i), mod: modTime(at + int64(i*7919%n/3)*int64(time.Second))})
	}
	return fs
}

// However the files changed since the last list, the list made from it is
// the one made with none before it: the same sources in the same order, and
// the same Sum. What didn't change is shared, and the last list is left as
// it was, since a page may still be reading it.
func TestCallSourceListFollowsItsFiles(t *testing.T) {
	setupCalls(t)
	r := rand.New(rand.NewPCG(1, 2))
	fs := listedFiles(400)
	var kept []CallSource
	ids := map[string]CodexIdentity{"a": {ID: "a", Role: "main"}}
	l := (*CallSourceList)(nil).next(fs, kept, ids)
	next := 10000
	for round := range 300 {
		fs = slices.Clone(fs)
		touched := map[string]bool{}
		for range r.IntN(4) {
			i := r.IntN(len(fs))
			switch r.IntN(5) {
			case 0: // written to
				fs[i].size++
				fs[i].mod += modTime(r.IntN(200)) * modTime(time.Second)
				touched[fs[i].path] = true
			case 1: // some gone, more than are looked past at times
				fs = slices.Delete(fs, i, min(len(fs), i+1+r.IntN(2*sourceLookahead)))
			case 2: // new ones
				for range 1 + r.IntN(2*sourceLookahead) {
					next++
					f := file{agent: "codex", key: fmt.Sprint("codex:", next), path: fmt.Sprintf("/none/%05d.jsonl", next), size: 1, mod: fs[i].mod}
					fs = slices.Insert(fs, min(i, len(fs)), f)
				}
			case 3: // listed elsewhere
				j := r.IntN(len(fs))
				fs[i], fs[j] = fs[j], fs[i]
			case 4: // one kept, or none any more
				if kept = kept[:len(kept):len(kept)]; len(kept) > 3 {
					kept = kept[1:]
				} else {
					next++
					kept = append(kept, CallSource{Path: fmt.Sprint("kept:", next), Key: "kept:", Modified: fs[0].mod.Time()})
				}
			}
			if len(fs) < 50 {
				fs = append(fs, listedFiles(9000)[8000:8300]...)
			}
		}
		if r.IntN(8) == 0 {
			ids = map[string]CodexIdentity{"a": {ID: "a", Role: fmt.Sprint(round)}}
		}
		before := *l
		sources := slices.Clone(l.Sources)
		values := map[*CallSource]CallSource{}
		byPath := map[string]*CallSource{}
		for _, s := range l.Sources {
			values[s], byPath[s.Path] = *s, s
		}
		got, want := l.next(fs, kept, ids), (*CallSourceList)(nil).next(fs, kept, ids)
		if len(want.listed) != len(fs)+len(kept) {
			t.Fatalf("round %d: %d files listed of %d and %d kept", round, len(want.listed), len(fs), len(kept))
		}
		if !reflect.DeepEqual(got.listed, want.listed) {
			t.Fatalf("round %d: %d files listed, want %d", round, len(got.listed), len(want.listed))
		}
		if !reflect.DeepEqual(got.Sources, want.Sources) {
			t.Fatalf("round %d: another order than a list of its own", round)
		}
		if got.Sum != want.Sum || !reflect.DeepEqual(got.Identities, ids) {
			t.Fatalf("round %d: Sum %x, want %x", round, got.Sum, want.Sum)
		}
		if again := got.next(fs, kept, ids); again != got {
			t.Fatalf("round %d: another list of the same files", round)
		}
		if l.Sum != before.Sum || !slices.Equal(l.Sources, sources) {
			t.Fatalf("round %d: the last list was written to", round)
		}
		for s, v := range values {
			if *s != v {
				t.Fatalf("round %d: %s of the last list was written to", round, v.Path)
			}
		}
		l = got
	}
}

// A file that grew is the one source made new, wherever it is listed, and a
// file that came or went is all that differs.
func TestCallSourceListSharesTheRest(t *testing.T) {
	setupCalls(t)
	fs := listedFiles(2000)
	l := (*CallSourceList)(nil).next(fs, nil, nil)
	fresh := func(name string, fs []file, want int) {
		t.Helper()
		had := map[*CallSource]bool{}
		for _, s := range l.Sources {
			had[s] = true
		}
		next, n := l.next(fs, nil, nil), 0
		for _, s := range next.Sources {
			if !had[s] {
				n++
			}
		}
		if n != want || len(next.Sources) != len(fs) {
			t.Errorf("%s: %d sources made new of %d, want %d of %d", name, n, len(next.Sources), want, len(fs))
		}
		if next == l || next.Sum == l.Sum {
			t.Errorf("%s: the list is as it was", name)
		}
	}
	grown := slices.Clone(fs)
	grown[1000].size++
	fresh("one grew", grown, 1)
	fresh("one came first", slices.Insert(slices.Clone(fs), 0, file{path: "/none/new"}), 1)
	fresh("one went", slices.Delete(slices.Clone(fs), 500, 501), 0)
	if raceOn {
		return
	}
	if n := testenv.AllocsPerRun(20, func() { l.next(fs, nil, nil) }); n > 0 {
		t.Errorf("%v allocations to find nothing changed", n)
	}
}

// Sum changes with a file's path, size and time and with any identity, and
// only with those: the same ones give the same Sum however they were filled,
// and a field's end is not read as the next one's start.
func TestCallSourceListSum(t *testing.T) {
	setupCalls(t)
	many := func(from int) map[string]CodexIdentity {
		ids := map[string]CodexIdentity{}
		for i := range 5000 {
			k := fmt.Sprintf("019a%028d", (i+from)%5000)
			ids[k] = CodexIdentity{ID: k, Role: "main", RootSession: k}
		}
		return ids
	}
	fs := listedFiles(3)
	sum := func(fs []file, ids map[string]CodexIdentity) uint64 {
		return (*CallSourceList)(nil).next(fs, nil, ids).Sum
	}
	base := sum(fs, many(0))
	if sum(fs, many(1234)) != base {
		t.Error("the same identities, filled in another order, summed apart")
	}
	child, k := many(0), fmt.Sprintf("019a%028d", 4321)
	child[k] = CodexIdentity{ID: k, Role: "subagent", ParentSession: "p", RootSession: "p"}
	if sum(fs, child) == base {
		t.Error("a thread that became a subagent left Sum as it was")
	}
	if sum(fs, map[string]CodexIdentity{"t": {ID: "ab", Role: "c"}}) == sum(fs, map[string]CodexIdentity{"t": {ID: "a", Role: "bc"}}) {
		t.Error("a field's end was read as the next one's start")
	}
	for name, change := range map[string]func(*file){
		"path": func(f *file) { f.path += "x" },
		"size": func(f *file) { f.size++ },
		"time": func(f *file) { f.mod++ },
	} {
		other := slices.Clone(fs)
		change(&other[1])
		if sum(other, many(0)) == base {
			t.Errorf("another %s left Sum as it was", name)
		}
	}
}

// Asked again with nothing changed, the list is the one given before; a file
// written to since is in the next one; and the list goes with the listings
// it was made from.
func TestListCallSourcesKept(t *testing.T) {
	d := setupCalls(t)
	path := filepath.Join(d.codex, "sessions", "2026", "12", "01", "rollout-2026-12-01T01-02-03-0190bbbb-1111-7222-8333-444455556666.jsonl")
	meta := `{"timestamp":"2026-12-01T01:02:03Z","type":"session_meta","payload":{"id":"0190bbbb-1111-7222-8333-444455556666","cwd":"/work/a"}}`
	writeLines(t, path, meta)
	first := ListCallSources()
	if len(first.Sources) != 1 || first.Sources[0].Path != path || len(first.Identities) != 1 {
		t.Fatalf("%d sources, %d identities", len(first.Sources), len(first.Identities))
	}
	if ListCallSources() != first {
		t.Fatal("another list with nothing changed")
	}
	writeLines(t, path, meta, meta)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	then := ListCallSources()
	if then.Sum == first.Sum || then.Sources[0].Size != info.Size() || first.Sources[0].Size == info.Size() {
		t.Fatalf("written to: %d bytes listed, %d on disk, %d before", then.Sources[0].Size, info.Size(), first.Sources[0].Size)
	}
	forgetListings()
	if callSourceList.Load() != nil {
		t.Fatal("the list outlived the listings")
	}
	if again := ListCallSources(); again.Sum != then.Sum {
		t.Fatal("the same files gave another Sum once the list was let go")
	}
}

// The list is one hold: one probe vouches for every agent's folder, where
// each folder waited for its own (#11900); and what was written before the
// ask is in it.
func TestListCallSourcesProbesOnce(t *testing.T) {
	d := setupCalls(t)
	rollout := func(n int) string {
		return filepath.Join(d.codex, "sessions", "2026", "12", "01", fmt.Sprintf("rollout-2026-12-01T01-02-03-0190bbbb-1111-7222-8333-44445555666%d.jsonl", n))
	}
	meta := `{"timestamp":"2026-12-01T01:02:03Z","type":"session_meta","payload":{"id":"0190bbbb-1111-7222-8333-444455556666","cwd":"/work/a"}}`
	writeLines(t, rollout(0), meta)
	writeLines(t, filepath.Join(d.claude, "projects", "-work-a", "5b0c9b6e-2f0f-4b53-a3f1-0f3a7d1b1c11.jsonl"), `{"type":"user"}`)
	ListCallSources() // begins the watches
	for n := 1; n < 4; n++ {
		writeLines(t, rollout(n), meta)
		before := dirent.Mark()
		list := ListCallSources()
		probes := dirent.Mark() - before
		if len(list.Sources) != n+2 {
			t.Fatalf("%d sources with %d files written before the ask", len(list.Sources), n+2)
		}
		if probes > 1 || probes == 0 && runtime.GOOS == "darwin" {
			t.Fatalf("%d probes for one list, want 1", probes)
		}
	}
}

// Pages ask at once, and read the list they were given while another is made
// of it: -race fails when a list given is written to.
func TestListCallSourcesTogether(t *testing.T) {
	d := setupCalls(t)
	path := filepath.Join(d.codex, "sessions", "2026", "12", "01", "rollout-2026-12-01T01-02-03-0190bbbb-1111-7222-8333-444455556666.jsonl")
	line := `{"timestamp":"2026-12-01T01:02:03Z","type":"session_meta","payload":{"id":"0190bbbb-1111-7222-8333-444455556666","cwd":"/work/a"}}`
	writeLines(t, path, line)
	var wg sync.WaitGroup
	done := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				for _, s := range ListCallSources().Sources {
					_ = *s
				}
				select {
				case <-done:
					return
				default:
				}
			}
		})
	}
	lines := []string{line}
	for range 20 {
		lines = append(lines, line)
		writeLines(t, path, lines...)
		ListCallSources()
	}
	close(done)
	wg.Wait()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := ListCallSources(); len(l.Sources) != 1 || l.Sources[0].Size != info.Size() {
		t.Fatalf("%d sources after the last line", len(l.Sources))
	}
}

// What each Requests, heatmap or effort ask pays while an agent works: the
// list again after one session file was written to, 800 files in two agents'
// folders.
func BenchmarkListCallSourcesAppend(b *testing.B) {
	d := setupCalls(b)
	put := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("{\"type\":\"user\"}\n"), 0o600)
	}
	for i := 0; i < 400; i++ {
		put(filepath.Join(d.claude, "projects", fmt.Sprintf("-w-%d", i%40), fmt.Sprintf("5b0c9b6e-2f0f-4b53-a3f1-%012d.jsonl", i)))
		put(filepath.Join(d.codex, "sessions", "2026", "12", fmt.Sprintf("%02d", 1+i%28), fmt.Sprintf("rollout-2026-12-01T01-02-03-0190bbbb-1111-7222-8333-%012d.jsonl", i)))
	}
	hot := filepath.Join(d.claude, "projects", "-w-0", "5b0c9b6e-2f0f-4b53-a3f1-000000000000.jsonl")
	ListCallSources()
	b.ResetTimer()
	for b.Loop() {
		f, _ := os.OpenFile(hot, os.O_APPEND|os.O_WRONLY, 0o600)
		f.WriteString("{\"type\":\"user\"}\n")
		f.Close()
		ListCallSources()
	}
}
