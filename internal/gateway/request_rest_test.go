package gateway

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"testing"
)

// A long body with a declared length is held once while it is read: only its
// first quarter goes through pooled chunks, which stay in the pool after it.
// Read in chunks to its end, a 4 MB body took 65 of them.
func TestLongBodyReadWhereItStays(t *testing.T) {
	sent := bytes.Repeat([]byte("0123456789abcdef"), (4*sizedReadFirst+64<<10)/16)
	runtime.GC() // twice, and the pool is empty
	runtime.GC()
	made := bodyChunksMade.Load()
	got, err := readSized(&chunked{sent, 32 << 10}, int64(len(sent)))
	made = bodyChunksMade.Load() - made
	if err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("read %d bytes of %d, %v", len(got), len(sent), err)
	}
	if most := uint64(len(sent)/sizedReadShare/bodyChunkSize + 1); made > most {
		t.Fatalf("a %d-byte body took %d chunks to read, want at most %d", len(sent), made, most)
	}
}

// Whatever length is declared, a body reads as it came, with its error, and
// one that stops short is held at no more than sizedReadShare times what
// came.
func TestLongBodyWithAnyDeclaredLength(t *testing.T) {
	sent := make([]byte, 2*sizedReadFirst+777)
	for i := range sent {
		sent[i] = byte(i*7 + i>>11)
	}
	n := len(sent)
	quarter := n / sizedReadShare / bodyChunkSize * bodyChunkSize
	for _, size := range []int{0, 1, quarter - 1, quarter, quarter + 1, quarter + bodyChunkSize, quarter + bodyChunkSize + 1, n - 1, n} {
		body := sent[:size]
		for _, declared := range []int{sizedReadFirst + 1, size - 1, size, size + 1, size * sizedReadShare, size*sizedReadShare + 1, 2 * n, defaultBodyLimit} {
			for _, step := range []int{1000, bodyChunkSize, 1 << 20} {
				got, err := readSized(&chunked{body, step}, int64(declared))
				if err != nil || !bytes.Equal(got, body) {
					t.Fatalf("%d bytes, %d declared, by %d: read %d, %v", size, declared, step, len(got), err)
				}
				if most := max(size*sizedReadShare, sizedReadFirst); cap(got) > most+most/4 {
					t.Fatalf("%d bytes, %d declared: held in %d", size, declared, cap(got))
				}
				got, err = readSized(io.MultiReader(&chunked{body, step}, failedBodyReader{}), int64(declared))
				if !errors.Is(err, io.ErrUnexpectedEOF) || !bytes.Equal(got, body) {
					t.Fatalf("%d bytes, %d declared, then a failed read: read %d, %v", size, declared, len(got), err)
				}
			}
		}
	}
}
