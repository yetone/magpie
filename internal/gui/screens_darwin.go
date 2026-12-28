//go:build !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// mpWorkAreas writes the screens' visible frames, four numbers each, the
// first screen's first, and the first one's height to high; it returns how
// many there are, max at most. On the main thread.
static int mpWorkAreas(double *out, int max, double *high) {
	int n = 0;
	@autoreleasepool {
		for (NSScreen *s in [NSScreen screens]) {
			if (n == 0) *high = [s frame].size.height;
			if (n == max) break;
			NSRect r = [s visibleFrame];
			double *o = out + 4 * n++;
			o[0] = r.origin.x; o[1] = r.origin.y;
			o[2] = r.size.width; o[3] = r.size.height;
		}
	}
	return n;
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// mainAreas is the work areas of the screens there now, as openAt takes
// them: read from the Mac itself, in the points of the window's Position.
// The Screen manager has none until the app has finished launching, after
// the window is first placed, so at every start it opened in the middle of
// the first screen (#2785); and it lays screens of different scales out in
// coordinates of its own.
func mainAreas(*application.App) []area {
	var (
		out  [16][4]C.double
		high C.double
		n    C.int
	)
	application.InvokeSync(func() { n = C.mpWorkAreas(&out[0][0], C.int(len(out)), &high) })
	var areas []area
	for _, r := range out[:n] {
		if a := flipped(float64(high), float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3])); a.w > 0 && a.h > 0 {
			areas = append(areas, a)
		}
	}
	return areas
}
