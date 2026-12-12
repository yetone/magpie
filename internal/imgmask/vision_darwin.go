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
	"math"
	"unsafe"
)

// platform is macOS's own reader, Vision's text recognition (macOS 10.15
// and later), in this process.
func platform() Engine { return vision{} }

type vision struct{}

func (vision) Name() string { return "Vision" }

// visionWord is a word as magpieVisionRead tells it: its text, a space
// before it, and its box in pixels from the top left.
type visionWord struct {
	T string  `json:"t"`
	S bool    `json:"s"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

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
	lines := make([]Line, 0, len(got))
	for _, l := range got {
		var line Line
		for _, w := range l {
			if w.T == "" {
				continue
			}
			line = append(line, Word{Text: w.T, Space: w.S, Box: image.Rect(int(math.Floor(w.X)), int(math.Floor(w.Y)), int(math.Ceil(w.X+w.W)), int(math.Ceil(w.Y+w.H)))})
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines, nil
}
