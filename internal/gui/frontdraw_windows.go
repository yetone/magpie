//go:build windows && !nogui

package gui

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

// fronts is when each of the app's windows went behind another
// (frontdraw.go).
var fronts frontWatch

// frontAct is what a message to one of the app's windows asks of it.
type frontAct int

const (
	frontNone   frontAct = iota
	frontUp              // came up: its controller made visible if left hidden (showCameUp)
	frontRedraw          // brought to the front after behindLong: drawn again (redrawBroughtBack)
)

// frontMsg follows hwnd's time behind other windows through msg, and says
// what msg asks of it. WM_ACTIVATE's low word is how it was activated,
// its high word nonzero while the window is minimised: one restored from
// the taskbar is activated still minimised, and comes up with its
// WM_SIZE, never drawn again. Shown, its time behind starts again, so a
// window shown behind the app in front counts it (frontdraw.go).
func frontMsg(hwnd uintptr, msg uint32, wParam uintptr, now time.Time) frontAct {
	switch msg {
	case wmActivate:
		switch state, minimised := wParam&0xffff, wParam>>16&0xffff != 0; {
		case state == w32.WA_INACTIVE:
			fronts.left(hwnd, now)
		case minimised:
		case state == w32.WA_ACTIVE || state == w32.WA_CLICKACTIVE:
			return fronts.cameUp(hwnd, now)
		}
	case wmShowWindow:
		if wParam != 0 {
			fronts.shown(hwnd, now)
		} else {
			fronts.drawn(hwnd)
		}
	case w32.WM_DESTROY:
		fronts.drawn(hwnd)
	case wmSize:
		switch wParam {
		case w32.SIZE_MINIMIZED:
			fronts.minimised(hwnd, now)
		case w32.SIZE_RESTORED, w32.SIZE_MAXIMIZED:
			// restored from the taskbar, however long it sat there: Wails
			// hid its controller as it was minimised and shows it now,
			// which is the hide and show redrawShown does. Drawn again on
			// top of that, the page was shown, hidden and shown again a
			// moment later, a flash and two reads (Fishking Li on
			// Discord); a controller Wails left hidden is shown by
			// showCameUp
			if fronts.restored(hwnd) {
				fronts.drawn(hwnd)
				return frontUp
			}
		}
	}
	return frontNone
}

// cameUp is what hwnd brought to the front at now asks: drawn again after
// behindLong behind others, its controller checked before that.
func (f *frontWatch) cameUp(hwnd uintptr, now time.Time) frontAct {
	if f.back(hwnd, now, behindLong) {
		return frontRedraw
	}
	return frontUp
}
