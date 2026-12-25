package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// warmHere gives the warm-up a cache folder of its own and no wait, and
// returns how many of the pages it reads for were asked about: 0 when it
// read nothing.
func warmHere(t *testing.T) (steps *int) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(warmStampPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	forgetStats()
	steps = new(int)
	after, shown, build := warmAfter, pageShown, warmBuild
	asked, over := historyAsked.Load(), coldTurns.over.Load()
	warmAfter = 0
	pageShown = func(id string) bool { *steps++; return id == "sessions" }
	historyAsked.Store(false)
	coldTurns.over.Store(false)
	t.Cleanup(func() {
		warmAfter, pageShown, warmBuild = after, shown, build
		historyAsked.Store(asked)
		coldTurns.over.Store(over)
		forgetStats()
	})
	return steps
}

func statsKeptNow() bool {
	statsMemo.Lock()
	defer statsMemo.Unlock()
	return statsMemo.m[0] != nil
}

// A window opened by the build that warmed up less than a day ago reads
// no history: 49 MB became 190 MB for a page that shows none of it.
func TestWarmUpOncePerBuildAndDay(t *testing.T) {
	stamped := func(t *testing.T, build string, age time.Duration) {
		if err := os.WriteFile(warmStampPath(), []byte(build), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(warmStampPath(), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		stamp func(t *testing.T)
		warms bool
	}{
		{"never warmed", func(*testing.T) {}, true},
		{"an hour ago", func(t *testing.T) { stamped(t, warmBuild(), time.Hour) }, false},
		{"23 hours ago", func(t *testing.T) { stamped(t, warmBuild(), 23*time.Hour) }, false},
		{"25 hours ago", func(t *testing.T) { stamped(t, warmBuild(), 25*time.Hour) }, true},
		{"a time to come", func(t *testing.T) { stamped(t, warmBuild(), -time.Hour) }, true},
		{"by another build", func(t *testing.T) { stamped(t, warmBuild()+"x", time.Hour) }, true},
		{"by a build that can't be told", func(t *testing.T) {
			warmBuild = func() string { return "" }
			stamped(t, "", time.Hour)
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			steps := warmHere(t)
			c.stamp(t)
			warmHistory()
			if warmed := *steps > 0; warmed != c.warms {
				t.Fatalf("read the history: %v, want %v", warmed, c.warms)
			}
			// the first build of Codex's effort waits for it (codexEffortNow)
			if !coldTurns.over.Load() {
				t.Fatal("the pages' first asks still take turns")
			}
			if warmBuild() != "" && warmDue(time.Now()) {
				t.Fatal("the next window would read it again")
			}
			// no page asked: nothing stays
			if statsKeptNow() {
				t.Fatal("what no page asked for is kept")
			}
		})
	}
}

// What the warm-up read stays when a page has asked for the history
// meanwhile: let go, the page would read it all a second time.
func TestWarmUpKeepsWhatAPageAsked(t *testing.T) {
	steps := warmHere(t)
	historyAsked.Store(true)
	warmHistory()
	if *steps == 0 {
		t.Fatal("no warm-up")
	}
	if !statsKeptNow() {
		t.Fatal("the stats went though a page had asked")
	}
}

// Only a page that shows the history keeps it: the sidebar asks for
// /api/usage/groups on every page.
func TestHistoryAskedByItsPagesOnly(t *testing.T) {
	warmHere(t)
	answer := func(http.ResponseWriter, *http.Request) {}
	for _, c := range []struct {
		path  string
		h     http.Handler
		asked bool
	}{
		{"/api/state", held(http.HandlerFunc(answer)), false},
		{"/api/usage/groups", held(http.HandlerFunc(answer)), false},
		{"/api/sessions/manage", held(http.HandlerFunc(answer)), true},
		{"/api/usage/requests", coldTurn(answer), true},
	} {
		historyAsked.Store(false)
		c.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", c.path, nil))
		if historyAsked.Load() != c.asked {
			t.Errorf("%s: history asked = %v, want %v", c.path, !c.asked, c.asked)
		}
	}
}

// A cache folder that can't be written has every window warm up, as
// before there was a stamp: its indexes can't be written either.
func TestWarmUpWithoutAStamp(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("the folder can be written all the same")
	}
	steps := warmHere(t)
	dir := filepath.Dir(warmStampPath())
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	warmHistory()
	first := *steps
	warmHistory()
	if first == 0 || *steps != 2*first {
		t.Fatalf("read the history %d then %d times, want both", first, *steps-first)
	}
}
