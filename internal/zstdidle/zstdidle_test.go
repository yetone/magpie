package zstdidle

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func level3() *zstd.Encoder {
	z, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderCRC(false),
		zstd.WithWindowSize(2<<20), zstd.WithEncoderConcurrency(2), zstd.WithLowerEncoderMem(true))
	return z
}

func body(n int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, `{"role":"user","content":"line %d reads func main() { fmt.Println(%d) }"},`, i, i*7)
	}
	return b.Bytes()
}

// clock is a held time.Now and time.AfterFunc: a check runs when the
// test moves the clock past it.
type clock struct {
	mu  sync.Mutex
	at  time.Time
	due []timer
}

type timer struct {
	at time.Time
	f  func()
}

func held(idle time.Duration) (*Encoder, *clock) {
	c := &clock{at: time.Unix(1e9, 0)}
	e := New(idle, level3)
	e.now = func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
	e.after = func(d time.Duration, f func()) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.due = append(c.due, timer{c.at.Add(d), f})
	}
	return e, c
}

// move puts the clock d later and runs each check due by then.
func (c *clock) move(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var f func()
		for i, t := range c.due {
			if !t.at.After(c.at) {
				f = t.f
				c.due = append(c.due[:i], c.due[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
		if f == nil {
			return
		}
		f()
	}
}

// The encoder is let go a minute after the last EncodeAll, not before,
// and each EncodeAll in that minute holds it another minute. Made again,
// it writes what a held one writes.
func TestLetGoWhenIdle(t *testing.T) {
	e, c := held(time.Minute)
	if e.Held() {
		t.Fatal("held before its first use")
	}
	b := body(300 << 10)
	want := level3().EncodeAll(b, nil)
	if got := e.EncodeAll(b, nil); !bytes.Equal(got, want) {
		t.Fatal("not the bytes zstd writes")
	}
	c.move(59 * time.Second)
	e.EncodeAll(b, nil)
	c.move(59 * time.Second)
	if !e.Held() {
		t.Fatal("let go 59s after an EncodeAll")
	}
	c.move(time.Second)
	if e.Held() || e.drops != 1 {
		t.Fatalf("held a minute after the last EncodeAll (%d let go)", e.drops)
	}
	if got := e.EncodeAll(b, nil); !bytes.Equal(got, want) {
		t.Fatal("made again, it writes other bytes")
	}
	if !e.Held() {
		t.Fatal("not held while used again")
	}
	c.move(time.Minute)
	if e.Held() || e.drops != 2 {
		t.Fatalf("held a minute after its next use (%d let go)", e.drops)
	}
	if len(c.due) != 0 {
		t.Fatalf("%d checks still due with nothing held", len(c.due))
	}
}

// An EncodeAll that runs longer than the idle time keeps the encoder.
func TestHeldWhileEncoding(t *testing.T) {
	e, c := held(time.Minute)
	b := body(64 << 10)
	e.EncodeAll(b, nil)
	e.mu.Lock()
	e.busy++ // an EncodeAll still running
	e.mu.Unlock()
	c.move(10 * time.Minute)
	if !e.Held() {
		t.Fatal("let go while an EncodeAll runs")
	}
	e.done()
	c.move(59 * time.Second)
	if !e.Held() {
		t.Fatal("let go before a minute after the EncodeAll ended")
	}
	c.move(2 * time.Minute)
	if e.Held() {
		t.Fatal("held after the long EncodeAll and a minute idle")
	}
}

// Many EncodeAlls at once, around the clock's checks, each write zstd's
// bytes, and the encoder is let go once they end (run with -race).
func TestEncodeAllAtOnce(t *testing.T) {
	e, c := held(time.Minute)
	b := body(32 << 10)
	want := level3().EncodeAll(b, nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if got := e.EncodeAll(b, nil); !bytes.Equal(got, want) {
					t.Error("other bytes")
					return
				}
			}
		}()
	}
	for range 20 {
		c.move(time.Minute)
	}
	wg.Wait()
	c.move(time.Minute)
	if e.Held() {
		t.Fatal("held a minute after every EncodeAll ended")
	}
}

func heldMB(f func() any) float64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	keep := f()
	runtime.GC()
	runtime.ReadMemStats(&b)
	runtime.KeepAlive(keep)
	return float64(int64(b.HeapAlloc)-int64(a.HeapAlloc)) / 1e6
}

// BenchmarkFresh is an EncodeAll of a 200 KB turn by a held encoder and
// by one made for it, and what a held encoder keeps after two at once.
func BenchmarkFresh(b *testing.B) {
	in := body(200 << 10)
	b.Run("held", func(b *testing.B) {
		z := level3()
		z.EncodeAll(in, nil)
		b.ReportAllocs()
		for b.Loop() {
			z.EncodeAll(in, make([]byte, 0, len(in)/8+64))
		}
	})
	b.Run("made", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			level3().EncodeAll(in, make([]byte, 0, len(in)/8+64))
		}
	})
	b.Run("kept", func(b *testing.B) {
		var mb float64
		for range b.N {
			mb = heldMB(func() any {
				z := level3()
				var wg sync.WaitGroup
				for range 2 {
					wg.Add(1)
					go func() { defer wg.Done(); z.EncodeAll(in, nil) }()
				}
				wg.Wait()
				return z
			})
		}
		b.ReportMetric(mb, "held-MB")
	})
}

// EncodeAllCopy writes what EncodeAll writes, in a slice of the frame's
// own size, for frames of every size one after another and at once. Its
// room goes with the encoder, and a frame too big for it isn't kept.
func TestEncodeAllCopy(t *testing.T) {
	e, c := held(time.Minute)
	z := level3()
	for _, n := range []int{0, 100, 32 << 10, 300 << 10, 5 << 10, 1 << 20} {
		b := body(n)[:n]
		want := z.EncodeAll(b, nil)
		got := e.EncodeAllCopy(b)
		if !bytes.Equal(got, want) {
			t.Fatalf("%d bytes: not the frame EncodeAll writes", n)
		}
		if cap(got) > len(got)+len(got)/8+16 { // a size class above it at most
			t.Fatalf("%d bytes: a %d-byte frame in %d of room", n, len(got), cap(got))
		}
		if cap(e.room) > roomKept {
			t.Fatalf("after %d bytes, %d of room kept", n, cap(e.room))
		}
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := body(20<<10 + i*1000)
			if !bytes.Equal(e.EncodeAllCopy(b), z.EncodeAll(b, nil)) {
				t.Error("at once: not the frame EncodeAll writes")
			}
		}()
	}
	wg.Wait()
	if e.room == nil {
		t.Fatal("no room kept for the next")
	}
	c.move(time.Minute)
	if e.Held() || e.room != nil {
		t.Fatal("the room stayed once the encoder was let go")
	}
}

// One after another, a 32 KiB block's frame allocates only itself.
func TestEncodeAllCopyAllocatesTheFrame(t *testing.T) {
	e, _ := held(time.Minute)
	b := body(32 << 10)[:32<<10]
	e.EncodeAllCopy(b)
	n := len(e.EncodeAllCopy(b))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 20 {
		e.EncodeAllCopy(b)
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / 20; per > uint64(n)+4096 {
		t.Fatalf("%d bytes allocated for a %d-byte frame", per, n)
	}
}
