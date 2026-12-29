//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>

static void setMovesToActiveSpace(void *win, int on) {
	NSWindow *w = (NSWindow *)win;
	if (on) w.collectionBehavior |= NSWindowCollectionBehaviorMoveToActiveSpace;
	else w.collectionBehavior &= ~NSWindowCollectionBehaviorMoveToActiveSpace;
}

static int movesToActiveSpace(void *win) {
	return (((NSWindow *)win).collectionBehavior & NSWindowCollectionBehaviorMoveToActiveSpace) != 0;
}

static int onActiveSpace(void *win) {
	return ((NSWindow *)win).isOnActiveSpace;
}

// On every Space and over a full-screen app's.
static int joinsFullScreenSpaces(void *win) {
	NSWindowCollectionBehavior b = ((NSWindow *)win).collectionBehavior;
	return (b & NSWindowCollectionBehaviorCanJoinAllSpaces) != 0 && (b & NSWindowCollectionBehaviorFullScreenAuxiliary) != 0;
}

// A non-activating panel: shown and focused, it leaves the app that is
// active so, and the Space the user is on with it.
static int nonActivating(void *win) {
	NSWindow *w = (NSWindow *)win;
	return [w isKindOfClass:[NSPanel class]] && (w.styleMask & NSWindowStyleMaskNonactivatingPanel) != 0;
}

// The quick panel's level, a menu bar extra's (NSStatusWindowLevel):
// over normal and floating windows, the Dock and the menu bar, and under
// pop-up menus and a screenshot tool's overlay above it. Wails'
// PositionWindow puts the window it places at NSPopUpMenuWindowLevel,
// where WeChat's screenshot couldn't cover the panel (zyh6036 on X).
static void setPanelLevel(void *win) {
	[(NSWindow *)win setLevel:NSStatusWindowLevel];
}

static long statusLevel(void) { return (long)NSStatusWindowLevel; }

// An input method puts its candidates over the window of the view it types
// into by asking the view for that window's level, which a view above
// NSFloatingWindowLevel is to say (NSTextInputClient.h). NSTextView does
// and WKWebView doesn't, so they were drawn at a lower one, under the quick
// panel and Skydive's window (#11305). WebKit's own answer, if it comes to
// have one, is left as it is.
static NSInteger levelOfWindow(NSView *v, SEL s) {
	return v.window.level;
}

static void sayInputLevel(void) {
	SEL s = @selector(windowLevel);
	if (![WKWebView instancesRespondToSelector:s]) class_addMethod([WKWebView class], s, (IMP)levelOfWindow, "q@:");
}

// What an input method typing into win's page is told, -1 for nothing.
static long inputLevel(void *win) {
	NSMutableArray<NSView *> *left = [NSMutableArray arrayWithObject:((NSWindow *)win).contentView];
	while (left.count) {
		NSView *v = left.lastObject;
		[left removeLastObject];
		if ([v isKindOfClass:[WKWebView class]]) {
			return [v respondsToSelector:@selector(windowLevel)] ? (long)[(id<NSTextInputClient>)v windowLevel] : -1;
		}
		[left addObjectsFromArray:v.subviews];
	}
	return -1;
}

static long windowLevel(void *win) {
	return (long)((NSWindow *)win).level;
}

// Can be made key: a borderless window can't unless its class says so,
// as Wails' panel class does.
static int canBeKey(void *win) {
	return ((NSWindow *)win).canBecomeKeyWindow;
}

// Whether this session lets an app that isn't active make a
// non-activating panel key from code: a plain titled one is shown and
// made key as the quick panel is. With no click or key press behind it,
// macOS 26.2 left even that one not key on a Mac no one was at (#2450).
static int sessionKeysPanels(void) {
	NSPanel *p = [[NSPanel alloc] initWithContentRect:NSMakeRect(0, 0, 40, 40)
		styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskNonactivatingPanel
		backing:NSBackingStoreBuffered defer:NO];
	p.releasedWhenClosed = NO;
	[p orderFrontRegardless];
	[p makeKeyWindow];
	int key = p.isKeyWindow;
	[p orderOut:nil];
	[p release];
	return key;
}

// Frontmost: the app whose menu bar shows, and whose Space the Mac goes
// to. A non-activating panel made key leaves another app frontmost.
static int appFrontmost(void) {
	return [NSWorkspace sharedWorkspace].frontmostApplication.processIdentifier == NSProcessInfo.processInfo.processIdentifier;
}

// Ordered in and not in the Dock: on a Space of its own, or covered, it is
// still open, where Wails' IsVisible (its occlusion state) says it isn't.
static int windowOpen(void *win) {
	NSWindow *w = (NSWindow *)win;
	return w.isVisible && !w.isMiniaturized;
}

// The windows that were open as magpie was hidden (Command-H, Hide
// Others): hiding orders every window out, and Command-Tab back orders
// these in again. Weak, so a window let go isn't kept.
static NSHashTable *openWhenHidden;

static void watchHide(void) {
	if (openWhenHidden != nil) return;
	openWhenHidden = [[NSHashTable weakObjectsHashTable] retain];
	[[NSNotificationCenter defaultCenter] addObserverForName:NSApplicationWillHideNotification object:nil queue:nil usingBlock:^(NSNotification *n) {
		[openWhenHidden removeAllObjects];
		for (NSWindow *w in NSApp.windows) {
			if (w.isVisible) [openWhenHidden addObject:w];
		}
	}];
}

