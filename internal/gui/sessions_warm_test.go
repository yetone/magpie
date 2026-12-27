package gui

import (
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The warm-up's garbage goes back to the system when it ends, not over the
// scavenger's next minutes: an idle magpie that just started read ~470 MB.
func TestWarmUpReturnsItsGarbage(t *testing.T) {
	var keep [][]byte
	warmUp(func() {
		// a read that allocates far more than it keeps
		for range 256 {
			keep = append(keep, make([]byte, 1<<20))
		}
		keep = [][]byte{keep[0]}
	})
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if held := m.HeapIdle - m.HeapReleased; held > 32<<20 {
		t.Fatalf("after the warm-up %d MB of freed heap is still held from the system", held>>20)
	}
	if m.HeapAlloc > 128<<20 {
		t.Fatalf("after the warm-up %d MB of heap is still in use", m.HeapAlloc>>20)
	}
	runtime.KeepAlive(keep)
}

// The warm-up reads every day's and 30 days' stats in one pass over the
// session files, not one pass each (~100 MB of garbage apiece with a real
// history), and keeps both.
func TestWarmUpReadsTheStatsInOnePass(t *testing.T) {
	statsMemo.Lock()
	saved := statsMemo.m
	statsMemo.m = nil
	statsMemo.Unlock()
	old := statsAndNative
	t.Cleanup(func() {
		statsMemo.Lock()
		statsMemo.m = saved
		statsMemo.Unlock()
		statsAndNative = old
	})
	var passes [][]int
	statsAndNative = func(days []int) ([]sessions.Stats, map[string]bool) {
		passes = append(passes, days)
		return make([]sessions.Stats, len(days)), nil
	}
	warmStats(0, 30)
	if len(passes) != 1 || len(passes[0]) != 2 {
		t.Fatalf("the warm-up's stats were read in passes %v, want one for both ranges", passes)
	}
	statsMemo.Lock()
	kept := statsMemo.m[0] != nil && statsMemo.m[30] != nil
	statsMemo.Unlock()
	if !kept {
		t.Fatal("the warm-up's stats are not kept for the page")
	}
	warmStats(0, 30)
	if len(passes) != 1 {
		t.Fatalf("stats kept were read again: passes %v", passes)
	}
}

// The warm-up reads only for the pages the window shows: with Sessions
// and Usage both off nothing reads the history or the ledger (royce: every
// built-in off, ~500 MB), and Usage alone still has its requests read.
// Codex's effort, which no page draws, is read for none.
func TestWarmUpOnlyForPagesShown(t *testing.T) {
	statsMemo.Lock()
	saved := statsMemo.m
	statsMemo.m = nil
	statsMemo.Unlock()
	oldShown, oldStats := pageShown, statsAndNative
	t.Cleanup(func() {
		statsMemo.Lock()
		statsMemo.m = saved
		statsMemo.Unlock()
		pageShown, statsAndNative = oldShown, oldStats
	})
	reads := 0
	statsAndNative = func(days []int) ([]sessions.Stats, map[string]bool) {
		reads++
		st := make([]sessions.Stats, len(days))
		for i := range st {
			st[i].Keys = []string{"codex:a"}
		}
		return st, nil
	}
	oldEffort := codexEffortOf
	t.Cleanup(func() { codexEffortOf = oldEffort })
	efforts := 0
	codexEffortOf = func(usage.Period) map[string][]sessions.ModelEffort { efforts++; return nil }
	for _, c := range []struct {
		on           map[string]bool
		steps, reads int
	}{
		{map[string]bool{}, 0, 0},
		{map[string]bool{"usage": true}, 2, 1},
		{map[string]bool{"sessions": true}, 1, 1},
		{map[string]bool{"sessions": true, "usage": true}, 2, 1},
	} {
		statsMemo.Lock()
		statsMemo.m = nil
		statsMemo.Unlock()
		reads, efforts = 0, 0
		pageShown = func(id string) bool { return c.on[id] }
		steps := warmSteps()
		if len(steps) != c.steps {
			t.Fatalf("with %v on the warm-up has %d steps, want %d", c.on, len(steps), c.steps)
		}
		warmUp(steps...)
		if reads != c.reads || efforts != 0 {
			t.Fatalf("with %v on the warm-up read the stats %d times and Codex's effort %d, want %d and 0", c.on, reads, efforts, c.reads)
		}
	}
}

// The usage page's calls are read before the Sessions stats are counted:
// the stats stay for the page once they are made, and counted first they
// were held beside the whole history's calls, which are the most the
// warm-up ever holds (363 MB of a first start after an update, 333 MB
// this way round).
func TestWarmUpCountsStatsLast(t *testing.T) {
	statsMemo.Lock()
	saved := statsMemo.m
	statsMemo.m = nil
	statsMemo.Unlock()
	oldShown, oldStats := pageShown, statsAndNative
	t.Cleanup(func() {
		statsMemo.Lock()
		statsMemo.m = saved
		statsMemo.Unlock()
		pageShown, statsAndNative = oldShown, oldStats
	})
	reads := 0
	statsAndNative = func(days []int) ([]sessions.Stats, map[string]bool) {
		reads++
		return make([]sessions.Stats, len(days)), nil
	}
	pageShown = func(string) bool { return true }
	steps := warmSteps()
	for i, step := range steps {
		if reads != 0 {
			t.Fatalf("the stats were counted before step %d of %d", i+1, len(steps))
		}
		step()
	}
	if reads != 1 {
		t.Fatalf("the stats were counted %d times, want once", reads)
	}
}
