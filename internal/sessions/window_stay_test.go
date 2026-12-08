package sessions

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"
	"time"
)

// windowMayStay asks retainedRevisions with the least weight; that holds
// only while a heavier window never ranks ahead of a lighter one.
func TestRetainedRevisionsKeepLighterFirst(t *testing.T) {
	now := time.Now()
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		var pool []revisionCandidate
		for j := r.Intn(14); j > 0; j-- {
			c := revisionCandidate{path: fmt.Sprint("p", j), size: int64(r.Intn(8)), bounded: r.Intn(4) > 0}
			c.mod = now.Add(-time.Duration(r.Intn(3)) * revisionIdle).UnixNano()
			if c.bounded {
				c.weight = 1 + r.Intn(claudeRevisionEntries)
			} else {
				c.weight = r.Intn(2 * revisionEntries)
			}
			pool = append(pool, c)
		}
		me := revisionCandidate{path: "me", size: int64(r.Intn(8)), bounded: true, weight: 1 + r.Intn(claudeRevisionEntries)}
		me.mod = now.Add(-time.Duration(r.Intn(3)) * revisionIdle).UnixNano()
		light := me
		light.weight = 1
		if retainedRevisions(append(slices.Clone(pool), me), now)["me"] && !retainedRevisions(append(slices.Clone(pool), light), now)["me"] {
			t.Fatalf("weight %d stays, weight 1 does not: %+v", me.weight, pool)
		}
	}
}

// A rebuild reads every Claude file's calls from its shard; the windows
// in memory after it are those a parse left, though only those that can
// stay are read from disk.
func TestRebuildKeepsTheSameWindows(t *testing.T) {
	for _, source := range []bool{true, false} {
		t.Run(fmt.Sprint("source=", source), func(t *testing.T) {
			d := setupCalls(t)
			at := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
			var paths []string
			for i := 0; i < revisionFiles+4; i++ {
				p := filepath.Join(d.claude, "projects", "fixture", fmt.Sprintf("s%02d.jsonl", i))
				lines := make([]string, 4+i*3)
				for j := range lines {
					lines[j] = string(claudeUsageLine(at.Add(time.Duration(j)*time.Second), fmt.Sprint(i, "-", j), "", "m", Tokens{Input: 1, Output: 2}, "", true))
				}
				writeLines(t, p, lines...)
				paths = append(paths, p)
			}
			windows := func() []string {
				callsMu.Lock()
				defer callsMu.Unlock()
				var out []string
				if source {
					for p, c := range callContinuations {
						if c.state.Claude != nil {
							out = append(out, p)
						}
					}
				} else {
					for p, c := range callCache {
						if c.Claude != nil {
							out = append(out, p)
						}
					}
				}
				sort.Strings(out)
				return out
			}
			read := func() {
				if source {
					for _, s := range CallSources() {
						ReadCallSource(s)
					}
				} else {
					Calls(time.Time{})
				}
			}
			List(0)
			read()
			parsed := windows()
			if len(parsed) == 0 || len(parsed) == len(paths) {
				t.Fatalf("windows after a parse: %v of %d files", parsed, len(paths))
			}
			resetCalls()
			read()
			if got := windows(); !slices.Equal(got, parsed) {
				t.Fatalf("windows after reading the shards: %v, after a parse %v", got, parsed)
			}
			for _, p := range paths {
				if slices.Contains(parsed, p) {
					continue
				}
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if windowMayStay(&callFile{Path: p, Agent: "claude", Size: fi.Size(), Mod: fi.ModTime().UnixNano()}, source) {
					t.Errorf("%s: its window would be read, and not stay", filepath.Base(p))
				}
			}
			// a skipped window is read when its file grows
			p := paths[0]
			appendText(t, p, string(claudeUsageLine(at.Add(time.Hour), "late", "", "m", Tokens{Input: 1, Output: 2}, "", true))+"\n")
			List(0)
			var calls []Call
			for _, s := range CallSources() {
				if s.Path == p {
					calls = ReadCallSource(s)
				}
			}
			out := 0
			for _, c := range calls {
				out += c.Output
			}
			if len(calls) != 5 || out != 10 {
				t.Fatalf("after the window was left on disk: %d calls, output %d; want 5, 10", len(calls), out)
			}
		})
	}
}