// Up: ordered in on any Space, covered by other windows or not, or
// minimised, or open as magpie was hidden. Only a window magpie closed
// itself is down. The occlusion state, Wails' IsVisible, says a window
// covered by another app's is not visible.
static int windowUp(void *win) {
	NSWindow *w = (NSWindow *)win;
	return w.isVisible || w.isMiniaturized || (NSApp.isHidden && [openWhenHidden containsObject:w]);
}

static void orderBack(void *win) {
	[(NSWindow *)win orderBack:nil];
}

static double setAlpha(void *win, double a) {
	NSWindow *w = (NSWindow *)win;
	double was = w.alphaValue;
	w.alphaValue = a;
	return was;
}

static double alphaOf(void *win) {
	return ((NSWindow *)win).alphaValue;
}

// above says whether a is in front of b among this app's windows.
static int above(void *a, void *b) {
	for (NSWindow *w in [NSApp orderedWindows]) {
		if (w == (NSWindow *)a) return 1;
		if (w == (NSWindow *)b) return 0;
	}
	return 0;
}

static void activateApp(void) {
	[NSApp activateIgnoringOtherApps:YES];
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// setMovesToActiveSpace says whether w, ordered front or its app activated,
// is moved to the Space the user is on, rather than taking the user to its
// own; on the main thread.
func setMovesToActiveSpace(w *application.WebviewWindow, on bool) {
	if p := w.NativeWindow(); p != nil {
		C.setMovesToActiveSpace(p, C.int(boolInt(on)))
	}
}

// movesToActiveSpace says whether it is; on the main thread.
func movesToActiveSpace(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.movesToActiveSpace(p) != 0
}

// onActiveSpace says whether w is on the Space the user is on; on the main
// thread.
func onActiveSpace(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.onActiveSpace(p) != 0
}

// joinsFullScreenSpaces says whether w is on every Space, a full-screen
// app's too, as the quick panel is (#2141); on the main thread.
func joinsFullScreenSpaces(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.joinsFullScreenSpaces(p) != 0
}

// setPanelLevel puts the quick panel at a menu bar extra's level, after
// Wails' PositionWindow put it at a pop-up menu's; on the main thread.
func setPanelLevel(w *application.WebviewWindow) {
	if p := w.NativeWindow(); p != nil {
		C.setPanelLevel(p)
	}
}

// panelLevel is w's window level, -1 with no window; on the main thread.
func panelLevel(w *application.WebviewWindow) int {
	if p := w.NativeWindow(); p != nil {
		return int(C.windowLevel(p))
	}
	return -1
}

// sayInputLevel has every page say which level its window is at when an
// input method asks, for its candidates to be drawn over the window; before
// the first window above NSFloatingWindowLevel is made, on the main thread.
func sayInputLevel() { C.sayInputLevel() }

// inputLevelOK says whether an input method typing into w's page is told
// the level w is at; on the main thread.
func inputLevelOK(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.inputLevel(p) == C.windowLevel(p)
}

// panelLevelOK says whether w is at a menu bar extra's level; on the
// main thread.
func panelLevelOK(w *application.WebviewWindow) bool {
	return panelLevel(w) == int(C.statusLevel())
}

// canBeKey says whether w can be made key, take the keyboard; on the
// main thread.
func canBeKey(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.canBeKey(p) != 0
}

// sessionKeysPanels says whether this session makes a non-activating
// panel key when an app that isn't active asks with no input behind it,
// which decides whether a test can see the quick panel take the keyboard
// (#2450); on the main thread.
func sessionKeysPanels() bool { return C.sessionKeysPanels() != 0 }

// nonActivating says whether w shows and takes the keyboard without
// activating magpie, as the quick panel does (#2141); on the main thread.
func nonActivating(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.nonActivating(p) != 0
}

// appFrontmost says whether magpie is the frontmost app, the one whose
// menu bar shows; on the main thread.
func appFrontmost() bool { return C.appFrontmost() != 0 }

// windowOpen says whether w is open: shown, on any Space, and not
// minimised; on the main thread.
func windowOpen(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.windowOpen(p) != 0
}

// windowUp says whether w is up, as the user sees it: open on any Space,
// covered or not, minimised, or open as magpie was hidden; on the main thread.
// Lightweight mode lets go only of a window that isn't, and the Dock and a
// restart keep the window that is (#1381).
func windowUp(w *application.WebviewWindow) bool {
	p := w.NativeWindow()
	return p != nil && C.windowUp(p) != 0
}

// showBehind shows w behind every window at its level, other apps' too,
// with show, which orders it front; on the main thread. It is see-through
// until it is at the back, so it is never drawn over them.
func showBehind(w *application.WebviewWindow, show func()) {
	p := w.NativeWindow()
	if p == nil {
		show()
		return
	}
	was := C.setAlpha(p, 0)
	show()
	C.orderBack(p)
	C.setAlpha(p, was)
}

// windowAlpha is w's alpha, 0 to 1; on the main thread.
func windowAlpha(w *application.WebviewWindow) float64 {
	if p := w.NativeWindow(); p != nil {
		return float64(C.alphaOf(p))
	}
	return 0
}

// inFrontOf says whether a is in front of b; on the main thread.
func inFrontOf(a, b *application.WebviewWindow) bool {
	pa, pb := a.NativeWindow(), b.NativeWindow()
	return pa != nil && pb != nil && C.above(pa, pb) != 0
}

// watchHide keeps which windows were open as magpie was hidden, for
// windowUp; called once, before the app runs.
func watchHide() { C.watchHide() }

// activateApp brings magpie to the front as the Mac does for a click on its
// Dock icon: to the Space its window is on, as the user's Mission Control
// settings say; on the main thread.
func activateApp() { C.activateApp() }
