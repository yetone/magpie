package shrink

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"
	"testing"

	"golang.org/x/image/draw"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// window is a picture like a window's: flat panels, lines of text and a
// few colours, w×h.
func window(w, h int) *image.YCbCr {
	img := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
	for y := range h {
		for x := range w {
			l, cb, cr := 236, 128, 128
			switch {
			case x < w/5: // a sidebar
				l, cb, cr = 210-20*y/h, 134, 124
			case y%28 > 10 && y%28 < 20 && x/7%9 != 8 && (x/3+y/28*5)%4 != 0: // text
				l = 60 + (x+y)%40
			case x > w*3/4 && y > h/2: // a chart
				l, cb, cr = 120+60*x/w, 90+70*y/h, 170-60*x/w
			}
			i := img.YOffset(x, y)
			img.Y[i], img.Cb[i], img.Cr[i] = uint8(l), uint8(cb), uint8(cr)
		}
	}
	return img
}

// TestJPEGIsThePicture holds a picture made narrower here to the one the
// whole picture's pixels give, for each way a camera or a browser writes
// its colours: as near it as the quick scaling of those pixels is, which it
// stands in for.
func TestJPEGIsThePicture(t *testing.T) {
	const width = 256
	for _, c := range []struct{ w, h, hs, vs, every int }{
		{257, 190, 2, 2, 0},   // hardly narrower
		{300, 200, 1, 1, 0},   // colours whole
		{413, 301, 2, 1, 0},   // half as wide
		{509, 333, 2, 2, 0},   // half both ways
		{512, 512, 2, 2, 7},   // restart markers
		{640, 401, 1, 1, 1},   // one after every block
		{777, 95, 2, 1, 5},    // low
		{1000, 1403, 2, 2, 0}, // tall
		{1536, 960, 1, 1, 0},
		{2049, 700, 2, 2, 0}, // a sample a block isn't enough to scale from
		{3000, 40, 1, 1, 0},
	} {
		t.Run(fmt.Sprintf("%dx%d_%dx%d_%d", c.w, c.h, c.hs, c.vs, c.every), func(t *testing.T) {
			src := encode(window(c.w, c.h), c.hs, c.vs, c.every)
			whole, err := jpeg.Decode(bytes.NewReader(src))
			if err != nil {
				t.Fatalf("the test's own picture: %v", err)
			}
			b, ok := JPEG([]byte("before"), src, width, 90)
			if !ok {
				t.Fatal("not read")
			}
			b, found := bytes.CutPrefix(b, []byte("before"))
			if !found {
				t.Fatal("what was in dst is gone")
			}
			got, err := jpeg.Decode(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			size := image.Rect(0, 0, width, max(1, c.h*width/c.w))
			if got.Bounds() != size {
				t.Fatalf("%v, want %v", got.Bounds(), size)
			}
			want := image.NewRGBA(size)
			draw.CatmullRom.Scale(want, size, whole, whole.Bounds(), draw.Src, nil)
			quick := image.NewRGBA(size)
			draw.ApproxBiLinear.Scale(quick, size, whole, whole.Bounds(), draw.Src, nil)
			var again bytes.Buffer
			jpeg.Encode(&again, quick, &jpeg.Options{Quality: 90})
			read, _ := jpeg.Decode(&again)
			y, col := apart(got, want)
			oldY, oldCol := apart(read, want)
			t.Logf("off by %.1f in light and %.1f in colour, of 255; the quick scaling by %.1f and %.1f", y, col, oldY, oldCol)
			if y > oldY+2 || col > oldCol+2 {
				t.Error("further off than the quick scaling")
			}
		})
	}
}

// TestJPEGReadsEveryWave shows a picture made of one wave alone, for each of
// the 63 a block has: the later ones are written after runs of zeros longer
// than one code says.
func TestJPEGReadsEveryWave(t *testing.T) {
	const w, h, width = 72, 40, 71
	for wave := 1; wave < 64; wave++ {
		img := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
		for y := range h {
			for x := range w {
				along := math.Cos(float64((2*(x%8)+1)*(wave%8)) * math.Pi / 16)
				down := math.Cos(float64((2*(y%8)+1)*(wave/8)) * math.Pi / 16)
				i := img.YOffset(x, y)
				img.Y[i], img.Cb[i], img.Cr[i] = uint8(128+80*along*down), 128, 128
			}
		}
		b, ok := JPEG(nil, encode(img, 1, 1, 0), width, 95)
		if !ok {
			t.Fatalf("wave %d: not read", wave)
		}
		got, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		want := image.NewRGBA(image.Rect(0, 0, width, h*width/w))
		draw.CatmullRom.Scale(want, want.Rect, img, img.Rect, draw.Src, nil)
		if y, _ := apart(got, want); y > 6 {
			t.Errorf("wave %d across and %d down: off by %.1f of 255", wave%8, wave/8, y)
		}
	}
}

// apart is how far a is from b: the root of the mean square, in light and
// in colour.
func apart(a, b image.Image) (light, col float64) {
	r := a.Bounds()
	for y := range r.Dy() {
		for x := range r.Dx() {
			p := color.YCbCrModel.Convert(a.At(x, y)).(color.YCbCr)
			q := color.YCbCrModel.Convert(b.At(x, y)).(color.YCbCr)
			d := func(a, b uint8) float64 { return (float64(a) - float64(b)) * (float64(a) - float64(b)) }
			light += d(p.Y, q.Y)
			col += d(p.Cb, q.Cb) + d(p.Cr, q.Cr)
		}
	}
	n := float64(r.Dx() * r.Dy())
	return math.Sqrt(light / n), math.Sqrt(col / n / 2)
}

// TestJPEGLeavesTheRest: what isn't a baseline colour JPEG wider than asked
// for is left to image/jpeg, dst as it was.
func TestJPEGLeavesTheRest(t *testing.T) {
	src := encode(window(400, 300), 2, 2, 0)
	var gray, png bytes.Buffer
	jpeg.Encode(&gray, image.NewGray(image.Rect(0, 0, 400, 300)), nil)
	png.WriteString("\x89PNG\r\n\x1a\n and more")
	mark := func(from, to byte) []byte {
		i := bytes.Index(src, []byte{0xff, from})
		b := bytes.Clone(src)
		b[i+1] = to
		return b
	}
	// parts named R, G and B are those colours when no JFIF mark says otherwise
	named := bytes.Clone(src)
	for i, id := range []byte("RGB") {
		named[bytes.Index(src, []byte{0xff, 0xc0})+10+3*i] = id
		named[bytes.Index(src, []byte{0xff, 0xda})+5+2*i] = id
	}
	if _, ok := JPEG(nil, named, 200, 70); !ok {
		t.Error("a JFIF picture isn't read for the names of its parts")
	}
	rgb := bytes.Replace(named, []byte("JFIF"), []byte("none"), 1)
	if img, err := jpeg.Decode(bytes.NewReader(rgb)); err != nil {
		t.Error(err)
	} else if _, ok := img.(*image.RGBA); !ok {
		t.Errorf("image/jpeg reads it as %T", img)
	}
	for name, c := range map[string]struct {
		src   []byte
		width int
	}{
		"red, green, blue":   {rgb, 200},
		"as wide as asked":   {src, 400},
		"narrower":           {src, 1024},
		"no width":           {src, 0},
		"nothing":            {nil, 200},
		"PNG":                {png.Bytes(), 200},
		"gray":               {gray.Bytes(), 200},
		"progressive":        {mark(0xc0, 0xc2), 200},
		"extended":           {mark(0xc0, 0xc1), 200},
		"no quantization":    {mark(0xdb, 0xfe), 200},
		"no Huffman table":   {mark(0xc4, 0xfe), 200},
		"no end":             {src[:len(src)-2], 200},
		"half":               {src[:len(src)/2], 200},
		"colours 4 wide":     {encode(window(400, 300), 4, 1, 0), 200},
		"a restart too much": {bytes.Replace(encode(window(400, 300), 2, 2, 5), []byte{0xff, 0xd3}, []byte{0xff, 0xd4}, 1), 200},
	} {
		if b, ok := JPEG([]byte("kept"), c.src, c.width, 70); ok || string(b) != "kept" {
			t.Errorf("%s: read (%v), dst %d bytes", name, ok, len(b))
		}
	}
}

// TestJPEGOfBrokenPictures: a picture cut anywhere, or with bytes of it
// changed, is left alone or gives a picture; and none is read here that
// image/jpeg refuses.
func TestJPEGOfBrokenPictures(t *testing.T) {
	for _, src := range [][]byte{encode(window(83, 61), 2, 2, 0), encode(window(70, 40), 1, 1, 3), encode(window(90, 33), 2, 1, 0)} {
		if _, ok := JPEG(nil, src, 40, 70); !ok {
			t.Fatal("the whole one isn't read")
		}
		for n := range src {
			if b, ok := JPEG(nil, src[:n], 40, 70); ok || b != nil {
				t.Fatalf("read from its first %d of %d bytes", n, len(src))
			}
		}
		rnd := rand.New(rand.NewPCG(1, 2))
		read := 0
		for i := range 6000 {
			b := bytes.Clone(src)
			for range 1 + i%3 {
				b[rnd.IntN(len(b))] = byte(rnd.IntN(256))
			}
			out, ok := JPEG(nil, b, 40, 70)
			if !ok {
				if out != nil {
					t.Fatal("bytes of a picture that wasn't read")
				}
				continue
			}
			read++
			if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
				t.Fatalf("what came of it: %v", err)
			}
			if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
				t.Fatalf("image/jpeg refuses it: %v", err)
			}
		}
		if read == 0 {
			t.Error("none was read: the loop checks nothing")
		}
	}
}

