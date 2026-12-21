package sessions

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// The Usage page sums every source's calls each time it is polled, and a
// history has thousands of files where the cache holds 64. Each file the
// cache had let go was read back into it, so every poll pushed out the
// files the next one would read: all of them were decoded into a slice
// and index of their own, kept, and thrown away again. A file whose shard
// is current is now scanned straight into the result and the cache is
// left as it was; the calls are the same ones, each request once.
func TestCallsScanLeavesTheCacheAlone(t *testing.T) {
	d := setupCalls(t)
	n := maxKeptFiles + 16
	for i := range n {
		sess := fmt.Sprintf("s-%03d", i)
		p := filepath.Join(d.claude, "projects", "-p", sess+".jsonl")
		own := func(line string) string { return swap(line, `"sessionId":"sess1"`, `"sessionId":"`+sess+`"`) }
		lines := []string{
			own(claudeMsg(fmt.Sprintf("a%d", i), "claude-opus-5-5", 1, 1, 0, 0, 3*i)),
			own(claudeMsg(fmt.Sprintf("b%d", i), "claude-opus-5-5", 2, 2, 0, 0, 3*i+1)),
		}
		if i > 0 {
			// a resumed session's copy of the file before's first call
			// (counted once), and another request that answered with that
			// call's message id (counted)
			prev := fmt.Sprintf("a%d", i-1)
			lines = append(lines,
				own(claudeMsg(prev, "claude-opus-5-5", 1, 1, 0, 0, 3*(i-1))),
				own(swap(claudeMsg(prev, "claude-opus-5-5", 7, 7, 0, 0, 3*i+2), `"requestId":"req_`+prev+`"`, `"requestId":"req_other`+prev+`"`)))
		}
		writeLines(t, p, lines...)
		at := callT0.Add(time.Duration(3*i+2) * time.Second)
		os.Chtimes(p, at, at)
	}
	want := 2*n + (n - 1)
	first := Calls(time.Time{})
	if len(first) != want {
		t.Fatalf("first read: %d calls, want %d", len(first), want)
	}
	held := map[string]*callFile{}
	callsMu.Lock()
	for p, st := range callCache {
		held[p] = st
	}
	callsMu.Unlock()
	if len(held) == 0 || len(held) > maxKeptFiles {
		t.Fatalf("%d files held", len(held))
	}
	for round := range 3 {
		got := Calls(time.Time{})
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("round %d: the calls changed:\n got %d\nwant %d", round, len(got), len(first))
		}
		callsMu.Lock()
		now := maps.Clone(callCache)
		callsMu.Unlock()
		same := len(now) == len(held)
		for p, st := range now {
			same = same && held[p] == st
		}
		if !same {
			var in, out, again []string
			for p := range now {
				if held[p] == nil {
					in = append(in, filepath.Base(p))
				} else if held[p] != now[p] {
					again = append(again, filepath.Base(p))
				}
			}
			for p := range held {
				if now[p] == nil {
					out = append(out, filepath.Base(p))
				}
			}
			slices.Sort(in)
			slices.Sort(out)
			slices.Sort(again)
			t.Fatalf("round %d: a poll changed what the cache holds: %d read in, %d pushed out, %d read again (%v)", round, len(in), len(out), len(again), slices.Concat(in, out, again)[:min(4, len(in)+len(out)+len(again))])
		}
	}
	// since still leaves out what came before it, in scanned files too
	since := callT0.Add(30 * time.Second)
	var later []Call
	for _, c := range first {
		if !c.Time.Before(since) {
			later = append(later, c)
		}
	}
	if got := Calls(since); !reflect.DeepEqual(got, later) {
		t.Fatalf("since: %d calls, want %d", len(got), len(later))
	}
}
