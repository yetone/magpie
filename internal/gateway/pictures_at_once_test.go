package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// flatPictures are n pictures of side×side in four bytes a pixel, all
// clear, a PNG of a few hundred KB each, each another by the bytes after
// its end.
func flatPictures(t *testing.T, n, side int) []string {
	t.Helper()
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, image.NewNRGBA(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	all := make([]string, n)
	for i := range all {
		all[i] = base64.StdEncoding.EncodeToString(fmt.Appendf(bytes.Clone(b.Bytes()), "%04d", i))
	}
	return all
}

// mostHeld is the most the heap held over what it did before while f ran.
func mostHeld(f func()) uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	before, most := m.HeapAlloc, uint64(0)
	done, seen := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(seen)
		for {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			most = max(most, m.HeapAlloc)
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	f()
	close(done)
	<-seen
	return most - min(before, most)
}

// onceSide is the side of the pictures that come at once: 196 MB decoded
// each. The race detector takes minutes over those (CI's race job ended at
// its 8 on them), and what they hold is told by the run without it: there
// they are only larger than any that is let through as it is.
func onceSide() int {
	if raceOn {
		return 2200
	}
	return 7168
}

// The pictures of requests that come at once are decoded within one bound,
// not one a request: 16 requests with a picture of 7168×7168 each, 196 MB
// decoded, held 8.5 GB between them on their way to a ChatGPT account.
func TestPicturesOfRequestsAtOnceAreHeldInBounds(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	codexSignedIn(t)
	namesUpstream(t)
	freshFitted(t, 64<<20)
	const n = 16
	all := flatPictures(t, n, onceSide())
	h := New().Handler()
	var codes [n]int
	held := mostHeld(func() {
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-5.5","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`+all[i]+`"}]}]}`)))
				codes[i] = w.Code
			})
		}
		wg.Wait()
	})
	t.Logf("%d requests of %d KB: %d MB held at once", n, len(all[0])>>10, held>>20)
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("request %d: %d", i, c)
		}
	}
	if held > 1200<<20 {
		t.Errorf("%d MB held at once", held>>20)
	}
}

// Whatever a picture is decoded for, as many at once hold no more.
func TestEveryPictureDecodedIsHeldInBounds(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	const n = 12
	all := flatPictures(t, n, onceSide())
	raw := func(b64 string) []byte {
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			t.Error(err)
		}
		return b
	}
	for name, decode := range map[string]func(b64 string) bool{
		"made smaller": func(b64 string) bool { return shrinkRefit(b64, imageLimits{side: 2000}).data != nil },
		"for Claude":   func(b64 string) bool { return claudeImageRefit(b64).data != nil },
		"classified":   func(b64 string) bool { return classifyThumbOf(b64).data != nil },
		"for Gemini": func(b64 string) bool {
			room := geminiFitMost
			return geminiInline("image/bmp", b64, &room).name == "image/png"
		},
		"for Cloudflare": func(b64 string) bool {
			pic, err := cloudflareRef(picture{Data: raw(b64)})
			return err == nil && len(pic.Data) > 0
		},
	} {
		t.Run(name, func(t *testing.T) {
			held := mostHeld(func() {
				var wg sync.WaitGroup
				for _, b64 := range all {
					wg.Go(func() {
						if !decode(b64) {
							t.Error("a picture wasn't made")
						}
					})
				}
				wg.Wait()
			})
			t.Logf("%d MB held at once", held>>20)
			if held > 1200<<20 {
				t.Errorf("%d pictures of %d KB: %d MB held at once", n, len(all[0])>>10, held>>20)
			}
		})
	}
}

// A request whose client is gone has no more of its images made, and none
// is remembered as one that goes as it came.
func TestAGoneRequestsPicturesAreNotMade(t *testing.T) {
	made := freshFitted(t, 64<<20)
	var parts []map[string]any
	for _, b64 := range flatPictures(t, 6, 3000) {
		parts = append(parts, map[string]any{"type": "input_image", "image_url": "data:image/png;base64," + b64})
	}
	body := responsesWith(parts...)
	gone, leave := context.WithCancel(t.Context())
	leave()
	if out := codexImagesFit(gone, codexAccount(), provider.Responses, body); !bytes.Equal(out, body) {
		t.Error("the request was changed")
	}
	if n := made(); n != 0 {
		t.Errorf("%d images made for a request that is gone", n)
	}
	if out := codexImagesFit(t.Context(), codexAccount(), provider.Responses, body); bytes.Equal(out, body) || made() != 6 {
		t.Errorf("asked again, %d images made", made())
	}
}

// wholeResize is triangleResize as it was: all of src copied first, then
// all of it scaled across, then down.
func wholeResize(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Rect, src, b.Min, draw.Src)
	sw, sh := b.Dx(), b.Dy()
	mid := make([]float32, w*sh*4)
	for x, k := range triangleWeights(sw, w) {
		for y := range sh {
			row := rgba.Pix[y*rgba.Stride:]
			for ch := range 4 {
				var sum float32
				for i, wt := range k.w {
					sum += wt * float32(row[(k.from+i)*4+ch])
				}
				mid[(y*w+x)*4+ch] = sum
			}
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y, k := range triangleWeights(sh, h) {
		for x := range w {
			var c [4]float32
			for i, wt := range k.w {
				for ch := range c {
					c[ch] += wt * mid[((k.from+i)*w+x)*4+ch]
				}
			}
			o := y*dst.Stride + x*4
			for ch := range c {
				dst.Pix[o+ch] = uint8(min(max(math.Round(float64(c[ch])), 0), 255))
			}
			for ch := range 3 {
				dst.Pix[o+ch] = min(dst.Pix[o+ch], dst.Pix[o+3])
			}
		}
	}
	return dst
}

// Scaled a few rows at a time, an image comes out as it did scaled whole,
// whatever keeps its pixels.
func TestResizeByRowsIsTheSame(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	const w, h = 61, 47
	at := image.Rect(5, 3, 5+w, 3+h) // not from its corner
	fill := func(p []byte) {
		for i := range p {
			p[i] = byte(r.Uint32())
		}
	}
	ycc := func(s image.YCbCrSubsampleRatio) image.Image {
		m := image.NewYCbCr(at, s)
		fill(m.Y)
		fill(m.Cb)
		fill(m.Cr)
		return m
	}
	rgba, nrgba, gray, deep := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewNRGBA(at), image.NewGray(at), image.NewNRGBA64(at)
	pal := image.NewPaletted(at, color.Palette{color.Black, color.White, color.NRGBA{200, 30, 90, 120}, color.Transparent})
	fill(nrgba.Pix)
	fill(gray.Pix)
	fill(deep.Pix)
	draw.Draw(rgba, rgba.Rect, nrgba, at.Min, draw.Src)
	for i := range pal.Pix {
		pal.Pix[i] = byte(r.IntN(4))
	}
	for name, m := range map[string]image.Image{
		"RGBA": rgba, "a part of one": rgba.SubImage(image.Rect(7, 5, 50, 40)), "NRGBA": nrgba, "grey": gray, "16 bits": deep, "palette": pal,
		"4:4:4": ycc(image.YCbCrSubsampleRatio444), "4:2:2": ycc(image.YCbCrSubsampleRatio422), "4:2:0": ycc(image.YCbCrSubsampleRatio420),
	} {
		for _, to := range [][2]int{{30, 23}, {7, 5}, {1, 1}, {61, 9}, {13, 47}, {90, 80}, {200, 3}} {
			got, want := triangleResize(m, to[0], to[1]), wholeResize(m, to[0], to[1])
			if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("%s to %v came out otherwise", name, to)
			}
		}
	}
}
