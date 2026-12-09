package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// mgCXRollout is the path of mgCX's own rollout under codex.
func mgCXRollout(codex string) string {
	return filepath.Join(codex, "sessions", "2026", "09", "20", "rollout-2026-09-20T15-48-28-"+mgCX+".jsonl")
}

// sourcesSpent is what one agent's calls come to as the Requests page and
// the heatmap read them: every call source, one by one.
func sourcesSpent(agent string) spentOf {
	var s spentOf
	for _, src := range CallSources() {
		if src.Agent != agent {
			continue
		}
		for _, c := range ReadCallSource(src) {
			s.calls++
			s.tokens += c.Input + c.Output + c.CacheRead + c.CacheWrite + c.Reasoning
		}
	}
	return s
}

// A session file that goes on its own (Claude Code's cleanup of old
// sessions, a session removed in the agent) keeps what its calls spent in
// Usage: what magpie read of it is kept before its cache is swept, and
// still counts after magpie starts again.
func TestGoneFileKeepsItsCalls(t *testing.T) {
	for _, tc := range []struct {
		agent string
		path  func(claude, codex string) string
	}{
		{"claude", func(claude, _ string) string {
			return filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
		}},
		{"codex", func(_, codex string) string { return mgCXRollout(codex) }},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			claude, codex := manageSetup(t)
			Reset()
			before := spentBy(tc.agent)
			if before.calls == 0 {
				t.Fatal("no calls to begin with")
			}
			if err := os.Remove(tc.path(claude, codex)); err != nil {
				t.Fatal(err)
			}
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after the file went: %+v, want %+v", got, before)
			}
			if len(keptFilesOf(t, tc.agent)) == 0 {
				t.Fatal("nothing kept")
			}
			Reset() // magpie starts again
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after a start: %+v, want %+v", got, before)
			}
			if got := sourcesSpent(tc.agent); got != before {
				t.Fatalf("read as sources: %+v, want %+v", got, before)
			}
		})
	}
}

// A file moved (Codex's rollout into another day's folder) is read under
// its new name, and its calls count there only: the Requests page's
// sources, read first, and Usage's calls, read first, each count them
// once, and the kept copies go.
func TestMovedFileCountsOnce(t *testing.T) {
	for _, first := range []string{"sources", "calls"} {
		t.Run(first, func(t *testing.T) {
			_, codex := manageSetup(t)
			Reset()
			before := spentBy("codex")
			if s := sourcesSpent("codex"); s != before {
				t.Fatalf("sources %+v, calls %+v", s, before)
			}
			from := mgCXRollout(codex)
			to := filepath.Join(codex, "sessions", "2026", "09", "21", filepath.Base(from))
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
			read := []func(string) spentOf{sourcesSpent, spentBy}
			if first == "calls" {
				read[0], read[1] = read[1], read[0]
			}
			for i, r := range read {
				if got := r("codex"); got != before {
					t.Fatalf("read %d after the move: %+v, want %+v", i, got, before)
				}
			}
			if n := len(keptCallsOf(time.Time{}, "codex")); n != 0 {
				t.Fatalf("%d calls still kept", n)
			}
			Reset()
			if got := sourcesSpent("codex"); got != before {
				t.Fatalf("after a start: %+v, want %+v", got, before)
			}
		})
	}
}

// A WSL distro's file that isn't there now may only be out of reach (the
// distro stopped, its disk moved): nothing of it is kept.
func TestGoneInWSLKeepsNothing(t *testing.T) {
	home, _ := wslDistro(t)
	was := wslRelist
	wslRelist = 0 // each read lists the distro again
	t.Cleanup(func() { wslRelist = was })
	if spentBy("codex").calls == 0 {
		t.Fatal("no calls in the distro")
	}
	wslSettle()
	gone := mgCXRollout(filepath.Join(home, ".codex"))
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	for range 3 { // the read after the listing that found it gone sweeps
		spentBy("codex")
		wslSettle()
	}
	sourcesSpent("codex")
	for _, f := range callSources() {
		if f.path == gone {
			t.Fatal("still listed")
		}
	}
	if files := keptFilesOf(t, "codex"); len(files) != 0 {
		t.Fatalf("kept %v", files)
	}
}

// A file whose folder can't be read, or whose folders are gone with it (a
// drive not mounted, CODEX_HOME's folder away), may be there still:
// nothing of it is kept.
func TestGoneUnknownKeepsNothing(t *testing.T) {
	t.Run("folder unreadable", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			t.Skip("a folder's mode doesn't keep this user out here")
		}
		_, codex := manageSetup(t)
		Reset()
		if spentBy("codex").calls == 0 {
			t.Fatal("no calls")
		}
		day := filepath.Dir(mgCXRollout(codex))
		if err := os.Chmod(day, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(day, 0o700) })
		spentBy("codex")
		sourcesSpent("codex")
		if files := keptFilesOf(t, "codex"); len(files) != 0 {
			t.Fatalf("kept %v", files)
		}
	})
	t.Run("folders gone", func(t *testing.T) {
		_, codex := manageSetup(t)
		Reset()
		if spentBy("codex").calls == 0 {
			t.Fatal("no calls")
		}
		if err := os.RemoveAll(filepath.Join(codex, "sessions", "2026")); err != nil {
			t.Fatal(err)
		}
		spentBy("codex")
		sourcesSpent("codex")
		if files := keptFilesOf(t, "codex"); len(files) != 0 {
			t.Fatalf("kept %v", files)
		}
	})
}

