package sessions

import (
	"testing"
	"time"
)

// A listed file of a session some kept call is of is read once to match
// it against the kept calls, not again on every listing (each Requests
// page lists the sources), and what was read for that isn't left in the
// row cache. A change to the kept calls reads it again, and a copy of one
// of its own calls kept since is dropped.
func TestRelistedReadOnce(t *testing.T) {
	_, codex := manageSetup(t)
	Reset()
	path := mgCXRollout(codex)
	other := Call{Time: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC), Agent: "codex", Session: mgCX, Model: "m", Tokens: Tokens{Input: 7, Output: 1}}
	if _, err := keepCallNumbers([]Call{other}, ""); err != nil {
		t.Fatal(err)
	}
	reads := 0
	was := readRelisted
	readRelisted = func(f file, source bool) *callFile {
		if f.path == path {
			reads++
		}
		return was(f, source)
	}
	t.Cleanup(func() { readRelisted = was })
	var src CallSource
	for i := range 3 {
		for _, s := range CallSources() {
			if s.Path == path {
				src = s
			}
		}
		if reads != 1 {
			t.Fatalf("listing %d read the file %d times", i+1, reads)
		}
	}
	if src.Path == "" {
		t.Fatal("file not listed")
	}
	callsMu.Lock()
	_, cached := callCache[path]
	callsMu.Unlock()
	if cached {
		t.Fatal("its calls were left in the row cache")
	}
	own := ReadCallSource(src)
	if len(own) == 0 {
		t.Fatal("no calls in the file")
	}
	if _, err := keepCallNumbers(own[:1], ""); err != nil {
		t.Fatal(err)
	}
	if n := len(keptCallsOf(time.Time{}, "codex")); n != 2 {
		t.Fatalf("%d calls kept before the listing, want 2", n)
	}
	CallSources()
	if reads != 2 {
		t.Fatalf("read %d times after the kept calls changed, want 2", reads)
	}
	if n := len(keptCallsOf(time.Time{}, "codex")); n != 1 {
		t.Fatalf("%d calls kept after the listing, want only the other file's", n)
	}
	CallSources()
	CallSources()
	if reads != 3 {
		t.Fatalf("read %d times, want 3: once more after its drop, then not", reads)
	}
}
