package gateway

import (
	"bytes"
	"io"
	"testing"
)

// A body with no length it can be held to (Codex's turns come
// zstd-encoded), or one past sizedReadFirst, is read into pooled chunks
// and copied once: once the pool has chunks, reading it allocates its own
// size. io.ReadAll grew a slice to it, ~3 times a 2 MB body.
func TestRequestBodyChunksCopiedOnce(t *testing.T) {
	if raceOn {
		t.Skip("-race drops some of what goes back to a sync.Pool, so the chunks are made again")
	}
	sent := bytes.Repeat([]byte("0123456789abcdef"), (2*sizedReadFirst+5_000)/16)
	for _, declared := range []int64{-1, 0, int64(len(sent))} {
		// The least of three reads: a GC empties the pool into its victim
		// cache and a second one empties that. allocated runs one, and the
		// idle trims (FreeOSMemory) of the package's earlier tests can run
		// another between the fill and the read, so the chunks are made
		// again (Windows: 4,275,280 bytes for a 2,102,144-byte body). A read
		// that copies more than once does it on every try.
		n := uint64(1<<64 - 1)
		for range 3 {
			readSized(&chunked{sent, 32 << 10}, declared) // the pool fills
			var got []byte
			var err error
			n = min(n, allocated(func() { got, err = readSized(&chunked{sent, 32 << 10}, declared) }))
			if err != nil || !bytes.Equal(got, sent) || cap(got) != len(got) {
				t.Fatalf("declared %d: read %d bytes (cap %d), %v", declared, len(got), cap(got), err)
			}
		}
		if limit := uint64(len(sent))*11/10 + 64<<10; n > limit {
			t.Fatalf("declared %d: a %d-byte body allocated %d bytes to read", declared, len(sent), n)
		}
	}
	// the measure tells the two apart
	if all := allocated(func() { io.ReadAll(&chunked{sent, 32 << 10}) }); all < uint64(len(sent))*3/2 {
		t.Fatalf("io.ReadAll allocated only %d for %d bytes: the check above shows nothing", all, len(sent))
	}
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
