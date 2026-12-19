//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <crt_externs.h>
#import <mach-o/loader.h>
#import <objc/message.h>
#import <objc/runtime.h>

static const NSWindowButton lightKinds[3] = {NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton};

// MagpieLights keeps a window's traffic lights where its toolbar had put
// them, once the toolbar is gone. AppKit lays the title bar out again
// whenever it changes (a resize or zoom, leaving full screen, a new title or
// appearance), with its own height for the title bar and its own place for
// the lights. Each time, they're put back once AppKit is done: at once after
// a resize, whose animation draws its frames before the run loop turns, else
// as the run loop turns. While AppKit lays them out they can't be: it
// ignores a move of the light it is placing. When the system's appearance
// changes (light or dark, more contrast or less transparency), and at times
// on the way into full screen, AppKit draws the title bar at its own height
// before the run loop turns: the lights keep their distance from its top,
// not its bottom, which would draw them above the window.
@interface MagpieLights : NSObject {
@public
	NSWindow *win;  // not held: the window holds this; nil once it closes
	CGFloat height; // the title bar's, as the toolbar had it
	CGFloat x[3], top[3];
	BOOL busy, pending;
}
@end

@implementation MagpieLights
- (void)apply {
	if (busy || win == nil || (win.styleMask & NSWindowStyleMaskFullScreen)) return;
	NSView *bar = [win standardWindowButton:NSWindowCloseButton].superview, *box = bar.superview, *frame = box.superview;
	if (frame == nil) return;
	busy = YES;
	BOOL moved = NO;
	NSRect f = box.frame;
	NSRect want = NSMakeRect(f.origin.x, frame.isFlipped ? 0 : NSHeight(frame.bounds) - height, f.size.width, height);
	if (!NSEqualRects(f, want)) {
		box.frame = want;
		moved = YES;
	}
	for (int i = 0; i < 3; i++) {
		NSButton *b = [win standardWindowButton:lightKinds[i]];
		if (b.superview != bar) continue;
		NSAutoresizingMaskOptions keepTop = bar.isFlipped ? NSViewMaxYMargin : NSViewMinYMargin;
		if (b.autoresizingMask != keepTop) b.autoresizingMask = keepTop;
		NSPoint o = NSMakePoint(x[i], bar.isFlipped ? top[i] : NSHeight(bar.bounds) - top[i] - NSHeight(b.frame));
		if (!NSEqualPoints(b.frame.origin, o)) {
			[b setFrameOrigin:o];
			moved = YES;
		}
	}
	// AppKit follows the mouse over the lights, to show their symbols, where
	// it laid them out; it looks again where they are as when a live resize
	// ends (and during one, it will then).
	if (moved && !frame.inLiveResize) [frame viewDidEndLiveResize];
	busy = NO;
}

- (void)later {
	if (pending) return;
	pending = YES;
	CFRunLoopPerformBlock(CFRunLoopGetMain(), kCFRunLoopCommonModes, ^{
		pending = NO;
		[self apply];
	});
	CFRunLoopWakeUp(CFRunLoopGetMain());
}
- (void)changed:(NSNotification *)n {
	if (!busy) [self later];
}
- (void)resized:(NSNotification *)n {
	[self apply];
	[self later];
}
- (void)closing:(NSNotification *)n {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
	win = nil;
}
- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
	[super dealloc];
}
@end

static char lightsKey;

// A sheet, such as the folder chooser, begins below the title bar, as it
// began below the toolbar. With neither, AppKit lets it rise to the window's
// top, over the header: macOS 26 centres a sheet, so in a short window.
static NSRect sheetBelowTitlebar(id self, SEL _cmd, NSWindow *w, NSWindow *sheet, NSRect r) {
	MagpieLights *l = objc_getAssociatedObject(w, &lightsKey);
	if (l != nil && l->win != nil && !(w.styleMask & NSWindowStyleMaskFullScreen)) r.origin.y = NSHeight(w.frame) - l->height;
	return r;
}

// A first press on the window while it isn't the key one (another app's is
// in front) moves it from anywhere in the title bar the toolbar had, as
// AppKit moved it then. AppKit now does so only in its own, a plain title
// bar's top 32pt, and the page doesn't take a first press: below that, the
// press would only bring the window forward. As AppKit does, a press on a
// view that takes it (a traffic light, an edge that resizes) is left alone.
static NSEvent *firstPress(NSEvent *e) {
	NSWindow *w = e.window;
	MagpieLights *l = w == nil ? nil : objc_getAssociatedObject(w, &lightsKey);
	if (l == nil || l->win == nil || w.isKeyWindow || !w.isMovable || e.clickCount != 1 || (w.styleMask & NSWindowStyleMaskFullScreen)) return e;
	NSView *frame = w.contentView.superview;
	NSPoint p = e.locationInWindow;
	// The content layout rect begins below AppKit's title bar.
	if (frame == nil || !NSPointInRect(p, w.contentLayoutRect) || NSHeight(frame.bounds) - p.y >= l->height) return e;
	NSView *hit = [frame hitTest:p];
	if (hit == nil || [hit acceptsFirstMouse:e]) return e;
	[w performWindowDragWithEvent:e];
	return e;
}

