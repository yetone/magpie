//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// mpRightSeen is the uptime at which a right mouse-down last went through
// the app's events, or -1 before the first.
static double mpRightSeen = -1;

static void mpWatchRight(void) {
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		dispatch_async(dispatch_get_main_queue(), ^{
			[NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskRightMouseDown handler:^NSEvent *(NSEvent *e) {
				mpRightSeen = [[NSProcessInfo processInfo] systemUptime];
				return e;
			}];
		});
	});
}

// mpSecondary: whether a tray action Wails took for a right click is one.
// Wails reads [NSApp currentEvent] for that, and on macOS 27 a left click
// on the item fires the action with no event of its own, so the current
// event is the last one the app had. When that was a right mouse-down,
// seconds or minutes old, the left click opened the menu. A right click is
// one whose mouse-down is under a second old (by its own time, or by when
// it went through the app), or a right button held now. Ages below 0 are
// unknown.
static int mpSecondary(int type, double eventAge, double seenAge, unsigned long pressed) {
	if (pressed & 2) return 1;
	if (type != NSEventTypeRightMouseDown) return 0;
	return (eventAge >= 0 && eventAge < 1) || (seenAge >= 0 && seenAge < 1);
}

// mpTraySecondary is mpSecondary of the current event, with what it read.
static int mpTraySecondary(int *type, double *eventAge, double *seenAge, unsigned long *pressed) {
	NSEvent *e = [NSApp currentEvent];
	double now = [[NSProcessInfo processInfo] systemUptime];
	*type = e ? (int)e.type : 0;
	*eventAge = e ? now - e.timestamp : -1;
	*seenAge = mpRightSeen < 0 ? -1 : now - mpRightSeen;
	*pressed = (unsigned long)[NSEvent pressedMouseButtons];
	return mpSecondary(*type, *eventAge, *seenAge, *pressed);
}
*/
import "C"

import "fmt"

// trayWatchRight notes each right mouse-down the app sees (traySecondary).
func trayWatchRight() { C.mpWatchRight() }

// traySecondary: whether the tray's right-click action is a right click
// (mpSecondary), on the main thread inside the action; with what it read,
// for the log.
func traySecondary() (bool, string) {
	var typ C.int
	var age, seen C.double
	var pressed C.ulong
	ok := C.mpTraySecondary(&typ, &age, &seen, &pressed) != 0
	return ok, fmt.Sprintf("event %d %.2fs old, a right mouse-down seen %.2fs ago, buttons %d", int(typ), float64(age), float64(seen), uint64(pressed))
}

// secondaryClick is mpSecondary for tests.
func secondaryClick(eventType int, eventAge, seenAge float64, pressed uint64) bool {
	return C.mpSecondary(C.int(eventType), C.double(eventAge), C.double(seenAge), C.ulong(pressed)) != 0
}
