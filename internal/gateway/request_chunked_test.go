package gateway

import (
	"bytes"
	"io"
	"math"
	"runtime"
	"runtime/debug"
	"testing"
)

// A body with no length it can be held to (Codex's turns come
// zstd-encoded), or one past sizedReadFirst, is read into pooled chunks
// and copied once: reading it allocates its own size besides its chunks,
// and once the pool has chunks the read takes them. io.ReadAll grew a
// slice to it, ~3 times a 2 MB body.
func TestRequestBodyChunksCopiedOnce(t *testing.T) {
	sent := bytes.Repeat([]byte("0123456789abcdef"), (2*sizedReadFirst+5_000)/16)
	// Collections held, so the pool keeps what a read puts back between
	// the fill and the read; bodyCopied counts the body's copies apart
	// from the chunks made again either way.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	for _, declared := range []int64{-1, 0, int64(len(sent))} {
		copied, made := bodyCopied(t, sent, 32<<10, declared)
		if limit := uint64(len(sent))*11/10 + 64<<10; copied > limit {
			t.Fatalf("declared %d: a %d-byte body allocated %d bytes to read, besides the chunks it made", declared, len(sent), copied)
		}
		// -race drops some of what goes back to a sync.Pool. A chunk left
		// in another P's private slot is out of a read's reach, so two
		// may be made when the read runs on another P than the fill.
		switch {
		case raceOn:
		case made == math.MaxUint64:
			t.Logf("declared %d: a collection ran between the fill and the read on every try, so whether a read takes the pool's chunks is not judged", declared)
		case made > 2:
			t.Fatalf("declared %d: a read right after the pool's fill made %d of its chunks", declared, made)
		}
	}
	// the measure tells the two apart
	if all := allocated(func() { io.ReadAll(&chunked{sent, 32 << 10}) }); all < uint64(len(sent))*3/2 {
		t.Fatalf("io.ReadAll allocated only %d for %d bytes: the check above shows nothing", all, len(sent))
	}
}

// bodyCopied reads sent through readSized three times, in steps of step
// with declared as its length, each right after a read that fills the
// pool. copied is the least a read allocated besides the chunks
// bodyChunks made for it: a collection empties a sync.Pool into its
// victim cache and a second empties that, and on a loaded machine two
// ran between the fill and the read on every try (mote at load ~45:
// 4,273,104 bytes for a 2,102,144-byte body, every chunk made again,
// #9746). What the pool made again is not the body's copies; the least
// of three takes out another goroutine's burst. made is the least chunks
// a read made over the tries no collection ended in, or math.MaxUint64
// when one ended in every try: a second collection can't start before
// the first ends, so a try with none ended had the pool's chunks within
// reach.
func bodyCopied(t *testing.T, sent []byte, step int, declared int64) (copied, made uint64) {
	t.Helper()
	copied, made = math.MaxUint64, math.MaxUint64
	for range 3 {
		var filled, before, after runtime.MemStats
		runtime.ReadMemStats(&filled)
		readSized(&chunked{sent, step}, declared) // the pool fills
		runtime.ReadMemStats(&before)
		chunks := bodyChunksMade.Load()
		got, err := readSized(&chunked{sent, step}, declared)
		chunks = bodyChunksMade.Load() - chunks
		runtime.ReadMemStats(&after)
		if err != nil || !bytes.Equal(got, sent) || cap(got) != len(got) {
			t.Fatalf("declared %d: read %d bytes (cap %d), %v", declared, len(got), cap(got), err)
		}
		n := after.TotalAlloc - before.TotalAlloc
		copied = min(copied, n-min(n, chunks*bodyChunkSize))
		if after.NumGC == filled.NumGC {
			made = min(made, chunks)
		}
	}
	return copied, made
}

// Chunk edges: a body of exactly a chunk, one byte either side, nothing at
// all, and a reader that hands out a byte at a time, all read as they came.
func TestRequestBodyChunkEdges(t *testing.T) {
	for _, size := range []int{0, 1, bodyChunkSize - 1, bodyChunkSize, bodyChunkSize + 1, 3 * bodyChunkSize, bodyChunksKept*bodyChunkSize + 7} {
		sent := make([]byte, size)
		for i := range sent {
			sent[i] = byte(i * 7)
		}
		for _, step := range []int{1, 1000, 1 << 20} {
			if step == 1 && size > 4*bodyChunkSize {
				continue
			}
			got, err := readSized(&chunked{sent, step}, -1)
			if err != nil || !bytes.Equal(got, sent) || got == nil {
				t.Fatalf("%d bytes in steps of %d: read %d, %v", size, step, len(got), err)
			}
		}
	}
}

func BenchmarkReadRequestBody(b *testing.B) {
	sent := bytes.Repeat([]byte("0123456789abcdef"), (2<<20)/16)
	for _, tc := range []struct {
		name     string
		declared int64
		read     func(io.Reader, int64) ([]byte, error)
	}{
		{"zstd", -1, readSized},
		{"zstd/ReadAll", -1, func(r io.Reader, _ int64) ([]byte, error) { return io.ReadAll(r) }},
		{"sized", int64(len(sent)), readSized},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(sent)))
			b.ReportAllocs()
			for b.Loop() {
				tc.read(&chunked{sent, 32 << 10}, tc.declared)
			}
		})
	}
}
