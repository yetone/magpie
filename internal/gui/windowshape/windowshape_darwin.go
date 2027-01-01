//go:build cgo

package windowshape

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/message.h>
#import <objc/runtime.h>
#include <stdlib.h>

// AppKit's own: no public API gives a window's corner radius.
static double cornerRadius(void *p) {
	SEL s = sel_registerName("_cornerRadius");
	if (![(id)p respondsToSelector:s]) return -1;
	return ((CGFloat (*)(id, SEL))objc_msgSend)((id)p, s);
}

static int hasToolbar(void *p) { return ((NSWindow *)p).toolbar != nil; }

static int isOpaque(void *p) { return ((NSWindow *)p).isOpaque; }

static void lights(void *p, double *out) {
	NSWindow *w = (NSWindow *)p;
	NSWindowButton kinds[3] = {NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton};
	for (int i = 0; i < 3; i++) {
		NSButton *b = [w standardWindowButton:kinds[i]];
		NSRect r = [b convertRect:b.bounds toView:nil];
		out[2 * i] = NSMidX(r);
		out[2 * i + 1] = NSHeight(w.frame) - NSMidY(r);
	}
	out[6] = NSHeight([w standardWindowButton:NSWindowCloseButton].superview.superview.frame);
}

// The menu a right-click 20pt below the top of w, by its traffic lights,
// gets from the window's frame, where one the page passes up ends: its
// items' titles, a line for a separator, joined by newlines; "" for none.
static char *titlebarMenu(void *p) {
	NSWindow *w = (NSWindow *)p;
	NSView *frame = w.contentView.superview;
	NSEvent *e = [NSEvent mouseEventWithType:NSEventTypeRightMouseDown location:NSMakePoint(120, NSHeight(w.frame) - 20)
		modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:w.windowNumber context:nil
		eventNumber:0 clickCount:1 pressure:1];
	NSMutableArray *items = [NSMutableArray array];
	for (NSMenuItem *i in [frame menuForEvent:e].itemArray) [items addObject:i.isSeparatorItem ? @"-" : i.title];
	return strdup([items componentsJoinedByString:@"\n"].UTF8String);
}

static void *beginSheet(void *p, double h) {
	NSWindow *s = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 400, h) styleMask:NSWindowStyleMaskTitled
		backing:NSBackingStoreBuffered defer:NO];
	[(NSWindow *)p beginSheet:s completionHandler:nil];
	return s;
}

static double sheetTop(void *p, void *s) {
	return NSMaxY(((NSWindow *)p).frame) - NSMaxY(((NSWindow *)s).frame);
}

static void endSheet(void *p, void *s) {
	[(NSWindow *)p endSheet:(NSWindow *)s];
	[(NSWindow *)s release];
}

// What is behind the page of w: out is the glass's radius (-1 for no
// glass), the radius the window's content is cut to (0 for not cut), whether
// the window is dark, whether the page draws a ground of its own, and the
// width and height of the content, the page and the glass.
static void behind(void *p, double *out) {
	NSWindow *w = (NSWindow *)p;
	NSView *room = w.contentView, *page = [w performSelector:@selector(webView)], *glass = nil;
	Class made = NSClassFromString(@"NSGlassEffectView");
	for (NSView *v in room.subviews) {
		if (v == page) break; // the rest is over it
		if (made && [v isKindOfClass:made]) glass = v;
	}
	out[0] = glass ? [[glass valueForKey:@"cornerRadius"] doubleValue] : -1;
	out[1] = room.layer.masksToBounds ? room.layer.cornerRadius : 0;
	out[2] = [[w.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]]
		isEqualToString:NSAppearanceNameDarkAqua];
	out[3] = [[page valueForKey:@"drawsBackground"] boolValue];
	NSView *all[3] = {room, page, glass};
	for (int i = 0; i < 3; i++) {
		out[4 + 2 * i] = NSWidth(all[i].frame);
		out[5 + 2 * i] = NSHeight(all[i].frame);
	}
	out[10] = w.hasShadow;
	NSWindow *shade = w.childWindows.firstObject;
	out[11] = shade != nil;
	out[12] = shade.ignoresMouseEvents && !shade.hasShadow && !shade.opaque && shade.alphaValue == 1;
	NSRect in = w.frame, f = shade.frame;
	out[13] = NSMinX(in) - NSMinX(f);
	out[14] = NSMinY(in) - NSMinY(f);
	out[15] = NSMaxX(f) - NSMaxX(in);
	out[16] = NSMaxY(f) - NSMaxY(in);
}

