package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Whether magpie may read an agent is asked of settings.json, a stat each
// time. A pass over every session asks once, not of each session: the names
// Orca gives them asked three times a session, 54k stats of one file and
// most of the CPU a refresh of the Usage page took with 18k sessions.
func TestAPassReadsSettingsOnce(t *testing.T) {
	passes := []struct {
		name string
		run  func(keys []string) int
	}{
		{"the list", func([]string) int { out, _, _ := ListUnless(All, -1); return len(out) }},
		{"the statistics and native keys", func([]string) int {
			st, _ := StatsAndNativeAll([]int{7, 0})
			return len(st[1].Sessions)
		}},
		{"a range's statistics", func([]string) int { return len(statsAt(0, time.Now()).Sessions) }},
		{"the titles of keys", func(keys []string) int { return len(Titles(keys)) }},
		{"the management page", func([]string) int {
			all := allFiles()
			l := rowsOf("claude", all, groupFiles(all), false)
			defer l.done()
			return len(l.everyRow(nil))
		}},
		{"the search index", func([]string) int { return len(saidSessions()) }},
	}
	// asked is how often a pass over n sessions asks, by its name
	asked := func(n int) map[string]int64 {
		claude, _ := setup(t)
		dir := filepath.Join(claude, "projects", "-work-app")
		var keys []string
		for i := range n {
			id := fmt.Sprintf("%08d-2222-3333-4444-555555555555", i)
			at := time.Now().Add(-time.Duration(i) * time.Minute).UTC().Format(time.RFC3339)
			line := `{"type":"user","sessionId":"` + id + `","cwd":"/work/app","timestamp":"` + at + `","uuid":"u` + id + `","message":{"role":"user","content":"hello ` + id + `"}}` + "\n"
			if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(line), 0o644); err != nil {
				t.Fatal(err)
			}
			keys = append(keys, "claude:"+id)
		}
		var calls atomic.Int64
		off := func() bool { calls.Add(1); return false }
		OwnOff.Store(&off)
		defer OwnOff.Store(nil)
		List(0) // the files are parsed
		out := map[string]int64{}
		for _, p := range passes {
			// nothing kept answers for the pass
			mu.Lock()
			keptList.files = nil
			mu.Unlock()
			ForgetKeptRanges()
			before := calls.Load()
			if got := p.run(keys); got < n {
				t.Fatalf("%s: %d sessions, want at least %d", p.name, got, n)
			}
			out[p.name] = calls.Load() - before
		}
		return out
	}
	few, many := asked(3), asked(60)
	for _, p := range passes {
		t.Logf("%s: asked %d times over 3 sessions, %d over 60", p.name, few[p.name], many[p.name])
		// the store of Orca's names may be looked at again in between
		if many[p.name] > few[p.name]+9 {
			t.Errorf("%s asked %d times over 60 sessions and %d over 3: it is asked of each session", p.name, many[p.name], few[p.name])
		}
	}
}