// Whether AppKit gives this program the design of macOS 26, where a toolbar
// can give a window larger corners (see toolbarRounder): from macOS 26, for a program linked against
// the macOS 26 SDK or a later one, unless its Info.plist asks for the earlier
// design (UIDesignRequiresCompatibility). Each is read at run time. The SDK is
// the one the program names, which depends on the toolchain that linked it:
// in LC_BUILD_VERSION, or in LC_VERSION_MIN_MACOSX in a program that runs on
// macOS 10.13, as go build links one for an Intel Mac. The macOS version
// isn't asked with @available(macOS 26.0, *): without make's flags, clang
// compiles this code for the Mac's own macOS, though the program is linked to
// run on earlier ones too, and on a Mac with macOS 26 the check would be
// compiled away.
static BOOL designOf26(void) {
	if (![NSProcessInfo.processInfo isOperatingSystemAtLeastVersion:(NSOperatingSystemVersion){26, 0, 0}]) return NO;
	id compat = [NSBundle.mainBundle objectForInfoDictionaryKey:@"UIDesignRequiresCompatibility"];
	if ([compat respondsToSelector:@selector(boolValue)] && [compat boolValue]) return NO;
	const struct mach_header_64 *h = _NSGetMachExecuteHeader();
	const struct load_command *c = (const struct load_command *)(h + 1);
	for (uint32_t i = 0; i < h->ncmds; i++, c = (const struct load_command *)((const char *)c + c->cmdsize)) {
		if (c->cmd == LC_BUILD_VERSION) return ((const struct build_version_command *)c)->sdk >= 0x1A0000; // 26.0
		if (c->cmd == LC_VERSION_MIN_MACOSX) return ((const struct version_min_command *)c)->sdk >= 0x1A0000;
	}
	return NO;
}

// The corner radius AppKit gives w; -1 when it doesn't say. No public API
// gives it.
static CGFloat cornerRadiusOf(NSWindow *w) {
	SEL s = sel_registerName("_cornerRadius");
	if (![w respondsToSelector:s]) return -1;
	return ((CGFloat (*)(id, SEL))objc_msgSend)(w, s);
}

// Whether w's toolbar gives it larger corners than a plain title bar would:
// w is held against a window of its style with no toolbar, never shown. In
// the design of macOS 26 it does on macOS 26 (26pt, Finder's, against 16pt);
// macOS 27 gives both 16pt. When AppKit doesn't tell the radius, the design
// decides.
static BOOL toolbarRounder(NSWindow *w) {
	NSWindow *plain = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 400, 300) styleMask:w.styleMask
		backing:NSBackingStoreBuffered defer:YES];
	plain.titlebarAppearsTransparent = w.titlebarAppearsTransparent;
	plain.titleVisibility = w.titleVisibility;
	CGFloat r = cornerRadiusOf(w), pr = cornerRadiusOf(plain);
	[plain release];
	return r < 0 || pr < 0 || r - pr >= 0.5;
}

// The main window has an empty toolbar only to inset the traffic lights
// into the page's header (MacTitleBarHiddenInset), centred 26pt below the
// top, level with the logo in the header and in the sidebar. In the earlier
// design (see designOf26: macOS 15 and before, or a program linked against
// an earlier SDK) the toolbar's automatic style centres them at 19pt (u-00a0,
// #10714), so the toolbar is made unified, which puts them at 26pt; in the
// design of macOS 26 the automatic style puts them there already.
//
// In the design of macOS 26 a window with a toolbar has larger corners
// (Finder's) than one with a plain title bar (TextEdit's, and an Electron
// app's that insets its lights by moving them). The toolbar is taken off,
// and the lights are kept where it had them, so the header still fits them.
// The toolbar stays where it doesn't change the corners: in the earlier
// design, and on macOS 27, which gives a toolbar's window a plain title
// bar's corners (toolbarRounder); with its lights on the right (a
// right-to-left language); or with a title bar not laid out as expected.
static void insetLights(void *p) {
	NSWindow *w = (NSWindow *)p;
	if (!designOf26()) {
		if (w.toolbar != nil && w.toolbarStyle != NSWindowToolbarStyleUnified) w.toolbarStyle = NSWindowToolbarStyleUnified;
		return;
	}
	if (w.toolbar == nil || objc_getAssociatedObject(w, &lightsKey) != nil) return;
	if (!toolbarRounder(w)) return;
	if (w.windowTitlebarLayoutDirection == NSUserInterfaceLayoutDirectionRightToLeft) return;
	NSView *bar = [w standardWindowButton:NSWindowCloseButton].superview, *box = bar.superview, *frame = box.superview;
	if (frame == nil) return;
	[frame layoutSubtreeIfNeeded];
	MagpieLights *l = [[[MagpieLights alloc] init] autorelease];
	l->win = w;
	l->height = NSHeight(box.frame);
	NSView *views[5] = {box, bar};
	for (int i = 0; i < 3; i++) {
		NSButton *b = [w standardWindowButton:lightKinds[i]];
		if (b == nil || b.superview != bar) return;
		l->x[i] = b.frame.origin.x;
		l->top[i] = bar.isFlipped ? NSMinY(b.frame) : NSHeight(bar.bounds) - NSMaxY(b.frame);
		views[2 + i] = b;
	}
	objc_setAssociatedObject(w, &lightsKey, l, OBJC_ASSOCIATION_RETAIN);
	NSNotificationCenter *nc = [NSNotificationCenter defaultCenter];
	for (int i = 0; i < 5; i++) {
		views[i].postsFrameChangedNotifications = YES;
		[nc addObserver:l selector:@selector(changed:) name:NSViewFrameDidChangeNotification object:views[i]];
	}
	[nc addObserver:l selector:@selector(resized:) name:NSWindowDidResizeNotification object:w];
	[nc addObserver:l selector:@selector(closing:) name:NSWindowWillCloseNotification object:w];
	static BOOL watchingPresses;
	if (!watchingPresses) {
		watchingPresses = YES;
		[NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown handler:^NSEvent *(NSEvent *e) { return firstPress(e); }];
	}
	// Wails' window delegate leaves sheets to AppKit; it's taught to place
	// this window's (a window without the helper keeps AppKit's place).
	SEL s = @selector(window:willPositionSheet:usingRect:);
	id d = w.delegate;
	if (d != nil && ![d respondsToSelector:s])
		class_addMethod([d class], s, (IMP)sheetBelowTitlebar, protocol_getMethodDescription(@protocol(NSWindowDelegate), s, NO, YES).types);
	w.toolbar = nil;
	[l apply];
}