// TestJPEGInTheMemoryOfTheLast: the next picture is read into what the last
// one used, where a decoded window is 8 MB and its pixels 5 more.
func TestJPEGInTheMemoryOfTheLast(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates too")
	}
	src := encode(window(1440, 900), 2, 2, 0)
	dst, ok := JPEG(nil, src, 1024, 70)
	if !ok {
		t.Fatal("not read")
	}
	const n = 10
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range n {
		JPEG(dst[:0], src, 1024, 70)
	}
	runtime.ReadMemStats(&after)
	// a collection on the way may drop what is kept, once
	if each := (after.TotalAlloc - before.TotalAlloc) / n; each > 400<<10 {
		t.Errorf("%d KB a picture", each>>10)
	}
}

// TestJPEGAtOnce: pictures made at the same time don't share what each is
// made in.
func TestJPEGAtOnce(t *testing.T) {
	var src, want [][]byte
	for i := range 6 {
		src = append(src, encode(window(200+37*i, 160+11*i), 1+min(i%3, 1), 1+i%3/2, i))
		b, ok := JPEG(nil, src[i], 128, 70)
		if !ok {
			t.Fatal("not read", i)
		}
		want = append(want, b)
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 30 {
				k := (g + i) % len(src)
				if b, ok := JPEG(nil, src[k], 128, 70); !ok || !bytes.Equal(b, want[k]) {
					t.Errorf("picture %d came out otherwise", k)
					return
				}
			}
		})
	}
	wg.Wait()
}
