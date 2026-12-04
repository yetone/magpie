//go:build windows && !nogui

package gui

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

// fronts is when each of the app's windows went behind another
// (frontdraw.go).
var fronts frontWatch

// frontMsg follows hwnd's time behind other windows through msg, and says
// whether msg brings it back to the front after behindLong. WM_ACTIVATE's
// low word is how it was activated, its high word nonzero while the window
// is minimised: one restored from the taskbar is shown anew by Wails.
func frontMsg(hwnd uintptr, msg uint32, wParam uintptr, now time.Time) bool {
	switch msg {
	case wmActivate:
		switch state, minimised := wParam&0xffff, wParam>>16&0xffff != 0; {
		case minimised:
			fronts.drawn(hwnd)
		case state == w32.WA_INACTIVE:
			fronts.left(hwnd, now)
		case state == w32.WA_ACTIVE || state == w32.WA_CLICKACTIVE:
			return fronts.back(hwnd, now, behindLong)
		}
	case wmShowWindow, w32.WM_DESTROY:
		fronts.drawn(hwnd)
	case wmSize:
		if wParam == w32.SIZE_MINIMIZED {
			fronts.drawn(hwnd)
		}
	}
	return false
}
