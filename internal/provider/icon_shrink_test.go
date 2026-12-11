package provider

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// logoOf is a w×h logo as a site serves one: a round mark on a clear
// ground, shaded and grainy as a rendered picture is, so it weighs what a
// real one does.
func logoOf(w, h int) *image.NRGBA {
	rng := rand.New(rand.NewPCG(uint64(w), uint64(h)))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := min(w, h) * 9 / 20
	for y := range h {
		for x := range w {
			dx, dy := x-w/2, y-h/2
			if dx*dx+dy*dy > r*r {
				continue // clear
			}
			g := func(v int) uint8 { return uint8(min(255, max(0, v+rng.IntN(7)-3))) }
			m.SetNRGBA(x, y, color.NRGBA{g(40 + 150*x/w), g(90 + 120*y/h), g(200), 255})
		}
	}
	return m
}

func encodePNG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// smallIconOK checks that b is a PNG no longer than 256px on a side, under
// the size a fetched icon is kept at, still clear outside its mark and
// solid in it.
func smallIconOK(t *testing.T, b []byte) image.Image {
	t.Helper()
	if len(b) > iconShrinkOver {
		t.Fatalf("kept %d bytes, want at most %d", len(b), iconShrinkOver)
	}
	m, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	r := m.Bounds()
	if side := max(r.Dx(), r.Dy()); side > 256 || side < 128 {
		t.Fatalf("kept at %dx%d, want 128 to 256px", r.Dx(), r.Dy())
	}
	if _, _, _, a := m.At(r.Min.X, r.Min.Y).RGBA(); a != 0 {
		t.Errorf("the clear corner has alpha %d: transparency lost", a)
	}
	if _, _, _, a := m.At(r.Dx()/2, r.Dy()/2).RGBA(); a != 0xffff {
		t.Errorf("the mark's middle has alpha %d, want solid", a)
	}
	t.Logf("kept %d bytes at %dx%d", len(b), r.Dx(), r.Dy())
	return m
}

// gaubeebangeel on X: a fetched icon over ~20KB is written again small,
// since the window never draws one large.
func TestShrinkIconBigPNG(t *testing.T) {
	big := encodePNG(t, logoOf(512, 512))
	if len(big) <= iconShrinkOver || len(big) > MaxIcon {
		t.Fatalf("the fixture is %d bytes: want a heavy one under MaxIcon", len(big))
	}
	smallIconOK(t, shrinkIcon(big))
}

func TestShrinkIconLeavesWhatItShould(t *testing.T) {
	small := encodePNG(t, logoOf(64, 64))
	if len(small) > iconShrinkOver {
		t.Fatalf("the small fixture is %d bytes", len(small))
	}
	// a big SVG: magpie has nothing that draws one
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><!--` + strings.Repeat("x", 40<<10) + `--><rect width="10" height="10"/></svg>`)
	// an animated GIF would stop moving
	var anim bytes.Buffer
	g := &gif.GIF{}
	for i := range 2 {
		f := image.NewPaletted(image.Rect(0, 0, 200, 200), color.Palette{color.Transparent, color.Black, color.White})
		rng := rand.New(rand.NewPCG(uint64(i), 9))
		for p := range f.Pix {
			f.Pix[p] = uint8(rng.IntN(3))
		}
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 10)
	}
	if err := gif.EncodeAll(&anim, g); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"small PNG":     small,
		"SVG":           svg,
		"animated GIF":  anim.Bytes(),
		"not a picture": append([]byte("<html><body>"), bytes.Repeat([]byte("x"), 40<<10)...),
		"over MaxIcon":  append(encodePNG(t, logoOf(8, 8)), make([]byte, MaxIcon)...),
	} {
		if out := shrinkIcon(b); !bytes.Equal(out, b) {
			t.Errorf("%s: written again (%d bytes to %d), want it as it is", name, len(b), len(out))
		}
	}
}

// icoOf is an ICO holding each picture as a 32-bit bitmap frame.
func icoOf(frames ...*image.NRGBA) []byte {
	var dir, data bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&dir, le, [3]uint16{0, 1, uint16(len(frames))})
	off := 6 + 16*len(frames)
	for _, m := range frames {
		w, h := m.Bounds().Dx(), m.Bounds().Dy()
		var f bytes.Buffer
		binary.Write(&f, le, struct {
			Size          uint32
			W, H          int32
			Planes, Bits  uint16
			Comp, ImgSize uint32
			XPM, YPM      int32
			Used, Imp     uint32
		}{40, int32(w), int32(2 * h), 1, 32, 0, 0, 0, 0, 0, 0})
		for y := h - 1; y >= 0; y-- {
			for x := range w {
				c := m.NRGBAAt(x, y)
				f.Write([]byte{c.B, c.G, c.R, c.A})
			}
		}
		f.Write(make([]byte, (w+31)/32*4*h)) // the mask: 32-bit frames carry alpha
		dir.Write([]byte{uint8(w), uint8(h), 0, 0})
		binary.Write(&dir, le, [2]uint16{1, 32})
		binary.Write(&dir, le, [2]uint32{uint32(f.Len()), uint32(off + data.Len())})
		data.Write(f.Bytes())
	}
	return append(dir.Bytes(), data.Bytes()...)
}

// /favicon.ico often holds 16 to 256px frames: the largest is drawn from,
// and its clear corners stay clear.
func TestShrinkIconICO(t *testing.T) {
	ico := icoOf(logoOf(16, 16), logoOf(255, 255), logoOf(48, 48))
	if len(ico) <= iconShrinkOver {
		t.Fatalf("the ICO is %d bytes", len(ico))
	}
	out := shrinkIcon(ico)
	m := smallIconOK(t, out)
	if r := m.Bounds(); r.Dx() < 128 {
		t.Errorf("drawn from a %dpx frame, want the 255px one", r.Dx())
	}
}

// an old 8-bit frame: its colours from the palette, its clear pixels from
// the mask
func TestICOBitmapPaletteAndMask(t *testing.T) {
	const w, h = 4, 2
	le := binary.LittleEndian
	var f bytes.Buffer
	binary.Write(&f, le, struct {
		Size          uint32
		W, H          int32
		Planes, Bits  uint16
		Comp, ImgSize uint32
		XPM, YPM      int32
		Used, Imp     uint32
	}{40, w, 2 * h, 1, 8, 0, 0, 0, 0, 2, 0})
	f.Write([]byte{0, 0, 255, 0, 255, 0, 0, 0}) // red, blue (BGRx)
	f.Write([]byte{1, 1, 1, 1})                 // bottom row: blue
	f.Write([]byte{0, 0, 0, 0})                 // top row: red
	f.Write([]byte{0x00, 0, 0, 0})              // bottom row's mask: none hidden
	f.Write([]byte{0x80, 0, 0, 0})              // top row's: the first hidden
	m := icoBitmap(f.Bytes())
	if m == nil {
		t.Fatal("not read")
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA) }
	if c := at(0, 0); c.A != 0 {
		t.Errorf("masked pixel %v, want clear", c)
	}
	if c := at(1, 0); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("top row %v, want red", c)
	}
	if c := at(0, 1); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Errorf("bottom row %v, want blue", c)
	}
}

// The site's icon is kept small, and a picture the user picks keeps the
// bytes they gave.
func TestFetchedIconKeptSmall(t *testing.T) {
	iconHome(t)
	big := encodePNG(t, logoOf(512, 512))
	mux := http.NewServeMux()
	mux.HandleFunc("/icon.png", func(rw http.ResponseWriter, r *http.Request) { rw.Write(big) })
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(`<html><head><link rel="icon" href="/icon.png"></head></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pass := func(s string) (string, error) { return s, nil }
	read := func(icon string) []byte {
		t.Helper()
		b, err := os.ReadFile(IconFile(strings.TrimPrefix(icon, iconPrefix)))
		if err != nil {
			t.Fatalf("%q isn't stored: %v", icon, err)
		}
		return b
	}
	// the picture's address, and the site's page naming it
	for _, raw := range []string{srv.URL + "/icon.png", srv.URL + "/"} {
		icon, failed, err := iconFromURL(context.Background(), srv.Client(), raw, "Relay", pass)
		if err != nil || failed != "" {
			t.Fatalf("%s: %q %v", raw, failed, err)
		}
		smallIconOK(t, read(icon))
	}
	icon, err := StoreIcon(big)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(icon), big) {
		t.Error("the user's own picture was written again")
	}
}

