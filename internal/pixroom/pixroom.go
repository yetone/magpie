// Package pixroom bounds what images decoded at once hold in memory. An
// image's header says how many pixels it has, and a PNG of one colour is a
// few KB however many that is, so a bound for one image, or for one
// request's, bounds nothing: 16 requests with a picture of 276 KB each held
// 8.5 GB while they were made smaller side by side.
package pixroom

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"sync"
)

// unit is the piece a Room is given out in.
const unit = 8 << 20

// A Room is the memory a kind of work's images share: each takes its part
// before it is decoded and gives it back once nothing holds its pixels.
type Room struct {
	pieces chan struct{}
	turn   chan struct{} // held by the one taking its pieces, so two never wait for each other's
}

// New is a room of n bytes.
func New(n int) *Room {
	return &Room{pieces: make(chan struct{}, max(n/unit, 1)), turn: make(chan struct{}, 1)}
}

// Take takes n bytes of the room, all of it for an image larger than that,
// waiting for them while ctx lives; free, called any number of times, gives
// them back. One that holds some never takes more: it could wait for itself.
func (r *Room) Take(ctx context.Context, n int) (free func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case r.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-r.turn }()
	had := 0
	free = sync.OnceFunc(func() {
		for range had {
			<-r.pieces
		}
	})
	for range min(max((n+unit-1)/unit, 1), cap(r.pieces)) {
		select {
		case r.pieces <- struct{}{}:
			had++
		case <-ctx.Done():
			free()
			return nil, ctx.Err()
		}
	}
	return free, nil
}

// PixelBytes is how many bytes a pixel of an image of header cfg takes as
// its decoder keeps it.
func PixelBytes(cfg image.Config) int {
	if _, indexed := cfg.ColorModel.(color.Palette); indexed {
		return 1
	}
	switch cfg.ColorModel {
	case color.GrayModel:
		return 1
	case color.Gray16Model:
		return 2
	case color.RGBA64Model, color.NRGBA64Model, color.CMYKModel: // a CMYK one is put together from as many bytes again
		return 8
	}
	return 4
}

// Holds is about what decoding the image file b, of header cfg and format,
// takes: its pixels, the file, and a progressive JPEG's coefficients, which
// its decoder keeps to the last scan, three of 4 bytes a pixel.
func Holds(cfg image.Config, format string, b []byte) int {
	each := PixelBytes(cfg)
	if format == "jpeg" && bytes.Contains(b, []byte{0xff, 0xc2}) {
		each += 12
	}
	return cfg.Width*cfg.Height*each + len(b)
}