// Two kept calls alike and one of them read from a live file again count the
// same on every read: the live one takes both kept copies out at once, not
// one more on each read.
func TestRelistedAlikeCountsTheSame(t *testing.T) {
	manageSetup(t)
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	c := Call{Time: at, Agent: "codex", Session: "s", Model: "m", Tokens: Tokens{Input: 10, Output: 1}}
	if _, err := keepCallNumbers([]Call{c, c}, ""); err != nil {
		t.Fatal(err)
	}
	first := len(withKept([]Call{c}, time.Time{}, "codex"))
	for i := range 3 {
		if n := len(withKept([]Call{c}, time.Time{}, "codex")); n != first {
			t.Fatalf("read %d: %d calls, first %d", i+2, n, first)
		}
	}
}

// A file that went while its agent's calls were read by an older parser
// (magpie updated since, callParseVersions raised, before a sweep saw it
// gone: Claude Code's cleanup runs when it starts, magpie's sweep when
// something reads the calls) keeps what that parser read. Its shard was
// the only record of it, and it was swept away unread, so Usage's All
// went down by the file's calls (maoye_eth on X).
func TestGoneFileKeepsItsCallsAcrossAParseRaise(t *testing.T) {
	for _, tc := range []struct {
		agent string
		path  func(claude, codex string) string
	}{
		{"claude", func(claude, _ string) string {
			return filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
		}},
		{"codex", func(_, codex string) string { return mgCXRollout(codex) }},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			claude, codex := manageSetup(t)
			Reset()
			before := spentBy(tc.agent)
			if before.calls == 0 {
				t.Fatal("no calls to begin with")
			}
			was, had := callParseVersions[tc.agent]
			t.Cleanup(func() {
				if had {
					callParseVersions[tc.agent] = was
				} else {
					delete(callParseVersions, tc.agent)
				}
			})
			// magpie stops; the file goes; magpie starts again, updated
			if err := os.Remove(tc.path(claude, codex)); err != nil {
				t.Fatal(err)
			}
			callParseVersions[tc.agent] = was + 1
			Reset()
			if got := spentBy(tc.agent); got != before {
				t.Fatalf("after the file went and the parser was raised: %+v, want %+v", got, before)
			}
			Reset()
			if got := sourcesSpent(tc.agent); got != before {
				t.Fatalf("read as sources: %+v, want %+v", got, before)
			}
		})
	}
}

// A packed session gone whose calls can't be kept on a sweep (the kept
// calls' folder can't be written) keeps its pack until a sweep keeps
// them: the pack was swept at once, the only copy, and its calls were
// gone from Usage for good (#9585, ManTouMT's test). Kept, they count
// once, however many sweeps come after.
func TestPackedUsageSurvivesFailedKeep(t *testing.T) {
	claude, _ := manageSetup(t)
	Reset()
	t.Cleanup(Reset)
	path := filepath.Join(claude, "projects", "-work-app", mgCC+".jsonl")
	var src file
	for _, f := range callSources() {
		if f.path == path {
			src = f
			break
		}
	}
	if src.path == "" {
		t.Fatal("fixture was not listed")
	}
	ride := callsAlong(src, nil)
	if ride == nil || !ride.claude {
		t.Fatal("fixture did not use the Claude scan path")
	}
	if parseWith(src, nil, ride) == nil {
		t.Fatal("fixture did not parse")
	}
	flushCallPack()
	root := callCacheDir()
	packs, err := filepath.Glob(filepath.Join(root, "*.pack"))
	if err != nil || len(packs) != 1 {
		t.Fatalf("want one pack, got %v (%v)", packs, err)
	}
	pack := packs[0]
	if _, err := os.Stat(callCachePath(path)); !os.IsNotExist(err) {
		t.Fatalf("want the calls in the pack only; shard: %v", err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(pack, old, old); err != nil {
		t.Fatal(err)
	}
	st := loadGoneCalls(src)
	if st == nil || len(st.Calls) == 0 {
		t.Fatal("the pack holds none of the fixture's calls")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// a file where the kept calls' folder goes: keeping them fails
	if err := os.MkdirAll(filepath.Dir(keptCallsDir()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keptCallsDir(), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	sweep := func() {
		callsMu.Lock()
		callSwept = time.Time{}
		callsMu.Unlock()
		pruneCalls(nil)
	}
	sweep()
	if _, err := os.Stat(pack); err != nil {
		t.Fatalf("the pack was swept with its calls not kept: %v", err)
	}
	if got := len(keptCallsOf(time.Time{}, "claude")); got != 0 {
		t.Fatalf("%d calls kept while they couldn't be", got)
	}
	if err := os.Remove(keptCallsDir()); err != nil {
		t.Fatal(err)
	}
	sweep()
	if got := len(keptCallsOf(time.Time{}, "claude")); got != len(st.Calls) {
		t.Fatalf("after the next sweep: %d calls kept, want %d", got, len(st.Calls))
	}
	if _, err := os.Stat(pack); !os.IsNotExist(err) {
		t.Fatalf("the pack stayed after its calls were kept: %v", err)
	}
	sweep()
	if got := len(keptCallsOf(time.Time{}, "claude")); got != len(st.Calls) {
		t.Fatalf("after a third sweep: %d calls kept, want %d", got, len(st.Calls))
	}
}
