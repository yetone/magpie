package gui

import (
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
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

// With Codex sessions on this computer the warm-up also reads Codex's
// per-thread effort, which a first Codex page after a start otherwise read
// from the whole ledger while it waited (#2776); without any it doesn't.
// It reads under the tight GC: the usage page's rows are still held then.
func TestWarmUpReadsCodexEffort(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(100))
	statsMemo.Lock()
	saved := statsMemo.m
	statsMemo.Unlock()
	old, oldShown := warmCodexEffort, pageShown
	pageShown = func(string) bool { return true }
	t.Cleanup(func() {
		statsMemo.Lock()
		statsMemo.m = saved
		statsMemo.Unlock()
		warmCodexEffort, pageShown = old, oldShown
	})
	for _, c := range []struct {
		keys []string
		want int
	}{{[]string{"claude:a", "codex:b"}, 1}, {[]string{"claude:a"}, 0}} {
		statsMemo.Lock()
		statsMemo.m = map[int]*statsKept{}
		for _, d := range []int{0, 30} {
			statsMemo.m[d] = &statsKept{at: time.Now(), st: sessions.Stats{Keys: c.keys}}
		}
		statsMemo.Unlock()
		read := 0
		warmCodexEffort = func() {
			read++
			if p := gcPercent(); p != tightGCPercent {
				t.Errorf("Codex's effort was read under GOGC=%d, want %d", p, tightGCPercent)
			}
		}
		warmUp(warmSteps()...)
		if read != c.want {
			t.Fatalf("with sessions %v Codex's effort was read %d times, want %d", c.keys, read, c.want)
		}
	}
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
func TestWarmUpOnlyForPagesShown(t *testing.T) {
	statsMemo.Lock()
	saved := statsMemo.m
	statsMemo.m = nil
	statsMemo.Unlock()
	oldShown, oldStats, oldEffort := pageShown, statsAndNative, warmCodexEffort
	t.Cleanup(func() {
		statsMemo.Lock()
		statsMemo.m = saved
		statsMemo.Unlock()
		pageShown, statsAndNative, warmCodexEffort = oldShown, oldStats, oldEffort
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
	efforts := 0
	warmCodexEffort = func() { efforts++ }
	for _, c := range []struct {
		on                   map[string]bool
		steps, reads, effort int
	}{
		{map[string]bool{}, 0, 0, 0},
		{map[string]bool{"usage": true}, 3, 1, 1},
		{map[string]bool{"sessions": true}, 2, 1, 1},
		{map[string]bool{"sessions": true, "usage": true}, 3, 1, 1},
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
		if reads != c.reads || efforts != c.effort {
			t.Fatalf("with %v on the warm-up read the stats %d times and Codex's effort %d, want %d and %d", c.on, reads, efforts, c.reads, c.effort)
		}
	}
}
