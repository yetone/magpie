package gateway

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// TestBareErrorsBufferGoesBack: a stream read through bareErrors to its
// end gives its buffer to the next one, which allocates far less than
// the 32 KB it made afresh before.
func TestBareErrorsBufferGoesBack(t *testing.T) {
	line := `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"a piece of the reply"}}` + "\n\n"
	stream := strings.Repeat(line, 600)
	buf := make([]byte, 4<<10)
	read := func() {
		r := bareErrors(&chunkedPieces{stream, 1500})
		for {
			if _, err := r.Read(buf); err != nil {
				return
			}
		}
	}
	read()
	// streams one after another, as a busy gateway's replies come: a
	// collection between two of them may empty the pool, so none is
	// forced, and the least of three rounds is taken
	const streams = 10
	var least uint64
	for i := range 3 {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		for range streams {
			read()
		}
		runtime.ReadMemStats(&b)
		if n := (b.TotalAlloc - a.TotalAlloc) / streams; i == 0 || n < least {
			least = n
		}
	}
	if least > 8<<10 && !raceOn {
		t.Errorf("%d bytes allocated a %d-byte stream, want at most %d", least, len(stream), 8<<10)
	}
}

// TestBareErrorsApartAtOnce: streams read at once, their buffers going
// back and out again to another, each come out as their own, bare errors
// and lines longer than a buffer among them.
func TestBareErrorsApartAtOnce(t *testing.T) {
	var wg sync.WaitGroup
	bad := make(chan string, 16)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 100 {
				var b strings.Builder
				for k := range 1 + (g*31+i*17)%400 {
					fmt.Fprintf(&b, "data: {\"g\":%d,\"i\":%d,\"k\":%d}\n\n", g, i, k)
					if k%97 == 5 {
						b.WriteString(`{"error":{"code":429,"message":"slow","status":"RESOURCE_EXHAUSTED"}}` + "\n")
					}
					if k%131 == 7 {
						fmt.Fprintf(&b, "data: {\"long\":\"%s\"}\n\n", strings.Repeat(string(rune('a'+g)), 40<<10))
					}
				}
				in := b.String()
				want := strings.ReplaceAll(in, "\n"+`{"error":{"code":429,"message":"slow","status":"RESOURCE_EXHAUSTED"}}`+"\n",
					"\n"+`data: {"error":{"code":429,"message":"slow","status":"RESOURCE_EXHAUSTED"}}`+"\n\n")
				got, err := io.ReadAll(bareErrors(&chunkedPieces{in, 1 + (g*7+i)%5000}))
				if err != nil || string(got) != want {
					bad <- fmt.Sprintf("goroutine %d stream %d: %d bytes, want %d (%v)", g, i, len(got), len(want), err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(bad)
	for m := range bad {
		t.Fatal(m)
	}
}