static const char *windows(void) {
	// On macOS 26 a window that was closed is on the list until the app's
	// next event, and a test has nobody to make one (#11603).
	[NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0
		timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:NO];
	NSMutableArray *all = [NSMutableArray array];
	for (NSWindow *w in NSApp.windows) {
		// macOS puts windows of its own in a program that is typed in
		// (TextInputUI's TUINSWindow), a moment after its field has the keys
		const char *from = class_getImageName(w.class);
		if (from && !strncmp(from, "/System/", 8) && strcmp(from, class_getImageName(NSWindow.class))) continue;
		[all addObject:[NSString stringWithFormat:@"%@ %.0fx%.0f", NSStringFromClass(w.class), w.frame.size.width, w.frame.size.height]];
	}
	return [all componentsJoinedByString:@", "].UTF8String;
}

static BOOL moreContrast;
static BOOL increaseContrast(id self, SEL _cmd) { return moreContrast; }

static void flipIncreaseContrast(void) {
	static BOOL answered;
	if (!answered) {
		moreContrast = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast;
		method_setImplementation(class_getInstanceMethod([NSWorkspace class], @selector(accessibilityDisplayShouldIncreaseContrast)),
			(IMP)increaseContrast);
		answered = YES;
	}
	moreContrast = !moreContrast;
	[NSWorkspace.sharedWorkspace.notificationCenter postNotificationName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
		object:NSWorkspace.sharedWorkspace];
}

static int drags;
static void countDrag(id self, SEL _cmd, NSEvent *e) { drags++; }

static NSEvent *press(NSWindow *w, NSEventType t, NSPoint at) {
	return [NSEvent mouseEventWithType:t location:at modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime
		windowNumber:w.windowNumber context:nil eventNumber:0 clickCount:1 pressure:t == NSEventTypeLeftMouseDown];
}

