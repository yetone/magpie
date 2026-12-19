package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// KaCli on Discord, on a slow network: "网速慢，刚下载完一个版本就又有新版本了。
// 能否先重启用已经下载好的版本，而不要去找更新版本的包？（除非相差 > 3 天）". A
// version downloaded and waiting is what a restart goes into with newer
// ones out: the page's Restart to update, the tray's, AutoRestart's wait,
// and the clock's checks past the day since the download (fetchOpen) leave
// it, and nothing is downloaded again. A newer one takes its place when it
// is urgent, when the one waiting was the newest over stagedFor ago, and
// on a click on Settings' Check (givesWay).
func TestRestartGoesIntoTheReadyOne(t *testing.T) {
	busy := &fakeBusy{}
	u := freshUpdater(t, true)
	quick(t, busy, u)
	waitRecheck = (*updater).recheck
	f := newFreshFeed(t)
	later := holdUpdateClock(t)
	is := func(what, v string, downloads int32) {
		t.Helper()
		if j := settled(t, u); j.State != "ready" || j.Latest != v || f.downloads.Load() != downloads || u.staged == "" {
			t.Fatalf("%s: %+v, %d downloads, want %s after %d", what, j, f.downloads.Load(), v, downloads)
		}
	}
	into := make(chan string, 4)
	restart := func() bool {
		u.mu.Lock()
		into <- u.latest.Version
		u.mu.Unlock()
		return true
	}
	restartedInto := func(what, v string) {
		t.Helper()
		select {
		case got := <-into:
			if got != v {
				t.Fatalf("%s restarted into %s, want %s", what, got, v)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s never restarted: %+v", what, u.json())
		}
	}

	u.checkByClock()
	is("the clock's check", "0.1.11", 1)

	// 0.1.12 out by the time 0.1.11 is in: the page's Restart to update
	// goes into 0.1.11; the feed is asked, for an urgent one
	f.latest.Store("0.1.12")
	asked := f.asked.Load()
	if j := postInstall(t, &quitCount{}); j.State != "ready" || j.Latest != "0.1.11" {
		t.Fatalf("the page's click: %+v", j)
	}
	if f.asked.Load() == asked {
		t.Fatal("the page's click didn't ask the feed")
	}
	is("the page's click", "0.1.11", 1)

	// the tray's, and AutoRestart's wait
	f.latest.Store("0.1.13")
	u.restartAsked(restart)
	restartedInto("the tray", "0.1.11")
	is("the tray", "0.1.11", 1)
	u.waitIdle(restart, false)
	restartedInto("AutoRestart", "0.1.11")
	is("AutoRestart", "0.1.11", 1)

	// the clock's check a day on, when it may download by itself again
	later(update.FetchEvery + time.Minute)
	u.checkByClock()
	is("the clock's check a day on", "0.1.11", 1)

	// an urgent release: the clock's check downloads it in its place
	f.latest.Store("0.1.14")
	f.notes.Store("**Urgent release:** a security fix")
	u.checkByClock()
	is("urgent", "0.1.14", 2)
	f.notes.Store("")

	// the one waiting was the newest three days ago: a newer one is
	// downloaded in its place, and the restart goes into it
	f.latest.Store("0.1.15")
	later(stagedFor - time.Minute)
	u.checkByClock()
	is("under three days", "0.1.14", 2)
	later(time.Minute)
	u.restartAsked(restart)
	restartedInto("the tray, three days on", "0.1.15")
	is("three days on", "0.1.15", 3)

	// a click on Settings' Check asks for the newest
	f.latest.Store("0.1.16")
	u.check()
	is("Settings' Check", "0.1.16", 4)
}

// Moer on Discord: each update was two, into the version downloaded and
// then into the newest, and the ready row said nothing of the newer one.
// Ready with a newer one out that the restart keeps away from, the state
// names it (PassedBy), and the row's Download update (a click's check)
// downloads it.
func TestReadySaysANewerOneIsOut(t *testing.T) {
	busy := &fakeBusy{}
	u := freshUpdater(t, true)
	quick(t, busy, u)
	waitRecheck = (*updater).recheck
	f := newFreshFeed(t)
	holdUpdateClock(t)
	is := func(what, v, passed string) {
		t.Helper()
		if j := settled(t, u); j.State != "ready" || j.Latest != v || j.PassedBy != passed {
			t.Fatalf("%s: %+v, want ready %s passed by %q", what, j, v, passed)
		}
	}
	u.checkByClock()
	is("the newest downloaded", "0.1.11", "")
	f.latest.Store("0.1.12")
	u.checkByClock()
	is("0.1.12 out", "0.1.11", "0.1.12")
	u.check() // the row's Download update
	is("the click's check", "0.1.12", "")
	if f.downloads.Load() != 2 {
		t.Fatalf("%d downloads, want 2", f.downloads.Load())
	}
}