// A GIF's frames can each be as big as its screen, and a frame of one
// colour packs to a few KB: a 1MB file can hold dozens of 64M-pixel
// frames. An animated GIF is left as it is, so its frames are counted
// from its blocks, never all decoded at once.
func TestShrinkIconAnimatedGIFNotDecoded(t *testing.T) {
	const side = 2048 // 4M pixels a frame
	var one bytes.Buffer
	pal := color.Palette{color.Black, color.White}
	if err := gif.Encode(&one, image.NewPaletted(image.Rect(0, 0, side, side), pal), nil); err != nil {
		t.Fatal(err)
	}
	b := one.Bytes()
	head := 13 + 3<<(b[10]&7+1)
	frame := b[head : len(b)-1] // the picture, between the colours and the trailer
	if frame[0] != 0x2c {
		t.Fatalf("the frame starts with %#x, want an image descriptor", frame[0])
	}
	const frames = 60
	bomb := slices.Clone(b[:head])
	for range frames {
		bomb = append(bomb, frame...)
	}
	bomb = append(bomb, 0x3b)
	if len(bomb) <= iconShrinkOver || len(bomb) > MaxIcon {
		t.Fatalf("the fixture is %d bytes: want one over iconShrinkOver under MaxIcon", len(bomb))
	}
	if g, err := gif.DecodeConfig(bytes.NewReader(bomb)); err != nil || g.Width != side {
		t.Fatalf("the fixture doesn't read as a %dpx GIF: %v", side, err)
	}
	if n := gifFrames(bomb); n != 2 {
		t.Errorf("gifFrames = %d, want 2 (it stops at the second)", n)
	}
	if n := gifFrames(b); n != 1 {
		t.Errorf("gifFrames of one frame = %d, want 1", n)
	}
	if n := gifFrames(b[:len(b)-1]); n != 1 {
		t.Errorf("gifFrames with no trailer = %d, want 1", n)
	}
	if n := gifFrames(b[:len(b)-5]); n != -1 {
		t.Errorf("gifFrames of a cut file = %d, want -1", n)
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	out := shrinkIcon(bomb)
	runtime.ReadMemStats(&after)
	if !bytes.Equal(out, bomb) {
		t.Errorf("an animated GIF was written again (%d bytes)", len(out))
	}
	// all its frames decoded would be frames × 4MB
	if got := after.TotalAlloc - before.TotalAlloc; got > 3*side*side {
		t.Errorf("shrinkIcon of a %d-byte animated GIF allocated %d MB", len(bomb), got>>20)
	}
}
