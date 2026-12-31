//go:build !nogui

package gui

import (
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// mendWebView has w's WebView2 failures handled (webviewmend.go) once its
// first page has come, by then its controller is made, and on Linux its
// WebKitGTK web process ending, once its first page has loaded. Off each
// one's OS, onProcessFailed and onWebProcessGone do nothing.
func (h *host) mendWebView(w *application.WebviewWindow) {
	var mu sync.Mutex
	var plan reloadPlan
	failed := func(what string, m webViewMend) {
		var wait time.Duration
		next := reloadNow
		if m == mendReload { // a remake is counted once for all windows (browserEnded)
			mu.Lock()
			next, wait = plan.next(time.Now())
			mu.Unlock()
		}
		mend := func() { h.mend(w, m) }
		switch next {
		case reloadPlanned:
			log.Printf("webview (%s window): %s; it is to be reloaded already", w.Name(), what)
		case reloadGivenUp:
			log.Printf("webview (%s window): %s again, after %d reloads in a row; left as it is", w.Name(), what, mendTries+1)
		case reloadLater:
			log.Printf("webview (%s window): %s again within %s; reloading the page in %s", w.Name(), what, mendGap, wait.Round(time.Second))
			time.AfterFunc(wait, func() { application.InvokeAsync(mend) })
		default:
			log.Printf("webview (%s window): %s; %s", w.Name(), what, mendWords[m])
			// out of the webview's own callback
			application.InvokeAsync(mend)
		}
	}
	var once sync.Once
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		once.Do(func() {
			application.InvokeAsync(func() {
				err := onProcessFailed(w, func(kind uint32) { failed(webViewMendFor(kind)) })
				if err != nil {
					log.Printf("webview (%s window): its process failures go unhandled: %v", w.Name(), err)
				}
			})
		})
	})
	var onceGTK sync.Once
	w.OnWindowEvent(events.Linux.WindowLoadFinished, func(*application.WindowEvent) {
		onceGTK.Do(func() {
			application.InvokeAsync(func() {
				err := onWebProcessGone(w, func(reason int) { failed(webProcessMendFor(reason)) })
				if err != nil {
					log.Printf("webview (%s window): its web process ending goes unhandled: %v", w.Name(), err)
				}
			})
		})
	})
}

// mend does m for w; on the main thread. A window closed, or let go,
// meanwhile needs nothing.
func (h *host) mend(w *application.WebviewWindow, m webViewMend) {
	if !h.holds(w) {
		return
	}
	switch m {
	case mendRedraw:
		redrawShown(w)
	case mendReload:
		if runtime.GOOS == "windows" && (w == h.main || w == h.panel) && !windowUp(w) && !h.loading[w] {
			// nobody sees it, and the page it would load may end as the last
			// one did: as lightweight mode has it, it is made when next opened
			log.Printf("webview (%s window): closed; let go until it is opened again", w.Name())
			go h.letGo(w)
			return
		}
		if err := reloadWebView(w); err != nil {
			log.Printf("webview (%s window): reload: %v", w.Name(), err)
		}
	case mendRemake:
		h.browserEnded(w)
	}
}

// redrawShown hides w's controller and shows it again, if w is open: what
// closing it to the tray and opening it again does, without the window
// going. On the main thread.
func redrawShown(w *application.WebviewWindow) {
	if !windowOpen(w) {
		return // hidden or minimised: its showing draws it anew
	}
	if err := webViewVisible(w, false); err != nil {
		log.Printf("webview (%s window): hide: %v", w.Name(), err)
		return
	}
	// a moment, so the hide is taken as one and not folded into the show
	time.AfterFunc(100*time.Millisecond, func() {
		application.InvokeAsync(func() {
			if !windowOpen(w) {
				return // closed or minimised meanwhile: Wails shows it when it opens
			}
			if err := webViewVisible(w, true); err != nil {
				log.Printf("webview (%s window): show: %v", w.Name(), err)
				return
			}
			if err := focusWebView(w); err != nil {
				log.Printf("webview (%s window): focus: %v", w.Name(), err)
			}
		})
	})
}

// mendOnWake draws the open windows again after the computer wakes: a GPU
// that lost its device while asleep can leave WebView2's surface white. And
// when the screen comes back without a sleep, unlocked or the display on
// again (screenBackFrom, Windows only): a window first shown while nobody
// could see it may keep a white surface (aquaarboraurum on X, after each
// restart to update, which AutoRestart makes while the user is away).
func (h *host) mendOnWake() {
	h.app.Event.OnApplicationEvent(events.Common.SystemDidWake, func(*application.ApplicationEvent) {
		application.InvokeAsync(func() { h.redrawOpen("the computer woke") })
	})
	back := func(why string) { application.InvokeAsync(func() { h.redrawOpen(why) }) }
	screenBack.Store(&back)
	front := func(hwnd uintptr) { application.InvokeAsync(func() { h.redrawBroughtBack(hwnd) }) }
	broughtBack.Store(&front)
	up := func(hwnd uintptr) { application.InvokeAsync(func() { h.showCameUp(hwnd) }) }
	cameUp.Store(&up)
	h.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		application.InvokeAsync(watchScreenBack)
	})
}

// screenBack is what the screen coming back does (mendOnWake), nil until
// the app is up.
var screenBack atomic.Pointer[func(why string)]

// broughtBack is what one of the app's windows coming back to the front
// after sitting behind others for behindLong does (mendOnWake, frontdraw.go),
// given its handle; nil until the app is up. Windows only.
var broughtBack atomic.Pointer[func(hwnd uintptr)]

// cameUp is what one of the app's windows coming up does, restored from
// the taskbar or brought to the front before behindLong (frontUp), given
// its handle; nil until the app is up. Windows only.
var cameUp atomic.Pointer[func(hwnd uintptr)]

// showCameUp makes the controller of the main window or the panel,
// whichever hwnd is, visible if it is open and the controller was left
// hidden: restored from the taskbar after showMinimised put it there,
// Wails doesn't show it (frontdraw.go). On the main thread.
func (h *host) showCameUp(hwnd uintptr) {
	for _, w := range []*application.WebviewWindow{h.main, h.panel} {
		if w == nil || uintptr(w.NativeWindow()) != hwnd || !windowOpen(w) {
			continue
		}
		if shown, err := webViewShowing(w); err != nil || shown {
			continue
		}
		log.Printf("webview (%s window): came up with its page hidden; showing it", w.Name())
		if err := webViewVisible(w, true); err != nil {
			log.Printf("webview (%s window): show: %v", w.Name(), err)
			continue
		}
		if err := focusWebView(w); err != nil {
			log.Printf("webview (%s window): focus: %v", w.Name(), err)
		}
	}
}

// redrawBroughtBack draws the main window or the panel again, whichever
// hwnd is, if it is open; on the main thread.
func (h *host) redrawBroughtBack(hwnd uintptr) {
	for _, w := range []*application.WebviewWindow{h.main, h.panel} {
		if w != nil && uintptr(w.NativeWindow()) == hwnd && windowOpen(w) {
			log.Printf("webview (%s window): brought back after %s or more behind other windows; drawing it again", w.Name(), behindLong)
			redrawShown(w)
		}
	}
}

// redrawOpen draws each open window again (redrawShown), saying why in the
// log; on the main thread.
func (h *host) redrawOpen(why string) {
	for _, w := range []*application.WebviewWindow{h.main, h.panel} {
		if w != nil && windowOpen(w) {
			log.Printf("webview (%s window): %s; drawing it again", w.Name(), why)
			redrawShown(w)
		}
	}
}
