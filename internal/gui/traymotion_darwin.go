//go:build darwin && cgo

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static int mpReduceMotion(void) {
	return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion ? 1 : 0;
}
*/
import "C"

// systemReduceMotion is the Mac's Accessibility › Display › Reduce motion,
// which the bird showing requests in flight follows (traybusy.go).
func systemReduceMotion() bool { return C.mpReduceMotion() != 0 }