// solidFrame makes a titled window opaque, its background the page's own
// ground in light and dark (app.css's --bg). Wails makes every window
// see-through (setOpaque:NO, a clear background), and the window server
// then draws such a window's frame and shadow from its rectangle, not
// AppKit's rounded shape: picked from Stage Manager's strip, or brought
// forward after another app, magpie's window showed a square frame behind
// its rounded corners (aetroxxx on Discord, macOS 27). An opaque titled
// window is rounded by the window server itself, as every other app's is.
// The page covers the whole window, so the background shows only where it
// hasn't drawn yet, as an edge in a resize. A borderless window (the tray
// panel, see-through for its frosted backdrop and rounded by its own
// layer) is left alone.
static void solidFrame(void *p) {
	NSWindow *w = (NSWindow *)p;
	if (w.isOpaque || !(w.styleMask & NSWindowStyleMaskTitled)) return;
	w.backgroundColor = [NSColor colorWithName:nil dynamicProvider:^NSColor *(NSAppearance *a) {
		BOOL dark = [[a bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]] isEqualToString:NSAppearanceNameDarkAqua];
		return dark ? [NSColor colorWithSRGBRed:0x1a/255.0 green:0x1a/255.0 blue:0x1e/255.0 alpha:1]
			: [NSColor colorWithSRGBRed:0xf4/255.0 green:0xf4/255.0 blue:0xf6/255.0 alpha:1];
	}];
	w.opaque = YES;
	[w invalidateShadow];
}

// quietToolbar takes the menu off the main window's toolbar: a right-click
// on the title bar (by the traffic lights) offered Icon and Text, Icon Only
// and Text Only, for a toolbar that is empty and there only to inset the
// lights (AlanWang1027713 on X). macOS 15 and later have a switch for it
// (allowsDisplayModeCustomization); earlier ones, back to macOS 12, are
// asked through AppKit's own, which the newer ones still answer. Each is
// looked up at run time, as the SDK that builds magpie may be older than
// the system it runs on.
static void quietToolbar(void *p) {
	NSToolbar *t = ((NSWindow *)p).toolbar;
	if (t == nil) return;
	t.allowsUserCustomization = NO;
	SEL s = sel_registerName("setAllowsDisplayModeCustomization:");
	if ([t respondsToSelector:s]) ((void (*)(id, SEL, BOOL))objc_msgSend)(t, s, NO);
	s = sel_registerName("_setWantsToolbarContextMenu:");
	if ([t respondsToSelector:s]) ((void (*)(id, SEL, BOOL))objc_msgSend)(t, s, NO);
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// plainTitlebar gives the main window, in the design of macOS 26, the
// corners of a window with a plain title bar, and in the earlier design a
// unified toolbar (see insetLights); either way the traffic lights stay
// inset into the page's header, level with its logo. Where the toolbar stays, it has
// no menu (quietToolbar). The window is opaque (solidFrame).
func plainTitlebar(w *application.WebviewWindow) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			C.solidFrame(p)
			C.quietToolbar(p)
			C.insetLights(p)
		}
	})
}

// solidFrame makes a titled window opaque, so its frame and shadow follow
// its rounded corners (see the C solidFrame); on the main thread or off it.
func solidFrame(w *application.WebviewWindow) {
	application.InvokeSync(func() {
		if p := w.NativeWindow(); p != nil {
			C.solidFrame(p)
		}
	})
}

func nameWindow(*application.WebviewWindow, string) {}

func ownFrame(*application.WebviewWindow) {}
