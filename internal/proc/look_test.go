package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// installTool writes an executable name into dir, as an installer would.
func installTool(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// settled dates dirs an hour back, as folders nothing has changed in a
// while: a stamp naming one changed within lookSettle isn't kept.
func settled(t *testing.T, dirs ...string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	for _, d := range dirs {
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
}

// lookWindowFor sets the window a test binary trusts the folders' stamp
// for, as the app does (lookFresh), and puts it back after.
func lookWindowFor(t *testing.T, d time.Duration) {
	old := lookFreshInTests
	lookFreshInTests = d
	Forget()
	t.Cleanup(func() { lookFreshInTests = old; Forget() })
}

// A command looked up again while PATH's folders are unchanged isn't
// looked for again: every page asked once per agent and once per Pi
// session, each miss 111ms of stats on a Windows PATH of 47 folders, so
// pages took seconds and Sessions half a minute (#1771).
func TestLookPathAsksOnceWhileFoldersAreUnchanged(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	settled(t, dir)
	// within the app's window, and past it with the folders unchanged
	for _, window := range []time.Duration{lookFresh, 0} {
		lookWindowFor(t, window)
		asks := 0
		for i := 0; i < 300; i++ {
			looked("look\x00omp", func() lookAnswer { asks++; return lookAnswer{} })
		}
		if asks != 1 {
			t.Fatalf("window %v: 300 lookups of one command asked %d times, want 1", window, asks)
		}
	}
}

// A tool installed or removed is seen at the next lookup once the stamp is
// taken again: its folder's modification time changed.
func TestLookPathSeesAnInstallAndARemoval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	lookWindowFor(t, 0)
	if p, err := LookPath("magpie-fake-agent"); err == nil {
		t.Fatalf("found %q before it was installed", p)
	}
	if p := FindTool("magpie-fake-agent"); p != "" {
		t.Fatalf("FindTool found %q before it was installed", p)
	}
	want := installTool(t, dir, "magpie-fake-agent")
	if p, err := LookPath("magpie-fake-agent"); err != nil || p != want {
		t.Fatalf("after installing: %q, %v; want %q", p, err, want)
	}
	if p := FindTool("magpie-fake-agent"); p != want {
		t.Fatalf("FindTool after installing: %q, want %q", p, want)
	}
	os.Remove(want)
	if p, err := LookPath("magpie-fake-agent"); err == nil {
		t.Fatalf("after removing it, still found %q", p)
	}
	if p := FindTool("magpie-fake-agent"); p != "" {
		t.Fatalf("FindTool after removing it, still found %q", p)
	}
}

// A tool installed in the same clock tick as the folder's change before it
// leaves the folder's time as it was. A stamp taken between the two named
// that time, so the miss before the install was kept until something else
// changed the folder (TestHowInstalled's pnpm, 2 of 3 runs on Linux): a
// stamp naming a folder changed within lookSettle is taken again, and
// what was looked up under it isn't kept.
func TestLookPathSeesAnInstallInTheSameTick(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	lookWindowFor(t, 0)
	// Freeze the clock: scheduling delays must not make the folder settle.
	now := time.Now()
	oldNow := lookNow
	lookNow = func() time.Time { return now }
	t.Cleanup(func() { lookNow = oldNow })
	tick := now.Truncate(time.Millisecond)
	if err := os.Chtimes(dir, tick, tick); err != nil { // the change before
		t.Fatal(err)
	}
	if p, err := LookPath("magpie-fake-agent"); err == nil {
		t.Fatalf("found %q before it was installed", p)
	}
	want := installTool(t, dir, "magpie-fake-agent")
	if err := os.Chtimes(dir, tick, tick); err != nil { // within the same tick
		t.Fatal(err)
	}
	if p, err := LookPath("magpie-fake-agent"); err != nil || p != want {
		t.Fatalf("installed in the same tick: %q, %v; want %q", p, err, want)
	}
	if p := FindTool("magpie-fake-agent"); p != want {
		t.Fatalf("FindTool, installed in the same tick: %q, want %q", p, want)
	}

	// once the folder has settled its answers are kept again
	settled(t, dir)
	asks := 0
	for i := 0; i < 50; i++ {
		looked("look\x00magpie-settled", func() lookAnswer { asks++; return lookAnswer{} })
	}
	if asks != 1 {
		t.Fatalf("a settled folder's lookups asked %d times, want 1", asks)
	}

	// and so are a folder's dated ahead of the clock (a skewed share, a
	// restored backup): the next change sets its time to now
	ahead := time.Now().Add(time.Hour)
	if err := os.Chtimes(dir, ahead, ahead); err != nil {
		t.Fatal(err)
	}
	asks = 0
	for i := 0; i < 50; i++ {
		looked("look\x00magpie-ahead", func() lookAnswer { asks++; return lookAnswer{} })
	}
	if asks != 1 {
		t.Fatalf("a folder dated ahead: 50 lookups asked %d times, want 1", asks)
	}
}

// Within the app's window an answer is kept without a stat; a changed PATH
// is asked about at once, and so is everything after Forget (the Agents
// page's "Look again").
func TestLookPathWindowPathAndForget(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	t.Setenv("PATH", a)
	settled(t, a, b)
	lookWindowFor(t, time.Hour)
	if _, err := LookPath("magpie-fake-agent"); err == nil {
		t.Fatal("found before installing")
	}
	inA := installTool(t, a, "magpie-fake-agent")
	if p, err := LookPath("magpie-fake-agent"); err == nil {
		t.Fatalf("within the window the miss is kept, found %q", p)
	}
	Forget()
	if p, err := LookPath("magpie-fake-agent"); err != nil || p != inA {
		t.Fatalf("after Forget: %q, %v; want %q", p, err, inA)
	}

	inB := installTool(t, b, "magpie-fake-agent")
	t.Setenv("PATH", b+string(os.PathListSeparator)+a)
	if p, err := LookPath("magpie-fake-agent"); err != nil || p != inB {
		t.Fatalf("after PATH changed: %q, %v; want %q", p, err, inB)
	}
}

// Lookups from many requests at once, with Forget among them, are safe.
func TestLookPathConcurrent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	installTool(t, dir, "magpie-fake-agent")
	lookWindowFor(t, 0)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if i == 0 && j%10 == 0 {
					Forget()
				}
				if _, err := LookPath("magpie-fake-agent"); err != nil {
					t.Error(err)
					return
				}
				FindTool("magpie-no-such-tool")
			}
		}(i)
	}
	wg.Wait()
}

