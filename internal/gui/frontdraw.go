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

// behindLong is how long a window sits behind others before it is drawn
// again on coming back: a glance at another app doesn't hide and show
// the page.
var behindLong = time.Minute

// frontWatch keeps when each window went behind another, by its handle.
type frontWatch struct {
	mu     sync.Mutex
	behind map[uintptr]time.Time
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

// drawn forgets hwnd's time behind: it was hidden, minimised, shown or
// closed, and its next showing draws it anew.
func (f *frontWatch) drawn(hwnd uintptr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.behind, hwnd)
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