static int firstPress(void *p, double x, double y) {
	NSWindow *w = (NSWindow *)p;
	if (w.isKeyWindow) return -1;
	NSPoint at = NSMakePoint(x, NSHeight(w.frame) - y);
	Method m = class_getInstanceMethod([w class], @selector(performWindowDragWithEvent:));
	IMP drag = method_setImplementation(m, (IMP)countDrag);
	drags = 0;
	// The release is queued first: a loop the press begins (a resize) takes
	// it and ends.
	[NSApp postEvent:press(w, NSEventTypeLeftMouseUp, at) atStart:NO];
	[NSApp sendEvent:press(w, NSEventTypeLeftMouseDown, at)];
	NSEvent *up = [NSApp nextEventMatchingMask:NSEventMaskLeftMouseUp untilDate:[NSDate distantPast] inMode:NSDefaultRunLoopMode dequeue:YES];
	if (up != nil) [NSApp sendEvent:up];
	method_setImplementation(m, drag);
	return drags;
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

// Shape is how a window's frame looks, in points.
type Shape struct {
	Radius   float64       // of its corners; -1 when AppKit doesn't say
	Lights   [3][2]float64 // each traffic light's middle: x from the window's left, y from its top
	Titlebar float64       // the title bar's height
	Toolbar  bool          // whether it has a toolbar
	Opaque   bool          // whether it is opaque, so the window server frames it by its corners
	Menu     []string      // the title bar's right-click menu (TitlebarMenu)
}

// Of measures the NSWindow w. Call it on the main thread.
func Of(w unsafe.Pointer) Shape {
	var out [7]C.double
	C.lights(w, &out[0])
	s := Shape{Radius: float64(C.cornerRadius(w)), Titlebar: float64(out[6]), Toolbar: C.hasToolbar(w) != 0,
		Opaque: C.isOpaque(w) != 0, Menu: TitlebarMenu(w)}
	for i := range 3 {
		s.Lights[i] = [2]float64{float64(out[2*i]), float64(out[2*i+1])}
	}
	return s
}

// TitlebarMenu is the menu a right-click on w's title bar, by its traffic
// lights, gets from the window itself (where a right-click the page
// doesn't take ends): its items' titles, "-" for a separator; none when
// there is no menu. Call it on the main thread.
func TitlebarMenu(w unsafe.Pointer) []string {
	p := C.titlebarMenu(w)
	defer C.free(unsafe.Pointer(p))
	if s := C.GoString(p); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

// Ground is what a window has behind its page.
type Ground struct {
	Glass   bool       // a sheet of macOS's glass
	Radius  float64    // of the glass's corners
	Cut     float64    // the radius the window's content is cut to, 0 for none
	Dark    bool       // the window is dark, whatever the Mac is
	Drawn   bool       // the page draws a ground of its own, over all that
	Content [2]float64 // the window's content, wide and high
	Page    [2]float64
	Sheet   [2]float64 // the glass
	Shadow  bool       // macOS casts the window's shadow
	Shade   bool       // a window of its own under it has the shadow
	Through bool       // the pointer goes through that one, which is clear
	Spread  [4]float64 // how far it is out on the left, below, right and above
}

// Behind measures what the NSWindow w, one of Wails', has behind its page.
// Call it on the main thread.
func Behind(w unsafe.Pointer) Ground {
	var out [17]C.double
	C.behind(w, &out[0])
	at := func(i int) [2]float64 { return [2]float64{float64(out[i]), float64(out[i+1])} }
	return Ground{Glass: out[0] >= 0, Radius: float64(out[0]), Cut: float64(out[1]), Dark: out[2] != 0, Drawn: out[3] != 0,
		Content: at(4), Page: at(6), Sheet: at(8),
		Shadow: out[10] != 0, Shade: out[11] != 0, Through: out[12] != 0,
		Spread: [4]float64{float64(out[13]), float64(out[14]), float64(out[15]), float64(out[16])}}
}

// Windows names the windows the app has made, shown or not, "" for none. Call
// it on the main thread.
func Windows() string { return C.GoString(C.windows()) }

// BeginSheet shows a sheet height points tall on w. Call it on the main
// thread, and EndSheet once done.
func BeginSheet(w unsafe.Pointer, height float64) unsafe.Pointer {
	return C.beginSheet(w, C.double(height))
}

// SheetTop is how far below w's top its sheet begins.
func SheetTop(w, sheet unsafe.Pointer) float64 { return float64(C.sheetTop(w, sheet)) }

// EndSheet takes the sheet off w.
func EndSheet(w, sheet unsafe.Pointer) { C.endSheet(w, sheet) }

// FirstPress presses w once, and lets go, x points from its left and y from
// its top, as a press comes while another app is in front: w isn't the key
// window. The press is sent within this process, as AppKit sends the window
// server's, and tells how many window drags it began (counted, not begun),
// or -1 if w is the key window. Call it on the main thread.
func FirstPress(w unsafe.Pointer, x, y float64) int {
	return int(C.firstPress(w, C.double(x), C.double(y)))
}

// FlipIncreaseContrast turns Increase contrast, for this process alone, to
// the opposite of what System Settings has, and back on the next call:
// AppKit is told the display options changed, and finds the setting
// changed, so every window that follows the system takes a new
// appearance. Call it on the main thread.
func FlipIncreaseContrast() { C.flipIncreaseContrast() }
