package gui

import (
	"sync"
	"time"
)

// tuke on Discord: a magpie window left down there a long while, not
// clicked, came back black, and showed again only when opened from the
// icon. takomitkm on #6106 (0.1.5538, WebView2 158) saw the same in the
// light theme: the main window, covered by other apps' windows for about
// 40 minutes with the screen on, came back a flat (244,244,246), the
// window's own colour, with every WebView2 process alive and nothing in
// the log. Its WebView2 had stopped drawing while covered. No process
// failed and the screen never went off, so neither mend
// (webviewmend.go, mendOnWake) ran; opening the window from the tray or
// the panel brought it back. A window shown or restored from the taskbar
// draws anew, as Wails shows its controller then; one only brought to
// the front, clicked or switched to, didn't. Now a window that comes
// back to the front after sitting behind others for behindLong is drawn
// again (redrawShown), as opening it from the tray did. Not reproduced:
// what makes WebView2 stop drawing a covered window is not known, so
// the Windows test stands in for it with the controller hidden by hand
// (TestCoveredWindowDrawnWhenBroughtBack).
//
// tuke again on 0.1.5584, which had that: black 8 minutes after an update
// restarted magpie by itself, with nothing in the log. "下面" is the
// taskbar. A restart by itself brings the main window back as it was
// left: minimised onto the taskbar (showMinimised) or shown quietly
// behind the app in front (showQuietly). Neither was counted. A window
// counted its time behind from its first deactivation only, and one
// shown behind is never activated, so it isn't deactivated either. And a
// restore from the taskbar was left to Wails, which shows the controller
// again only for a window its own Show showed (windowShown or
// showRequested). showMinimised places the window without Show, and
// Wails' first NavigationCompleted had hidden the controller of the
// window, made hidden and not shown yet. So such a window restored from
// the taskbar could come back with its page hidden, which only the
// tray's Show, opening it from the icon, made visible again. Now a
// window's time behind also starts as it is shown, so one shown behind
// counts it, and when it is minimised. Restored from the taskbar, or
// brought to the front, it is drawn again after behindLong (frontRedraw)
// and before that has its controller made visible if it was left hidden
// (frontUp, showCameUp).
//
// Fishking Li on Discord (12-12): on Windows "these days" the main window
// opened from minimised came up, showed a wrong layout and then the
// right one. Restored from the taskbar after a minute or more there,
// Wails showed the controller and the redraw then hid it and showed it
// again 100ms later: a blank flash, and the page saw itself hidden and
// shown twice, reading the state each time. A restore needs no redraw:
// minimising hid the controller and the restore shows it, which is the
// hide and show redrawShown imitates. Now a restore from the taskbar is
// a come-up however long it was minimised (frontUp: showCameUp shows a
// controller Wails left hidden, as after showMinimised), and only a
// window brought to the front after behindLong behind others is drawn
// again.

// behindLong is how long a window sits behind others before it is drawn
// again on coming back: a glance at another app doesn't hide and show
// the page.
var behindLong = time.Minute

// frontWatch keeps when each window went behind another, or was shown
// behind or minimised, and which are minimised, by its handle.
type frontWatch struct {
	mu     sync.Mutex
	behind map[uintptr]time.Time
	mins   map[uintptr]bool
}

// shown notes that hwnd was shown at t: its time behind starts again
// then, and runs until it is activated. A window shown for the user is
// activated at once; one shown quietly, behind the app in front, isn't.
func (f *frontWatch) shown(hwnd uintptr, t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.behind == nil {
		f.behind = map[uintptr]time.Time{}
	}
	f.behind[hwnd] = t
	delete(f.mins, hwnd)
}

// minimised notes that hwnd went onto the taskbar at t, its time behind
// counting from then, or from earlier if it was behind already.
func (f *frontWatch) minimised(hwnd uintptr, t time.Time) {
	f.left(hwnd, t)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mins == nil {
		f.mins = map[uintptr]bool{}
	}
	f.mins[hwnd] = true
}

// restored says whether hwnd was minimised, and forgets it: a WM_SIZE
// that isn't a minimise comes on every step of a resize too.
func (f *frontWatch) restored(hwnd uintptr) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	was := f.mins[hwnd]
	delete(f.mins, hwnd)
	return was
}

// left notes that hwnd went behind another window at t; the first time
// counts until it comes back.
func (f *frontWatch) left(hwnd uintptr, t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.behind == nil {
		f.behind = map[uintptr]time.Time{}
	}
	if _, ok := f.behind[hwnd]; !ok {
		f.behind[hwnd] = t
	}
}

// drawn forgets hwnd's time behind: it was hidden or closed, and its next
// showing draws it anew.
func (f *frontWatch) drawn(hwnd uintptr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.behind, hwnd)
	delete(f.mins, hwnd)
}

// back says hwnd came to the front at t, and whether it sat behind others
// for long or more since it last did.
func (f *frontWatch) back(hwnd uintptr, t time.Time, long time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	since, ok := f.behind[hwnd]
	delete(f.behind, hwnd)
	return ok && t.Sub(since) >= long
}
