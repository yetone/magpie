//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework Carbon
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>

// The window as the window server numbers it, which says it apart in a
// picture of the screen; 0 with none.
static unsigned int skydiveNumber(void *win) {
	NSInteger n = ((NSWindow *)win).windowNumber;
	return n > 0 ? (unsigned int)n : 0;
}

static int skydiveKeyed(void *win) { return ((NSWindow *)win).isKeyWindow; }

static NSScreen *skydiveScreen(NSWindow *w) {
	for (NSScreen *s in NSScreen.screens)
		if (NSPointInRect(NSEvent.mouseLocation, s.frame)) return s;
	return w.screen ?: NSScreen.mainScreen;
}

// Where the window was last put, the middle of its top edge: anywhere else,
// the user has dragged it.
static NSPoint skydivePut;

static NSPoint skydiveTop(NSRect f) { return NSMakePoint(NSMidX(f), NSMaxY(f)); }

// Under the menu bar in the middle of the screen the pointer is on, unless
// the user has dragged it somewhere on that screen.
static void skydivePlace(void *win, int width, int fresh) {
	NSWindow *w = (NSWindow *)win;
	NSRect f = w.frame, room = skydiveScreen(w).visibleFrame;
	NSPoint at = skydiveTop(f);
	int moved = !fresh && (fabs(at.x - skydivePut.x) > 1 || fabs(at.y - skydivePut.y) > 1);
	if (moved && f.size.width == width && NSContainsRect(NSInsetRect(room, -1, -1), f)) return;
	f = NSMakeRect(round(NSMidX(room) - width / 2.0), NSMaxY(room) - 8 - f.size.height, width, f.size.height);
	[w setFrame:f display:YES];
	skydivePut = skydiveTop(f);
}

// As tall as its page, its top edge where it is, on the screen it is on.
static void skydiveFit(void *win, int width, int height) {
	NSWindow *w = (NSWindow *)win;
	NSRect f = w.frame, room = (w.screen ?: skydiveScreen(w)).visibleFrame;
	height = MIN(height, (int)room.size.height - 16);
	if (f.size.width == width && f.size.height == height) return;
	f = NSMakeRect(round(NSMidX(f) - width / 2.0), MAX(NSMaxY(f) - height, NSMinY(room)), width, height);
	[w setFrame:f display:YES];
}

// The keyboard goes back to the app in front, which a panel that takes it
// without activating its own app leaves in front. Ordered out and in again
// at once: AppKit has no other way for a window to stop being key that it
// says may be called.
static void skydiveYield(void *win) {
	NSWindow *w = (NSWindow *)win;
	if (!w.isKeyWindow) return;
	[w orderOut:nil];
	[w orderFrontRegardless];
}

static void skydiveThrough(void *win, int on) { ((NSWindow *)win).ignoresMouseEvents = on != 0; }

// Whether macOS itself answers mods and the space bar: Control and Space
// changes the input source where there are several.
static int skydiveSpaceHeld(unsigned int mods) {
	CFArrayRef all = NULL;
	if (CopySymbolicHotKeys(&all) != noErr || all == NULL) return 0;
	int held = 0;
	for (NSDictionary *k in (NSArray *)all) {
		held |= [k[(id)kHISymbolicHotKeyEnabled] boolValue] && [k[(id)kHISymbolicHotKeyCode] intValue] == kVK_Space &&
			[k[(id)kHISymbolicHotKeyModifiers] unsignedIntValue] == mods;
	}
	CFRelease(all);
	return held;
}

static unsigned int skydiveControl(void) { return controlKey; }
*/
import "C"

import (
	"fmt"
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/settings"
)

// The window Skydive is typed and spoken to in, over every app: a panel as
// the quick panel is, which takes the keyboard without bringing magpie to
// the front, so what the model types goes to the app the user was in. Its
// page is assets/plugins/skydive/window.html, what it does is skydive.go's.

// skydiveWidth is the window's width, and skydiveStart the height it opens
// with until its page says its own; at the text size of 100%.
const (
	skydiveWidth = 440
	skydiveStart = 52
)

// skydiveHost is what the app keeps for the window; win, placed and page are
// the main thread's.
type skydiveHost struct {
	win    *application.WebviewWindow
	placed bool // it has been shown
	page   int  // the height its page asked for last

	say sync.Mutex // orders what is told of the window
	key sync.Mutex
	// the shortcut bound now, "" for none
	bound string
}

// startSkydive binds the shortcut as the app starts, if Skydive is on. A
// magpie this one took over from (before) may hold it until it has quit.
func (h *host) startSkydive(before int) {
	skydiveKeyHeld = func(s string) bool {
		return s == "Ctrl+Space" && C.skydiveSpaceHeld(C.skydiveControl()) != 0
	}
	skydiveThrough = func(on bool) {
		application.InvokeAsync(func() {
			if w := h.sky.win; w != nil && w.NativeWindow() != nil {
				C.skydiveThrough(w.NativeWindow(), C.int(boolInt(on)))
			}
		})
	}
	skydiveLoud = func(level float64) {
		application.InvokeAsync(func() {
			if w := h.sky.win; w != nil && windowOpen(w) {
				w.ExecJS(fmt.Sprintf(`window.skydiveLoud && window.skydiveLoud(%g)`, level))
			}
		})
	}
	h.app.OnShutdown(theSkydive.close)
	go func() {
		<-h.ready
		if before != 0 {
			awaitExit(before, handedOffWait)
		}
		if s := settings.Load(); s.Skydive && !handedOver.Load() {
			_ = theSkydive.bind(h, s.SkydivePrefs)
		}
	}()
}

