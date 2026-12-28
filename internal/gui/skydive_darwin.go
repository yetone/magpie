//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework Carbon
#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>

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

// The shadow under the window, soft and wide, in a window of its own that the
// pointer goes through. One macOS casts comes with a line round the window,
// and in a margin of the window's it would take the clicks meant for the
// app that is there.
static NSWindow *skydiveShade;
static const CGFloat skydiveSpread = 48; // how far it reaches at most
static CGFloat skydiveRound;             // the window's corners

static CALayer *skydiveCast(CGRect all, CGPathRef shape, CGFloat down, CGFloat soft, float dark) {
	CALayer *l = [CALayer layer];
	l.frame = all;
	l.shadowPath = shape;
	l.shadowColor = NSColor.blackColor.CGColor;
	l.shadowOffset = CGSizeMake(0, -down);
	l.shadowRadius = soft;
	l.shadowOpacity = dark;
	return l;
}

// skydiveShadow has the shadow as the window is now.
static void skydiveShadow(NSWindow *w) {
	NSRect f = NSInsetRect(w.frame, -skydiveSpread, -skydiveSpread);
	if (!skydiveShade) {
		skydiveShade = [[NSWindow alloc] initWithContentRect:f styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
		skydiveShade.releasedWhenClosed = NO;
		skydiveShade.opaque = NO;
		skydiveShade.backgroundColor = NSColor.clearColor;
		skydiveShade.hasShadow = NO;
		skydiveShade.ignoresMouseEvents = YES;
		skydiveShade.collectionBehavior = w.collectionBehavior;
		skydiveShade.contentView.wantsLayer = YES;
		[skydiveShade setAccessibilityElement:NO];
		// moved, raised, hidden and shown again with it from here on; only
		// not made as large
		[w addChildWindow:skydiveShade ordered:NSWindowBelow];
	}
	[skydiveShade setFrame:f display:YES];
	CGRect all = CGRectMake(0, 0, f.size.width, f.size.height), in = CGRectInset(all, skydiveSpread, skydiveSpread);
	CGPathRef shape = CGPathCreateWithRoundedRect(in, skydiveRound, skydiveRound, NULL);
	// none of it under the glass, which would show it: half a point in, where
	// the glass's edge is over it
	CGMutablePathRef round = CGPathCreateMutable();
	CGPathAddRect(round, NULL, all);
	CGPathAddRoundedRect(round, NULL, CGRectInset(in, .5, .5), skydiveRound - .5, skydiveRound - .5);
	CAShapeLayer *mask = [CAShapeLayer layer];
	mask.frame = all;
	mask.contentsScale = 2;
	mask.fillRule = kCAFillRuleEvenOdd;
	mask.path = round;
	CALayer *room = skydiveShade.contentView.layer;
	[CATransaction begin];
	[CATransaction setDisableActions:YES];
	room.sublayers = @[ skydiveCast(all, shape, 10, 17, .16), skydiveCast(all, shape, 2, 4, .08) ];
	room.mask = mask;
	[CATransaction commit];
	CGPathRelease(round);
	CGPathRelease(shape);
}

// The number of the shadow's window, 0 with none.
static unsigned int skydiveShadeNumber(void) { return skydiveShade ? skydiveNumber(skydiveShade) : 0; }

static void skydiveDrop(void) {
	[skydiveShade.parentWindow removeChildWindow:skydiveShade];
	[skydiveShade close];
	[skydiveShade release];
	skydiveShade = nil;
}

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
	skydiveShadow(w);
}

// The glass of macOS 26 and later; nil before.
static Class skydiveGlassClass(void) { return NSClassFromString(@"NSGlassEffectView"); }

static int skydiveHasGlass(void) { return skydiveGlassClass() != nil; }

// skydiveClear has the page draw no ground of its own, by the key tintPanel
// uses: Wails leaves that to a build tag magpie isn't built with. Says 0 when
// it can't be done, and what is behind the page is then out of sight.
static int skydiveClear(NSWindow *w) {
	if (![w respondsToSelector:@selector(webView)]) return 0;
	NSView *web = [w performSelector:@selector(webView)];
	@try {
		[web setValue:@NO forKey:@"drawsBackground"];
	} @catch (NSException *e) {
		return 0;
	}
	// Wails made it a point larger than the window, which would lay the
	// page's ground over the light on the glass's edge
	web.frame = web.superview.bounds;
	return web != nil;
}

