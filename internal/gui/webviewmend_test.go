package gui

import (
	"testing"
	"time"
)

// aquaarboraurum on X: a main window gone white came back only when closed
// to the tray and opened again. Each WebView2 process failure now gets the
// mend that brings its window back.
func TestWebViewMendForEachFailure(t *testing.T) {
	for kind, want := range map[uint32]webViewMend{
		wv2BrowserExited:       mendRemake,
		wv2RenderExited:        mendReload,
		wv2RenderUnresponsive:  mendReload,
		wv2FrameRenderExited:   mendReload,
		wv2UtilityExited:       mendNothing,
		wv2SandboxHelperExited: mendNothing,
		wv2GPUExited:           mendRedraw,
		wv2PPAPIPluginExited:   mendNothing,
		wv2PPAPIBrokerExited:   mendNothing,
		wv2UnknownExited:       mendRedraw,
		42:                     mendRedraw, // a kind of a later runtime
		1<<32 - 1:              mendRedraw, // the kind couldn't be read
	} {
		what, got := webViewMendFor(kind)
		if got != want || what == "" {
			t.Errorf("kind %d: %q %v, want %v", kind, what, got, want)
		}
		if mendWords[got] == "" {
			t.Errorf("kind %d: mend %v has no words for the log", kind, got)
		}
	}
}

// FremontDango on Discord: a window kept open a while went blank. A
// WebKitGTK web process that crashed or went over its memory limit gets its
// page loaded again; one the app ended itself is left alone.
func TestWebProcessMendForEachReason(t *testing.T) {
	for reason, want := range map[int]webViewMend{
		webkitCrashed:       mendReload,
		webkitMemoryLimit:   mendReload,
		webkitTerminatedAPI: mendNothing,
		7:                   mendReload, // a reason of a later WebKitGTK
	} {
		what, got := webProcessMendFor(reason)
		if got != want || what == "" {
			t.Errorf("reason %d: %q %v, want %v", reason, what, got, want)
		}
	}
}

// A page that takes its renderer down again as it loads is not reloaded
// without end; a redraw is never held back.
func TestMendGapHoldsOnlyReloadAndRemake(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		m    webViewMend
		last time.Time
		want bool
	}{
		{mendReload, time.Time{}, true},
		{mendReload, now.Add(-mendGap + time.Second), false},
		{mendReload, now.Add(-mendGap), true},
		{mendRemake, now.Add(-time.Second), false},
		{mendRemake, now.Add(-time.Hour), true},
		{mendRedraw, now.Add(-time.Second), true},
		{mendNothing, now, true},
	} {
		if got := mendAllowed(c.m, c.last, now); got != c.want {
			t.Errorf("%v last %s ago: %v, want %v", c.m, now.Sub(c.last), got, c.want)
		}
	}
}

// #10776: a second end of the page's process within the gap was "left as it
// is", and the window stayed white. It is reloaded once the gap is over,
// a second word of it in the meantime adds nothing, and a page that goes on
// ending is left after mendTries of them.
func TestReloadPlan(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	var p reloadPlan
	next := func(want reloadWhen, wait time.Duration) {
		t.Helper()
		if got, d := p.next(now); got != want || d != wait {
			t.Fatalf("%v after %s, want %v after %s", got, d, want, wait)
		}
	}
	next(reloadNow, 0)
	now = now.Add(10 * time.Second)
	next(reloadLater, mendGap-10*time.Second)
	now = now.Add(5 * time.Second)
	next(reloadPlanned, 0)
	now = now.Add(mendGap - 15*time.Second) // the planned one runs
	for i := 1; i < mendTries; i++ {
		now = now.Add(time.Second)
		next(reloadLater, mendGap-time.Second)
		now = now.Add(mendGap - time.Second)
	}
	now = now.Add(time.Second)
	next(reloadGivenUp, 0)
	now = now.Add(mendGap)
	next(reloadNow, 0)
	now = now.Add(time.Second)
	next(reloadLater, mendGap-time.Second) // and counts from the start again
}
