//go:build darwin && cgo

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework CoreGraphics
#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>

static int mpReduceMotion(void) {
	return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion ? 1 : 0;
}

static int mpScreenAway(void) {
	if (CGDisplayIsAsleep(CGMainDisplayID())) return 1;
	CFDictionaryRef d = CGSessionCopyCurrentDictionary();
	if (d == NULL) return 0; // no window server to ask: not known to be away
	NSDictionary *s = (__bridge NSDictionary *)d;
	NSNumber *front = s[(__bridge NSString *)kCGSessionOnConsoleKey];
	int away = [s[@"CGSSessionScreenIsLocked"] boolValue] || (front != nil && !front.boolValue);
	CFRelease(d);
	return away;
}

static int mpScreensOn(void) {
	uint32_t n = 0;
	if (CGGetActiveDisplayList(0, NULL, &n) != kCGErrorSuccess) return 1;
	return (int)n;
}
*/
import "C"

// systemReduceMotion is the Mac's Accessibility › Display › Reduce motion,
// which the bird showing requests in flight follows (traybusy.go).
func systemReduceMotion() bool { return C.mpReduceMotion() != 0 }

// screenAway is whether nobody can see this session's menu bar: the screen
// is locked, the main display asleep, or another user's session in front.
func screenAway() bool { return C.mpScreenAway() != 0 }

// screensOn is the displays drawn on, a mirrored one not counted: AppKit
// draws the menu bar's item once more for each.
func screensOn() int { return int(C.mpScreensOn()) }
