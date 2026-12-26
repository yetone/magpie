package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// packedThenGone is a Claude session whose file was packed, copied to
// another project's folder (live, listed again there) and removed: its
// pack goes on holding it. One more call of the session is kept from a
// file of before.
func packedThenGone(t *testing.T) (path, live string) {
	t.Helper()
	claude, _ := manageSetup(t)
	Reset()
	t.Cleanup(Reset)
	path = filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
	packFile(t, path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	live = filepath.Join(claude, "projects", "-work-moved", mgCC+".jsonl")
	if err := os.MkdirAll(filepath.Dir(live), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(live, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	other := Call{Time: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC), Agent: "claude", Session: mgCC, Model: "m", Tokens: Tokens{Input: 7, Output: 1}}
	if _, err := keepCallNumbers([]Call{other}, ""); err != nil {
		t.Fatal(err)
	}
	return path, live
}

func packFile(t *testing.T, path string) {
	t.Helper()
	for _, f := range callSources() {
		if f.path != path {
			continue
		}
		if ride := callsAlong(f, nil); ride == nil || parseWith(f, nil, ride) == nil {
			t.Fatal("fixture did not parse")
		}
		flushCallPack()
		if _, ok := packedCalls(path); !ok {
			t.Fatal("fixture was not packed")
		}
		return
	}
	t.Fatalf("%s is not listed", path)
}

// countRelisted counts dropRelisted's reads of path.
func countRelisted(t *testing.T, path string) *int {
	t.Helper()
	n, was := new(int), readRelisted
	readRelisted = func(f file, source bool) *callFile {
		if f.path == path {
			*n++
		}
		return was(f, source)
	}
	t.Cleanup(func() { readRelisted = was })
	return n
}

func sweepDue() {
	callsMu.Lock()
	callSwept = time.Time{}
	callsMu.Unlock()
}

// monthsAsWritten is each month file's bytes and time.
func monthsAsWritten(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range keptMonthFiles() {
		b, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(f.path)
		if err != nil {
			t.Fatal(err)
		}
		out[f.path] = st.ModTime().String() + string(b)
	}
	if len(out) == 0 {
		t.Fatal("no month file")
	}
	return out
}

func sameMonths(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for p, s := range a {
		if b[p] != s {
			return false
		}
	}
	return true
}

// A start after a session file went neither keeps its calls again nor
// reads the live files of its session again, and leaves the month files
// as they are: written twice, they were another source to the Requests
// page, which counted the whole history again on every start.
func TestGoneMatchedOnceAcrossStarts(t *testing.T) {
	_, live := packedThenGone(t)
	CallSources()
	if n := len(keptCallsOf(time.Time{}, "claude")); n != 1 {
		t.Fatalf("%d calls kept, want only the one no live file has", n)
	}
	was := monthsAsWritten(t)
	marks, err := os.ReadFile(keptMarksPath(callCacheDir()))
	if err != nil {
		t.Fatal(err)
	}
	reads := countRelisted(t, live)
	for start := range 3 {
		Reset()
		CallSources()
		if *reads != 0 {
			t.Fatalf("start %d read the live file %d times", start+2, *reads)
		}
		if !sameMonths(was, monthsAsWritten(t)) {
			t.Fatalf("start %d wrote the month files", start+2)
		}
	}
	// a live file that grew is matched again
	f, err := os.OpenFile(live, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	Reset()
	CallSources()
	if *reads != 1 {
		t.Fatalf("the live file that grew was read %d times, want 1", *reads)
	}
	// a session in use grows every few seconds: its mark waits
	if b, err := os.ReadFile(keptMarksPath(callCacheDir())); err != nil || string(b) != string(marks) {
		t.Fatalf("the marks were written for one file that grew (%v)", err)
	}
	// marks of other kept calls than the file's don't: a start with the
	// file as it was would match everything again
	other := Call{Time: time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC), Agent: "claude", Session: mgCC, Model: "m", Tokens: Tokens{Input: 8, Output: 1}}
	if _, err := keepCallNumbers([]Call{other}, ""); err != nil {
		t.Fatal(err)
	}
	CallSources()
	*reads = 0
	Reset()
	CallSources()
	if *reads != 0 {
		t.Fatalf("read %d times on the start after the kept calls changed", *reads)
	}
}

// The kept calls something else changed (a backup restored, the folder
// removed) get back what a pack still holds of the files gone, on a start
// and in the magpie that runs.
func TestGoneKeptAgainOnceLost(t *testing.T) {
	for _, tc := range []string{"on a start", "while it runs"} {
		t.Run(tc, func(t *testing.T) {
			claude, _ := manageSetup(t)
			Reset()
			t.Cleanup(Reset)
			path := filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
			packFile(t, path)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			sweepDue()
			CallSources()
			want := len(keptCallsOf(time.Time{}, "claude"))
			if want == 0 {
				t.Fatal("nothing kept of the file gone")
			}
			for _, f := range keptMonthFiles() {
				if err := os.Remove(f.path); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "on a start" {
				Reset()
			} else {
				// its next change of the kept calls finds them another's
				other := Call{Time: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC), Agent: "codex", Session: mgCX, Model: "m", Tokens: Tokens{Input: 7, Output: 1}}
				if _, err := keepCallNumbers([]Call{other}, ""); err != nil {
					t.Fatal(err)
				}
				sweepDue()
			}
			CallSources()
			if n := len(keptCallsOf(time.Time{}, "claude")); n != want {
				t.Fatalf("%d calls kept, want %d", n, want)
			}
		})
	}
}

// A file gone, put back and gone again is kept again: put back, its calls
// are taken out of the kept ones.
func TestGoneAgainKeptAgain(t *testing.T) {
	for _, restart := range []bool{false, true} {
		claude, _ := manageSetup(t)
		Reset()
		t.Cleanup(Reset)
		path := filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
		packFile(t, path)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		next := func() {
			if restart {
				Reset()
			}
			sweepDue()
			CallSources()
		}
		kept := func() int { return len(keptCallsOf(time.Time{}, "claude")) }
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		next()
		want := kept()
		if want == 0 {
			t.Fatal("nothing kept of the file gone")
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
			t.Fatal(err)
		}
		next()
		if n := kept(); n != 0 {
			t.Fatalf("restart %v: %d calls kept of a file put back", restart, n)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		next()
		if n := kept(); n != want {
			t.Fatalf("restart %v: %d calls kept of a file gone again, want %d", restart, n, want)
		}
	}
}

// The Requests page, its heatmap and Codex's effort list the sources at
// once: the files are matched by one of them.
func TestRelistedReadOnceAtOnce(t *testing.T) {
	_, live := packedThenGone(t)
	CallSources() // the file gone is kept first: a sweep between two reads is another match
	f, err := os.OpenFile(live, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	reads := countRelisted(t, live)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { CallSources() })
	}
	wg.Wait()
	if *reads != 1 {
		t.Fatalf("four listings at once read the live file %d times, want 1", *reads)
	}
}

// Marks of files no longer listed, and of sessions no longer packed, go.
func TestKeptMarksBounded(t *testing.T) {
	var r relisted
	var fs []file
	for i := range 100 {
		fs = append(fs, file{path: filepath.Join("/p", string(rune('a'+i%26)), time.Duration(i).String()), size: int64(i)})
	}
	r.mark(fs, 1, 1)
	r.prune(fs[:3], 3)
	if n := len(r.files); n != 3 {
		t.Fatalf("%d files marked, want the 3 listed", n)
	}
	var next relisted
	next.load(r.take(1), 1)
	grown, later := fs[2], fs[2]
	grown.size++
	later.mod = modOf(time.Unix(1, 0))
	if !next.has(fs[2], 1) || next.has(fs[2], 2) || next.has(fs[3], 1) || next.has(grown, 1) || next.has(later, 1) {
		t.Fatal("the marks read back aren't of the files marked")
	}

	manageSetup(t)
	Reset()
	t.Cleanup(Reset)
	loadKeptMarks(callCacheDir())
	if err := os.MkdirAll(callCacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	markGoneKept(map[string]int64{"/a": 1})
	markGoneKept(map[string]int64{"/b": 2})
	if b, err := os.ReadFile(keptMarksPath(callCacheDir())); err != nil || !strings.Contains(string(b), `"/b":2`) {
		t.Fatalf("a session marked kept wasn't written: %s (%v)", b, err)
	}
	pruneGoneMarks(map[string]*packRef{"/a": {}})
	if !goneIsKept("/a", 1) || goneIsKept("/a", 2) || goneIsKept("/b", 2) {
		t.Fatalf("marked %v, want /a only", keptMarks.gone)
	}
	sweepDue()
	CallSources() // no pack holds it
	if goneIsKept("/a", 1) {
		t.Fatal("a session no pack holds stays marked")
	}
}

// A listing's files are marked only when the kept calls are as they were
// listed: a file gone meanwhile has calls to match them against.
func TestKeptDropSaysWhatElseChanged(t *testing.T) {
	manageSetup(t)
	Reset()
	t.Cleanup(Reset)
	c := Call{Time: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC), Agent: "claude", Session: mgCC, Model: "m", Tokens: Tokens{Input: 7, Output: 1}}
	d := c
	d.Session = "another"
	if _, err := keepCallNumbers([]Call{c}, ""); err != nil {
		t.Fatal(err)
	}
	was := keptNow()
	if _, err := keepCallNumbers([]Call{d}, ""); err != nil {
		t.Fatal(err)
	}
	for _, calls := range [][]Call{nil, {c}} { // none to take out, and one
		if _, only := keptDrop(calls, was); only {
			t.Fatalf("a drop of %d calls missed what was kept since", len(calls))
		}
	}
	left, only := keptDrop([]Call{d}, keptNow())
	if !only || left != keptNow() {
		t.Fatalf("a drop alone: only %v, left %x, want %x", only, left, keptNow())
	}
}

// Matching a session's files against the kept calls holds none of their
// calls but those that are kept: it copied every one of each file before
// it looked.
func TestRelistedHoldsOnlyKeptCalls(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	packedThenGone(t)
	CallSources()
	const files, calls = 40, 2000
	f := file{agent: "claude", key: "claude:" + mgCC}
	st := &callFile{Calls: make([]Call, calls)}
	for i := range st.Calls {
		st.Calls[i] = Call{Agent: "claude", Session: mgCC, Model: "m", Time: time.Unix(int64(i), 0), Tokens: Tokens{Input: i}}
	}
	was := readRelisted
	readRelisted = func(file, bool) *callFile { return st }
	t.Cleanup(func() { readRelisted = was })
	fs := make([]file, files)
	for i := range fs {
		fs[i] = f
		fs[i].path = filepath.Join("/p", time.Duration(i).String())
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	dropRelisted(fs)
	runtime.ReadMemStats(&b)
	// the calls alone are 80,000 of ~400 bytes
	if n := b.TotalAlloc - a.TotalAlloc; n > 1<<20 {
		t.Fatalf("%d bytes made to match %d files", n, files)
	}
}

// One call is told from another by each thing keptKey names.
func TestKeptKey(t *testing.T) {
	at := time.Unix(0, 1700000000000000001)
	plain := Call{Agent: "codex", Session: "s", Model: "m", Time: at, Reasoning: 5,
		Tokens: Tokens{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4}}
	response, message := plain, plain
	response.ResponseID = "resp"
	message.ResponseID, message.Msg, message.RequestID = "resp", "msg", "req"
	for want, c := range map[string]*Call{
		"codex\x00s\x00s\x001700000000000000001\x00m\x001/2/3/4/5": &plain,
		"codex\x00r\x00resp":       &response,
		"codex\x00m\x00msg\x00req": &message,
	} {
		if got := keptKey(c); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