// The window's corners, and whether it is dark (0 or 1; -1 as the Mac is),
// which what is behind its page goes by. That is a sheet of glass where
// macOS has it, and else the frosted panel Wails put there.
static void skydiveDress(void *win, double corner, int dark) {
	NSWindow *w = (NSWindow *)win;
	w.appearance = dark < 0 ? nil : [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
	NSView *room = w.contentView, *glass = nil;
	Class made = skydiveGlassClass();
	double cut = corner;
	if (skydiveClear(w) && made) {
		for (NSView *v in room.subviews)
			if ([v isKindOfClass:made]) glass = v;
		if (!glass) {
			glass = [[[made alloc] initWithFrame:room.bounds] autorelease];
			glass.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
			[room addSubview:glass positioned:NSWindowBelow relativeTo:nil];
		}
		[glass setValue:@(corner) forKey:@"cornerRadius"];
		// The glass casts a shadow of its own, which would fill the window's
		// corners. A point wider than the glass's, this leaves the light on
		// its edge.
		cut = corner - 1;
	}
	room.layer.cornerRadius = cut; // Wails has it cut to them
	w.hasShadow = NO;
	skydiveRound = corner;
	skydiveShadow(w);
}

// As tall as its page, its top edge where it is, on the screen it is on.
static void skydiveFit(void *win, int width, int height) {
	NSWindow *w = (NSWindow *)win;
	NSRect f = w.frame, room = (w.screen ?: skydiveScreen(w)).visibleFrame;
	height = MIN(height, (int)room.size.height - 16);
	if (f.size.width == width && f.size.height == height) return;
	f = NSMakeRect(round(NSMidX(f) - width / 2.0), MAX(NSMaxY(f) - height, NSMinY(room)), width, height);
	[w setFrame:f display:YES];
	skydiveShadow(w);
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
	"net/url"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/settings"
)

// The window Skydive is typed and spoken to in, over every app: a panel as
// the quick panel is, which takes the keyboard without bringing magpie to
// the front, so what the model types goes to the app the user was in. Its
// page is assets/plugins/skydive/window.html, what it does is skydive.go's.

// skydiveWidth is the window's width, skydiveStart the height it opens with
// until its page says its own, and skydiveCorner the radius of its corners,
// as window.css has it; at the text size of 100%.
const (
	skydiveWidth  = 460
	skydiveStart  = 56
	skydiveCorner = 28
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
	skydiveDress = func() { application.InvokeAsync(h.dressSkydive) }
	h.app.OnShutdown(theSkydive.close)
	go func() {
		<-h.ready
		if before != 0 {
			awaitExit(before, handedOffWait)
		}
		if !handedOver.Load() {
			theSkydive.mu.Lock()
			theSkydive.app = h
			theSkydive.mu.Unlock()
			if settings.Load().Skydive {
				theSkydive.follow()
			}
		}
	}()
}

// leaveSkydive is a magpie that handed over to the new version leaving the
// screen and the shortcut to it; on the main thread.
func (h *host) leaveSkydive() {
	h.dropSkydive()
	go func() {
		theSkydive.mu.Lock()
		theSkydive.app = nil
		theSkydive.mu.Unlock()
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
	C.skydiveDrop()
	h.sky.win, h.sky.placed = nil, false
	w.Close()
	h.saySkydive()
}

func skydiveOptions(query string, glass bool) application.WebviewWindowOptions {
	o := panelOptions("darwin", "")
	o.Name, o.Title, o.URL = skydiveWindow, "Skydive", skydiveAsset+"?"+query
	o.HideOnEscape, o.HideOnFocusLost = false, false
	o.Mac.CornerRadius = skydiveCorner
	// or Wails has macOS draw one each time it is shown
	o.Mac.DisableShadow = true
	if glass { // which goes behind the page in place of the frosted panel (dressSkydive)
		o.Mac.Backdrop = application.MacBackdropTransparent
		o.URL += "&glass=1"
	}
	return o
}

// skydiveWin is the window, made when it is first asked for; on the main
// thread.
func (h *host) skydiveWin() *application.WebviewWindow {
	if h.sky.win != nil {
		return h.sky.win
	}
	z := h.zoom()
	o := skydiveOptions(h.query, C.skydiveHasGlass() != 0)
	o.Width, o.Height, o.Zoom = zoomed(skydiveWidth, z), zoomed(skydiveStart, z), z
	sayInputLevel()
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
		var ids, shades []uint32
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
				if n := uint32(C.skydiveShadeNumber()); n != 0 {
					shades = []uint32{n}
				}
				shown = windowOpen(w)
				keyed = shown && C.skydiveKeyed(p) != 0
			}
		})
		theSkydive.window(ids, shades, shown, keyed)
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
	h.dressSkydive()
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
		h.dressSkydive()
		h.fitSkydive()
	}
}

// dressSkydive has what is behind the window's page look as the page does:
// its corners, and light or dark as Settings say; on the main thread.
func (h *host) dressSkydive() {
	if w := h.sky.win; w != nil && w.NativeWindow() != nil {
		C.skydiveDress(w.NativeWindow(), C.double(skydiveCorner*h.zoom()), C.int(skydiveDark(h.query, settings.Load().Theme)))
	}
}

// skydiveDark is whether the window is dark: 1 or 0, and -1 for as the Mac
// is. A theme in the query goes before the one set, as for its page.
func skydiveDark(query, set string) int {
	if q, err := url.ParseQuery(query); err == nil && q.Get("theme") != "" {
		set = q.Get("theme")
	}
	switch set {
	case "light":
		return 0
	case "dark":
		return 1
	}
	return -1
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
