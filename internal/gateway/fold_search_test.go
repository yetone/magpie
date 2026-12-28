package gateway

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// foldMost is what each of these may take: they take milliseconds, and
// took 9 s and more.
const foldMost = 3 * time.Second

// inOneGo fails t when f takes longer than foldMost each time of three.
// Under the race detector it may take ten times that: every read costs
// several times more there, on a machine busy with the other packages.
// The run without it is the one that tells one reading from many.
func inOneGo(t *testing.T, what string, f func()) {
	t.Helper()
	foldMost := foldMost
	if raceOn {
		foldMost *= 10
	}
	best := time.Hour
	for range 3 {
		at := time.Now()
		f()
		if best = min(best, time.Since(at)); best < foldMost {
			return
		}
	}
	t.Errorf("%s took %v", what, best)
}

// A word looked for in any case was looked for in each case of its first
// letter from every place anew, so a body with the one case in every byte
// and the other nowhere was read to its end at every byte.
func TestFoldSearchReadsOnce(t *testing.T) {
	for _, c := range []string{"O", "o"} {
		b := []byte(strings.Repeat(c, 1<<20))
		inOneGo(t, "1 MB of "+c, func() {
			if hasFoldASCII(b, "origin") {
				t.Error("found where it isn't")
			}
		})
	}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		b := make([]byte, r.Intn(24))
		for i := range b {
			b[i] = "abAB"[r.Intn(4)]
		}
		w := make([]byte, 1+r.Intn(4))
		for i := range w {
			w[i] = "ab"[r.Intn(2)]
		}
		if got, want := hasFoldASCII(b, string(w)), bytes.Contains(bytes.ToLower(b), w); got != want {
			t.Fatalf("%q in %q: %v, want %v", w, b, got, want)
		}
	}
}

// The names of the tools a history called are the caller's, and the
// refusal they are looked for in the provider's: neither is let take more
// than a moment, or room for good.
func TestHistoryToolRefusalReadOnce(t *testing.T) {
	clean := func() {
		historyToolRes.Clear()
		historyToolResN.Store(0)
	}
	clean()
	t.Cleanup(clean)
	inOneGo(t, "a refusal of 1 MB of capitals", func() {
		if refusesHistoryTools(bytes.Repeat([]byte("T"), 1<<20), []string{"tool_search"}, false) {
			t.Error("read as a refusal of the tool")
		}
	})
	n := 20000
	if raceOn {
		n = 20 // a regexp each, up to historyToolResMax of them
	}
	var names []string
	for i := range n {
		names = append(names, fmt.Sprintf("t%d", i))
	}
	echo := []byte(`{"error":{"message":"bad request","echo":"` + strings.Join(names, " ") + `"}}`)
	inOneGo(t, fmt.Sprintf("a refusal that says %d names back", n), func() {
		if refusesHistoryTools(echo, names, false) {
			t.Error("read as a refusal of a tool")
		}
	})
	// a long name's regexp isn't made, nor kept
	clean()
	long := strings.Repeat("n", 8<<10)
	if refusesHistoryTools([]byte("unknown tool: "+long), []string{long}, false) {
		t.Error("a name of 8 KB asked about")
	}
	if n := historyToolResN.Load(); n != 0 {
		t.Errorf("%d regexps kept for a name of 8 KB", n)
	}
	// a refusal's words are still found at the start and the end of a long one
	for _, b := range []string{
		"unknown tool: Tool_Search " + strings.Repeat("x", 1<<20),
		strings.Repeat("x", 1<<20) + " tool 'tool_search' not found",
	} {
		if !refusesHistoryTools([]byte(b), []string{"read_file", "tool_search"}, false) {
			t.Errorf("not read: %.40s", b)
		}
	}
}
