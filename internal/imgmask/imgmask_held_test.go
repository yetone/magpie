package imgmask

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// flatPNGs are n PNGs of side×side pixels, one colour, one bit a pixel: a
// few KB each, 16 MB or more decoded. Each is another image by a byte after
// its end, which no reader looks at.
func flatPNGs(t testing.TB, n, side int) []string {
	t.Helper()
	var b bytes.Buffer
	m := image.NewPaletted(image.Rect(0, 0, side, side), color.Palette{color.White, color.Black})
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	all := make([]string, n)
	for i := range all {
		all[i] = base64.StdEncoding.EncodeToString(fmt.Appendf(bytes.Clone(b.Bytes()), "%04d", i))
	}
	return all
}

// slowEye reads the same line in every image, takes a moment over it, and
// keeps the most memory in use it saw.
type slowEye struct {
	lines []Line
	most  atomic.Uint64
}

func (*slowEye) Name() string { return "slow" }
func (e *slowEye) Read(*image.RGBA) ([]Line, error) {
	time.Sleep(20 * time.Millisecond)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	for was := e.most.Load(); m.HeapAlloc > was && !e.most.CompareAndSwap(was, m.HeapAlloc); was = e.most.Load() {
	}
	return e.lines, nil
}

// Images asked for together are decoded as there is room for them: 100
// PNGs of 4096×4096, 2,856 bytes each, were all decoded at once and held until
// their turn to be read came, 1.6 GB for a request of 290 KB.
func TestImagesReadTogetherAreHeldInBounds(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []Line
	}{
		{"nothing in them", []Line{words(10, "hello")}},
		{"an email in each", []Line{words(10, "mail", fakeMail)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			all := flatPNGs(t, 100, 4096)
			if len(all[0]) > 16<<10 {
				t.Fatalf("each is %d bytes: the case is small files", len(all[0]))
			}
			e := &slowEye{lines: c.lines}
			t.Cleanup(SetEngine(e))
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)
			var wg sync.WaitGroup
			for _, data := range all {
				wg.Go(func() {
					if r := Mask("image/png", data, both); r.Unread != nil {
						t.Error(r.Unread)
					}
				})
			}
			wg.Wait()
			if held := (int64(e.most.Load()) - int64(before.HeapAlloc)) >> 20; held > 700 {
				t.Errorf("%d MB held at once for %d images of %d bytes", held, len(all), len(all[0]))
			} else {
				t.Logf("%d MB held at once", held)
			}
		})
	}
}

// brokenEye fails to read, or ends in a panic.
type brokenEye struct{ panics bool }

func (brokenEye) Name() string { return "broken" }
func (e brokenEye) Read(*image.RGBA) ([]Line, error) {
	if e.panics {
		panic("the reader broke")
	}
	return nil, errors.New("the reader failed")
}

// An image gives back the room it was decoded in however its reading ends:
// cut short, failed, or in a panic. 12 of each, twice what fits at once,
// and the next image is still read.
func TestFailedImagesGiveTheirRoomBack(t *testing.T) {
	all := flatPNGs(t, 12, 4096)
	mask := func(data string) (r Result) {
		defer func() {
			if v := recover(); v != nil {
				r.Unread = fmt.Errorf("%v", v)
			}
		}()
		return Mask("image/png", data, both)
	}
	for _, c := range []struct {
		name string
		eye  Engine
		cut  int
	}{
		{"cut short", &fake{}, 1200},
		{"failed", brokenEye{}, 0},
		{"panicked", brokenEye{panics: true}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			undo := SetEngine(c.eye)
			for _, data := range all {
				if r := mask(data[:len(data)-c.cut]); r.Unread == nil {
					t.Fatal("it was read")
				}
			}
			undo()
			t.Cleanup(SetEngine(&fake{lines: []Line{words(10, "mail", fakeMail)}}))
			read := make(chan Result, 1)
			go func() { read <- Mask("image/png", all[0], both) }()
			select {
			case r := <-read:
				if r.Unread != nil || len(r.Hits) != 1 {
					t.Errorf("the next image: %v, %d found", r.Unread, len(r.Hits))
				}
			case <-time.After(30 * time.Second):
				t.Fatal("the next image still waits for room")
			}
		})
	}
}
