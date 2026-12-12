package imgmask

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"runtime"
	"strings"
	"testing"
)

func encodeGIF(t *testing.T, g *gif.GIF) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// An animated GIF is refused before its frames are decoded: each frame
// is as large as the GIF, a few KB of LZW each, so decoding them all to
// count them held gigabytes for an image of a few MB (40 frames of 1000×1000
// here: 40 MB, where one frame is 1 MB).
func TestAnimatedGIFRefusedUndecoded(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 1000, 1000), color.Palette{color.White, color.Black})
	g := &gif.GIF{}
	for range 40 {
		g.Image, g.Delay = append(g.Image, frame), append(g.Delay, 10)
	}
	data := base64.StdEncoding.EncodeToString(encodeGIF(t, g))
	if len(data) > 1<<20 {
		t.Fatalf("the GIF is %d bytes: the case is a small file", len(data))
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := decode(data)
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "animated") {
		t.Fatalf("decode: %v", err)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("refusing it allocated %d MB: its frames were decoded", n>>20)
	}
}

// gifFrames reads a GIF's blocks as Go's encoder writes them: a global and
// a local palette, a graphic control extension and a loop count's
// application extension.
func TestGIFFrames(t *testing.T) {
	bw := color.Palette{color.White, color.Black}
	rb := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	one := func(p color.Palette) *image.Paletted { return image.NewPaletted(image.Rect(0, 0, 8, 8), p) }
	still := encodeGIF(t, &gif.GIF{Image: []*image.Paletted{one(bw)}, Delay: []int{10}, LoopCount: 2})
	two := encodeGIF(t, &gif.GIF{Image: []*image.Paletted{one(bw), one(rb)}, Delay: []int{10, 10}, LoopCount: 2})
	noLoop := encodeGIF(t, &gif.GIF{Image: []*image.Paletted{one(bw), one(rb)}, Delay: []int{10, 10}, LoopCount: -1})
	var plain bytes.Buffer
	if err := gif.Encode(&plain, one(bw), nil); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		b    []byte
		want int
	}{
		"one frame":                {still, 1},
		"gif.Encode":               {plain.Bytes(), 1},
		"two frames":               {two, 2},
		"two, no loop count":       {noLoop, 2},
		"one frame, no trailer":    {still[:len(still)-1], 1},
		"cut in its frame":         {still[:len(still)-6], 0},
		"cut in its header":        {still[:9], 0},
		"an unknown block":         {append(still[:len(still)-1:len(still)-1], 0x99), 0},
		"two frames, cut after it": {two[:len(two)-1], 2},
	} {
		if got := gifFrames(c.b); got != c.want {
			t.Errorf("%s: %d frames, want %d", name, got, c.want)
		}
	}
	if _, err := decode(base64.StdEncoding.EncodeToString(still)); err != nil {
		t.Errorf("a still GIF: %v", err)
	}
}