// A pass over every agent takes the folders' stamp once (Steady), where a
// test binary took it at every look: internal/library's tests stamped
// ~680k times, ~60M lines of test log that held its package for minutes
// past its tests (#6903). The pass's first look takes a stamp of its own,
// so a tool installed just before it is found. One installed while it runs,
// and looked for in it before, is found at the first look after it.
func TestSteadyTakesTheStampOnce(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	t.Setenv("PATH", dir)
	// the user tool folders FindTool looks in, none changed lately: a
	// stamp naming one changed within lookSettle is taken at every look
	t.Setenv("HOME", home)
	for _, k := range []string{"BUN_INSTALL", "NVM_DIR", "FNM_DIR"} {
		t.Setenv(k, "")
	}
	lookWindowFor(t, 0)
	settled(t, dir, home)
	stamps := 0
	oldNow := lookNow
	lookNow = func() time.Time {
		// listed reads the clock too, for each command asked
		if pc, _, _, ok := runtime.Caller(1); ok && strings.HasSuffix(runtime.FuncForPC(pc).Name(), ".lookStamp") {
			stamps++
		}
		return oldNow()
	}
	t.Cleanup(func() { lookNow = oldNow })
	if p, err := Look("magpie-fake-agent"); err == nil {
		t.Fatalf("found %q before it was installed", p)
	}
	want := installTool(t, dir, "magpie-fake-agent")
	settled(t, dir)
	var later string
	stamps = 0
	Steady(func() {
		for i := 0; i < 100; i++ {
			if p, err := Look("magpie-fake-agent"); err != nil || p != want {
				t.Fatalf("look %d in the pass: %q, %v; want %q", i, p, err, want)
			}
			Look("magpie-other-agent")
		}
		Look("magpie-later-agent")
		later = installTool(t, dir, "magpie-later-agent")
		settled(t, dir)
		// the miss kept under the pass's stamp, as the app keeps it for
		// lookFresh
		if p, err := Look("magpie-later-agent"); err == nil {
			t.Fatalf("the pass's stamp was taken again: found %q, installed after it", p)
		}
	})
	if stamps != 1 {
		t.Fatalf("203 looks in one pass took the stamp %d times, want 1", stamps)
	}
	if p, err := Look("magpie-later-agent"); err != nil || p != later {
		t.Fatalf("after the pass: %q, %v; want %q", p, err, later)
	}
}
