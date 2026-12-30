package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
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
	after, shown, formats := warmAfter, pageShown, warmFormats
	asked, over := historyAsked.Load(), coldTurns.over.Load()
	warmAfter = 0
	pageShown = func(id string) bool { *steps++; return id == "sessions" }
	historyAsked.Store(0)
	coldTurns.over.Store(false)
	t.Cleanup(func() {
		warmAfter, pageShown, warmFormats = after, shown, formats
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

// A window opened less than a day after a warm-up that left the indexes in
// the same formats reads no history: 49 MB became 190 MB for a page that
// shows none of it.
func TestWarmUpOncePerFormatAndDay(t *testing.T) {
	stamped := func(t *testing.T, formats string, age time.Duration) {
		if err := os.WriteFile(warmStampPath(), []byte(formats), 0o600); err != nil {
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
		{"an hour ago", func(t *testing.T) { stamped(t, warmFormats(), time.Hour) }, false},
		{"23 hours ago", func(t *testing.T) { stamped(t, warmFormats(), 23*time.Hour) }, false},
		{"25 hours ago", func(t *testing.T) { stamped(t, warmFormats(), 25*time.Hour) }, true},
		{"a time to come", func(t *testing.T) { stamped(t, warmFormats(), -time.Hour) }, true},
		{"in another format", func(t *testing.T) { stamped(t, "x"+warmFormats(), time.Hour) }, true},
		{"by a magpie that noted its build", func(t *testing.T) { stamped(t, "0.1.8088 61234567 1767132000000000000\n", time.Hour) }, true},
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
			if warmDue(time.Now()) {
				t.Fatal("the next window would read it again")
			}
			// no page asked: nothing stays
			if statsKeptNow() {
				t.Fatal("what no page asked for is kept")
			}
		})
	}
}

// A new catalog's days are counted again after the warm-up has read the
// history, not beside it (#2278).
func TestWarmUpHoldsRecounts(t *testing.T) {
	warmHere(t)
	hold, shown := holdRecounts, pageShown
	t.Cleanup(func() { holdRecounts = hold })
	holds, held, read := 0, 0, 0
	holdRecounts = func() func() {
		holds++
		held++
		return func() { held-- }
	}
	pageShown = func(id string) bool {
		read++
		if held != 1 {
			t.Error("the history is read with the counts let go")
		}
		return shown(id)
	}
	warmHistory()
	if read == 0 || holds != 1 || held != 0 {
		t.Errorf("%d pages read for, held %d times, %d left", read, holds, held)
	}
	// one that isn't due holds nothing
	warmHistory()
	if holds != 1 {
		t.Errorf("held %d times, want once", holds)
	}
}

// What the warm-up read stays when a page has asked for the history
// meanwhile: let go, the page would read it all a second time.
func TestWarmUpKeepsWhatAPageAsked(t *testing.T) {
	steps := warmHere(t)
	historyAsked.Store(askedSessions | askedStats)
	warmHistory()
	if *steps == 0 {
		t.Fatal("no warm-up")
	}
	if !statsKeptNow() {
		t.Fatal("the stats went though a page had asked")
	}
}

// What no page asked for goes once the warm-up is over, and what one did
// stays: the sidebar's Sessions page shows neither the ranges' stats nor
// the calls, and each of the Usage page's two tabs only its own. Only the
// Sessions pages need the parsed sessions.
func TestWarmUpLetsGoOfWhatNoPageAsked(t *testing.T) {
	sandboxHome(t)
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(usage.Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for i := range 50 {
		enc.Encode(usage.Record{Time: time.Now().Add(-time.Duration(i) * time.Minute), Agent: "opencode", Provider: "fake", Model: "m", Session: "g", Input: 10, Status: 200})
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)

	type kept struct{ stats, gateway, calls, ways, parses bool }
	for _, c := range []struct {
		name  string
		asked uint32
		want  kept
	}{
		{"nothing", 0, kept{}},
		{"the Sessions page", askedSessions, kept{gateway: true, ways: true, parses: true}},
		{"Usage › Sessions", askedSessions | askedStats, kept{stats: true, gateway: true, ways: true, parses: true}},
		{"Usage", askedUsage, kept{ways: true}},
		{"Usage › Requests", askedUsage | askedRequests, kept{calls: true, ways: true}},
		{"both", askedSessions | askedStats | askedRequests, kept{true, true, true, true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			warmHere(t)
			pageShown = func(string) bool { return true }
			usage.Vias(time.Time{})
			historyAsked.Store(c.asked)
			warmHistory()
			// each says whether there was any, the ways out after the calls
			// as the last of ForgetPages'
			got := kept{stats: statsKeptNow(), gateway: usage.ForgetGatewaySessions()}
			got.calls = usage.ForgetRequests()
			got.ways = usage.ForgetPages()
			got.parses = sessions.RestParses()
			sessions.ForgetParses()
			if got != c.want {
				t.Fatalf("kept %+v, want %+v", got, c.want)
			}
		})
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
		asked uint32
	}{
		{"/api/state", held(http.HandlerFunc(answer)), 0},
		{"/api/usage/groups", held(http.HandlerFunc(answer)), 0},
		{"/api/sessions/manage", held(http.HandlerFunc(answer)), askedSessions},
		{"/api/sessions/stats", held(coldTurn(answer)), askedSessions | askedStats},
		{"/api/usage", coldTurn(answer), askedUsage},
		{"/api/usage/requests", coldTurn(answer), askedRequests},
		{"/api/usage/heatmap", coldTurn(answer), askedRequests},
	} {
		historyAsked.Store(0)
		c.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", c.path, nil))
		if historyAsked.Load() != c.asked {
			t.Errorf("%s: history asked = %03b, want %03b", c.path, historyAsked.Load(), c.asked)
		}
	}
}

// An update reads the history again only when it writes an index another
// way: by the build, the first window after every update did, ~17 billion
// instructions and up to 55 MB for indexes that were as they should be.
func TestWarmUpNotForAnUpdate(t *testing.T) {
	steps := warmHere(t)
	was := Version
	t.Cleanup(func() { Version = was })
	Version = "0.1.8088"
	warmHistory()
	if *steps == 0 {
		t.Fatal("a first start didn't read the history")
	}
	Version = "0.1.8089"
	if warmDue(time.Now()) {
		t.Fatal("an update that writes the indexes the same way reads the history again")
	}
	for name, formats := range map[string]string{
		"the calls' and logs' rows": usage.IndexFormats(),
		"the sessions":              sessions.IndexFormat(),
	} {
		b, err := os.ReadFile(warmStampPath())
		if err != nil {
			t.Fatal(err)
		}
		if formats == "" || !strings.Contains(string(b), formats) {
			t.Fatalf("the stamp doesn't name the format of %s: %q", name, b)
		}
		at := time.Now()
		other := strings.Replace(string(b), formats, formats+"0", 1)
		if err := os.WriteFile(warmStampPath(), []byte(other), 0o600); err != nil {
			t.Fatal(err)
		}
		if !warmDue(at.Add(time.Minute)) {
			t.Fatalf("another format of %s isn't read before a page asks", name)
		}
		stampWarm()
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
