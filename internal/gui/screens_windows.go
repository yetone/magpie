//go:build windows && !nogui

package gui

import (
	"errors"
	"log"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// Wails reads the screens again on every WM_DISPLAYCHANGE, and on a
// WM_SETTINGCHANGE for the work area, through w32.GetAllScreens. That
// makes a new Win32 callback each time (syscall.NewCallback over a
// closure), and Go never frees one: past about 2000 the runtime throws
// "too many callback functions", which nothing can recover, and the app
// and the gateway it serves die (1111_13879 on Discord, after a few hours
// of display changes). Wails 3.1.0 and the 3.2 nightlies still do it.
//
// screensWndProc takes those two messages on Wails' main-thread window
// before Wails does, and reads the screens with one callback made once
// for the process. Wails' own read at start-up is its only one left.

// screensWndProc is the app's WndProcInterceptor (windowsOptions).
var screensWndProc = rereadScreens

// layoutScreens hands the screens read to Wails, as its own read does.
var layoutScreens = func(s []*application.Screen) error {
	app := application.Get()
	if app == nil {
		return errors.New("no app")
	}
	return app.Screen.LayoutScreens(s)
}

// screensChanged says whether Wails would read the screens again for msg.
func screensChanged(msg uint32, wParam uintptr) bool {
	return msg == w32.WM_DISPLAYCHANGE || msg == w32.WM_SETTINGCHANGE && wParam == w32.SPI_SETWORKAREA
}

func rereadScreens(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	if !screensChanged(msg, wParam) || w32.GetWindowText(hwnd) != wailsMainThread {
		return 0, false
	}
	readScreens()
	// What Wails answers after its read: WM_DISPLAYCHANGE goes on to
	// DefWindowProc, and every WM_SETTINGCHANGE is answered 0 (its other
	// use, ImmersiveColorSet, never comes with SPI_SETWORKAREA).
	if msg == w32.WM_DISPLAYCHANGE {
		return w32.DefWindowProc(hwnd, msg, wParam, lParam), true
	}
	return 0, true
}

// readScreens reads the screens and hands them to Wails; on the main
// thread. A read that fails keeps the screens Wails had, as Wails' own does
// (it hands its failure to the app's error handler, which logs it).
func readScreens() {
	screens, err := allScreens()
	if err == nil {
		err = layoutScreens(screens)
	}
	if err != nil {
		log.Printf("screens: %v", err)
	}
}

// screensNow reads the screens again before the main window is placed
// (placeAt), so where it goes back to, the room it is fitted to, and the
// work area Wails maximises it into are the screens' as they are now, not
// as the last display change left them.
func screensNow() { readScreens() }

// A maximised frameless window, the main window, is fitted by Wails to the
// work area of the screen nearest its rect in Wails' own copy of the
// screens (its WM_NCCALCSIZE), and that copy is read again only on
// WM_DISPLAYCHANGE and on WM_SETTINGCHANGE for the work area
// (screensWndProc). One read while the taskbar wasn't on its monitor yet,
// as when two monitors come back after the display was off, keeps a work
// area as tall as the monitor; Windows itself maximises the window into the
// work area it has now, so the page ran under the taskbar until the window
// was resized by hand (chenxiang on Discord, two monitors, lightweight
// mode making the window again after the display had been off).
// freshWorkArea, asked first for a maximised window's WM_NCCALCSIZE, holds
// the work area Windows gives now for the monitor of the window's new rect
// against Wails' copy, and reads the screens again when they differ, before
// Wails answers from it. It never answers the message itself.
func freshWorkArea(hwnd uintptr, msg uint32, wParam, lParam uintptr) {
	if msg != w32.WM_NCCALCSIZE || wParam == 0 || hwnd == 0 || lParam == 0 || !w32.IsZoomed(hwnd) {
		return
	}
	r := *(**w32.RECT)(unsafe.Pointer(&lParam)) // rgrc[0], first in NCCALCSIZE_PARAMS
	info := w32.MONITORINFO{CbSize: uint32(unsafe.Sizeof(w32.MONITORINFO{}))}
	mon := w32.MonitorFromRect(r, w32.MONITOR_DEFAULTTONEAREST)
	if mon == 0 || !w32.GetMonitorInfo(mon, &info) {
		return // nothing known now to hold Wails' copy against
	}
	now := application.Rect{X: int(info.RcWork.Left), Y: int(info.RcWork.Top), Width: int(info.RcWork.Right - info.RcWork.Left), Height: int(info.RcWork.Bottom - info.RcWork.Top)}
	kept, ok := keptWorkArea(application.Rect{X: int(r.Left), Y: int(r.Top), Width: int(r.Right - r.Left), Height: int(r.Bottom - r.Top)})
	if !ok || kept == now {
		return
	}
	log.Printf("screens: a maximised window's work area was %+v in Wails' copy, %+v now; reading them again", kept, now)
	readScreens()
}

// keptWorkArea is the work area Wails' WM_NCCALCSIZE would fit a
// maximised window with rect r into, in pixels; ok is false with no app.
var keptWorkArea = func(r application.Rect) (application.Rect, bool) {
	if application.Get() == nil {
		return application.Rect{}, false
	}
	s := application.ScreenNearestPhysicalRect(r)
	if s == nil {
		return application.Rect{}, true // no screens kept: read them
	}
	return s.PhysicalWorkArea, true
}

// The one EnumDisplayMonitors callback, and what it reads into, under
// screensMu. The callback runs on the caller's thread, inside the call.
var (
	screensMu    sync.Mutex
	screensRead  []*application.Screen
	screensErr   error
	screensEnumF = syscall.NewCallback(func(hMonitor, _ uintptr, _ *w32.RECT, _ uintptr) uintptr {
		info := w32.MONITORINFOEX{MONITORINFO: w32.MONITORINFO{CbSize: uint32(unsafe.Sizeof(w32.MONITORINFOEX{}))}}
		if !w32.GetMonitorInfoEx(hMonitor, &info) {
			screensErr = errors.New("GetMonitorInfo failed")
			return 0
		}
		var dpiX, dpiY uint
		if w32.GetDPIForMonitor(hMonitor, w32.MDT_EFFECTIVE_DPI, &dpiX, &dpiY) != w32.S_OK {
			screensErr = errors.New("GetDpiForMonitor failed")
			return 0
		}
		screensRead = append(screensRead, wailsScreen(hMonitor, &info, float32(dpiX)/96))
		return 1
	})
)

// allScreens is w32.GetAllScreens with the callback made once.
func allScreens() ([]*application.Screen, error) {
	screensMu.Lock()
	defer screensMu.Unlock()
	screensRead, screensErr = nil, nil
	ok := w32.EnumDisplayMonitors(0, nil, screensEnumF, nil)
	screens, err := screensRead, screensErr
	screensRead, screensErr = nil, nil
	if !ok {
		if err == nil {
			err = errors.New("EnumDisplayMonitors failed")
		}
		return nil, err
	}
	return screens, nil
}

// wailsScreen is one monitor as Wails' processAndCacheScreens makes it.
func wailsScreen(hMonitor uintptr, info *w32.MONITORINFOEX, scale float32) *application.Screen {
	m, w := info.RcMonitor, info.RcWork
	x, y := int(m.Left), int(m.Top)
	width, height := int(m.Right)-x, int(m.Bottom)-y
	work := application.Rect{X: int(w.Left), Y: int(w.Top), Width: int(w.Right - w.Left), Height: int(w.Bottom - w.Top)}
	return &application.Screen{
		ID:               strconv.Itoa(int(hMonitor)),
		Name:             syscall.UTF16ToString(info.SzDevice[:]),
		X:                x,
		Y:                y,
		Size:             application.Size{Width: width, Height: height},
		Bounds:           application.Rect{X: x, Y: y, Width: width, Height: height},
		PhysicalBounds:   application.Rect{X: x, Y: y, Width: width, Height: height},
		WorkArea:         work,
		PhysicalWorkArea: work,
		IsPrimary:        info.DwFlags == w32.MONITORINFOF_PRIMARY,
		ScaleFactor:      scale,
	}
}
