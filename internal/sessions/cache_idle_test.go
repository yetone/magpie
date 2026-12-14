package sessions

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// Once nothing has read the parses for cacheIdle they are let go, and the
// next read has them back from sessions.json, reading no session file.
// They stay while a save is not on disk yet, or the last one failed.
func TestIdleParsesLetGoAndComeBackFromDisk(t *testing.T) {
	setup(t)
	before := List(0)
	if len(before) == 0 {
		t.Fatal("no sessions listed")
	}
	saved()
	idle := func() { cacheKept.last.Store(time.Now().Add(-2 * cacheIdle).UnixNano()) }

	saving.Lock()
	saving.failed = true
	saving.Unlock()
	idle()
	if dropIdleCache() || !loaded {
		t.Fatal("the parses were let go while the last save had failed")
	}
	saving.Lock()
	saving.failed = false
	saving.Unlock()

	cacheKept.last.Store(time.Now().UnixNano())
	if dropIdleCache() || !loaded {
		t.Fatal("the parses were let go though read just now")
	}

	memos := func() (identities, rollouts int) {
		codexIdentityMemo.Lock()
		identities = len(codexIdentityMemo.kept)
		codexIdentityMemo.Unlock()
		rolloutsSeen.Range(func(any, any) bool { rollouts++; return true })
		return
	}
	ccDirs := func() (n int) { ccListed.Range(func(any, any) bool { n++; return true }); return }
	if ccDirs() == 0 {
		t.Fatal("before: no Claude Code folder's listing kept; the test lists none")
	}
	// folders are listed so on macOS and Windows (dirent.Stats)
	if i, r := memos(); i == 0 || r == 0 && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		t.Fatalf("before: %d Codex identity lists and %d folders' rollouts kept; the test reads none", i, r)
	}

	idle()
	drops := cacheDrops.Load()
	if !dropIdleCache() || loaded || len(cache) != 0 || cacheDrops.Load() != drops+1 {
		t.Fatalf("idle parses kept: loaded %v, %d in memory", loaded, len(cache))
	}
	if i, r := memos(); i != 0 || r != 0 || ccDirs() != 0 {
		t.Fatalf("idle: %d Codex identity lists, %d folders' rollouts and %d Claude Code listings kept", i, r, ccDirs())
	}

	var parses atomic.Int32
	parseHook = func() { parses.Add(1) }
	t.Cleanup(func() { parseHook = nil })
	after := List(0)
	if n := parses.Load(); n != 0 {
		t.Fatalf("%d session files read again after the let-go; want the parses from disk", n)
	}
	if len(after) != len(before) {
		t.Fatalf("%d sessions after the let-go, %d before", len(after), len(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Tokens != before[i].Tokens || after[i].Title != before[i].Title {
			t.Fatalf("session %d after the let-go = %+v, before %+v", i, after[i], before[i])
		}
	}
}

// A page gone from view lets the parses go at once (ForgetParses), read
// just now or not, and the next read has them back from sessions.json; a
// save not on disk yet still keeps them.
func TestForgetParsesLetsGoAtOnce(t *testing.T) {
	setup(t)
	before := List(0)
	if len(before) == 0 {
		t.Fatal("no sessions listed")
	}
	saved()
	cacheKept.last.Store(time.Now().UnixNano())

	saving.Lock()
	saving.failed = true
	saving.Unlock()
	if ForgetParses() || !loaded {
		t.Fatal("the parses were let go while the last save had failed")
	}
	saving.Lock()
	saving.failed = false
	saving.Unlock()

	if !ForgetParses() || loaded || len(cache) != 0 {
		t.Fatalf("parses read just now kept: loaded %v, %d in memory", loaded, len(cache))
	}
	if ForgetParses() {
		t.Fatal("ForgetParses said it let go with nothing loaded")
	}
	var parses atomic.Int32
	parseHook = func() { parses.Add(1) }
	t.Cleanup(func() { parseHook = nil })
	if after := List(0); len(after) != len(before) || parses.Load() != 0 {
		t.Fatalf("%d sessions after (%d before), %d files read again", len(after), len(before), parses.Load())
	}
}
