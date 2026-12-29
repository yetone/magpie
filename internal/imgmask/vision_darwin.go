//go:build darwin && cgo

package imgmask

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework CoreGraphics -framework Vision
#include <stdlib.h>
#include <stdint.h>
char *magpieVisionRead(const uint8_t *pix, int w, int h, int stride, char **err);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"image"
	"unsafe"
)

// platform is macOS's own reader, Vision's text recognition (macOS 10.15
// and later), in this process.
func platform() Engine { return vision{} }

type vision struct{}

func (vision) Name() string { return "Vision" }

func (vision) Read(img *image.RGBA) ([]Line, error) {
	b := img.Rect
	if b.Empty() {
		return nil, nil
	}
	var cerr *C.char
	raw := C.magpieVisionRead((*C.uint8_t)(unsafe.Pointer(&img.Pix[0])), C.int(b.Dx()), C.int(b.Dy()), C.int(img.Stride), &cerr)
	if raw == nil {
		msg := "Vision failed"
		if cerr != nil {
			msg = C.GoString(cerr)
			C.free(unsafe.Pointer(cerr))
		}
		return nil, errors.New(msg)
	}
	defer C.free(unsafe.Pointer(raw))
	var got [][]visionWord
	if err := json.Unmarshal([]byte(C.GoString(raw)), &got); err != nil {
		return nil, err
	}
	return visionLines(got), nil
}