// leaveSkydive is a magpie that handed over to the new version leaving the
// screen and the shortcut to it; on the main thread.
func (h *host) leaveSkydive() {
	h.dropSkydive()
	go func() {
		theSkydive.close()
		theSkydive.unbind(h)
	}()
}

// dropSkydive lets the window go; on the main thread.
func (h *host) dropSkydive() {
	w := h.sky.win
	if w == nil {
		return
	}
	hideWebview(w)
	dropWebView(w)
	h.sky.win, h.sky.placed = nil, false
	w.Close()
	h.saySkydive()
}

func skydiveOptions(query string) application.WebviewWindowOptions {
	o := panelOptions("darwin", "")
	o.Name, o.Title, o.URL = skydiveWindow, "Skydive", skydiveAsset+"?"+query
	o.HideOnEscape, o.HideOnFocusLost = false, false
	return o
}

// skydiveWin is the window, made when it is first asked for; on the main
// thread.
func (h *host) skydiveWin() *application.WebviewWindow {
	if h.sky.win != nil {
		return h.sky.win
	}
	z := h.zoom()
	o := skydiveOptions(h.query)
	o.Width, o.Height, o.Zoom = zoomed(skydiveWidth, z), zoomed(skydiveStart, z), z
	w := h.app.Window.NewWithOptions(o)
	h.sky.win = w
	if z != 1 {
		setPageZoom(w, z)
	}
	for _, e := range []events.WindowEventType{events.Mac.WindowDidBecomeKey, events.Mac.WindowDidResignKey} {
		w.OnWindowEvent(e, func(*application.WindowEvent) { h.saySkydive() })
	}
	// closed by the system it is hidden: a session goes on without it
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if application.InvokeSyncWithResult(func() bool { return h.sky.win == w }) {
			e.Cancel()
			h.HideSkydive()
		}
	})
	return w
}

// saySkydive tells the session how the window is, as it is by then.
func (h *host) saySkydive() {
	go func() {
		h.sky.say.Lock()
		defer h.sky.say.Unlock()
		var ids []uint32
		var shown, keyed bool
		application.InvokeSync(func() {
			w := h.sky.win
			if w == nil {
				return
			}
			if p := w.NativeWindow(); p != nil {
				if n := uint32(C.skydiveNumber(p)); n != 0 {
					ids = []uint32{n}
				}
				shown = windowOpen(w)
				keyed = shown && C.skydiveKeyed(p) != 0
			}
		})
		theSkydive.window(ids, shown, keyed)
	}()
}

func (h *host) ShowSkydive() {
	h.whenReady(func() { application.InvokeAsync(h.showSkydive) })
}

// showSkydive is on the main thread, as the rest that is told it here.
func (h *host) showSkydive() {
	w := h.skydiveWin()
	p := w.NativeWindow()
	if p == nil {
		return
	}
	if !windowOpen(w) {
		C.skydivePlace(p, C.int(zoomed(skydiveWidth, h.zoom())), C.int(boolInt(!h.sky.placed)))
		h.sky.placed = true
	}
	setPanelLevel(w)
	showWebview(w).Focus()
	w.ExecJS(`window.skydiveShown && window.skydiveShown()`)
	h.saySkydive()
}

func (h *host) HideSkydive() {
	application.InvokeSync(func() {
		if h.sky.win != nil && windowOpen(h.sky.win) {
			hideWebview(h.sky.win)
			h.saySkydive()
		}
	})
}

func (h *host) YieldSkydive() {
	application.InvokeSync(func() {
		if w := h.sky.win; w != nil && w.NativeWindow() != nil {
			C.skydiveYield(w.NativeWindow())
		}
	})
}

func (h *host) FitSkydive(height int) {
	application.InvokeSync(func() {
		if height > 0 {
			h.sky.page = height
		}
		h.fitSkydive()
	})
}

func (h *host) fitSkydive() {
	if w := h.sky.win; w != nil && w.NativeWindow() != nil {
		z := h.zoom()
		C.skydiveFit(w.NativeWindow(), C.int(zoomed(skydiveWidth, z)), C.int(zoomed(max(h.sky.page, skydiveStart), z)))
	}
}

// zoomSkydive puts the text size on the window; on the main thread.
func (h *host) zoomSkydive() {
	if h.sky.win != nil {
		setPageZoom(h.sky.win, h.zoom())
		h.fitSkydive()
	}
}

func (h *host) BindSkydive(s string) error {
	h.sky.key.Lock()
	defer h.sky.key.Unlock()
	gs, old := h.app.GlobalShortcut, h.sky.bound
	if old == s {
		return nil
	}
	if old != "" {
		if err := gs.Unregister(old); err != nil {
			log.Println("skydive shortcut:", err)
		}
		h.sky.bound = ""
	}
	if s == "" {
		return nil
	}
	if err := gs.Register(s, h.skydiveKeyPressed); err != nil {
		log.Println("skydive shortcut:", err)
		return errPanelKeyFailed
	}
	h.sky.bound = s
	return nil
}

// skydiveKeyPressed opens the window with the keyboard in it. Open already,
// it takes the keyboard, and with the keyboard in it it is put away.
func (h *host) skydiveKeyPressed() {
	h.whenReady(func() {
		application.InvokeAsync(func() {
			if w := h.sky.win; w != nil && windowOpen(w) && C.skydiveKeyed(w.NativeWindow()) != 0 {
				hideWebview(w)
				h.saySkydive()
				return
			}
			h.showSkydive()
		})
	})
}
