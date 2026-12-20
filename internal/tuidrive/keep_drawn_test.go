package tuidrive

import (
	"bytes"
	"math/rand/v2"
	"runtime"
	"testing"
)

// oldKeep is keepDrawn as it was: a new array of the last 128KB each
// time 256KB is passed.
func oldKeep(screen, d []byte) []byte {
	screen = append(screen, d...)
	if len(screen) > 256<<10 {
		screen = append([]byte(nil), screen[len(screen)-128<<10:]...)
	}
	return screen
}

// What is kept of the drawn bytes is what was kept before, for pieces of
// every size, one far larger than the whole kept among them.
func TestKeepDrawnKeepsTheSame(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 4))
	var a, b []byte
	for i := range 3000 {
		n := r.IntN(9000)
		if i%500 == 7 {
			n = 700 << 10
		}
		d := make([]byte, n)
		for j := range d {
			d[j] = byte(r.Uint32())
		}
		a, b = keepDrawn(a, d), oldKeep(b, d)
		if !bytes.Equal(a, b) {
			t.Fatalf("%d: kept %d bytes, the old way %d", i, len(a), len(b))
		}
		if cap(a) > 2*screenMax && len(a) <= screenMax {
			t.Fatalf("%d: an array of %d is held for %d bytes", i, cap(a), len(a))
		}
	}
}

// An agent redrawing its screen makes no garbage of the drawn bytes: the
// array is reused once it has grown to screenMax.
func TestKeepDrawnReusesItsArray(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	frame := bytes.Repeat([]byte("│ a line of the screen ⠋ │\x1b[K\r\n"), 120)
	var s []byte
	for range 200 {
		s = keepDrawn(s, frame)
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 500 {
		s = keepDrawn(s, frame)
	}
	runtime.ReadMemStats(&after)
	// the old way made ~13MB of these 500 frames (~27KB a frame)
	if n := after.TotalAlloc - before.TotalAlloc; n > 64<<10 {
		t.Fatalf("500 frames drawn allocated %d bytes, want none", n)
	}
}

func BenchmarkKeepDrawn(b *testing.B) {
	frame := bytes.Repeat([]byte("│ a line of the screen ⠋ │\x1b[K\r\n"), 120)
	var s []byte
	b.ReportAllocs()
	b.SetBytes(int64(len(frame)))
	for b.Loop() {
		s = keepDrawn(s, frame)
	}
}

func BenchmarkKeepDrawnOld(b *testing.B) {
	frame := bytes.Repeat([]byte("│ a line of the screen ⠋ │\x1b[K\r\n"), 120)
	var s []byte
	b.ReportAllocs()
	b.SetBytes(int64(len(frame)))
	for b.Loop() {
		s = oldKeep(s, frame)
	}
}
