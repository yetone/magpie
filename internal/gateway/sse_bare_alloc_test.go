package gateway

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// A stream read through bareErrors keeps its two buffers: a long reply's
// every read was copied into an in grown afresh as judge took lines off
// its front, and judged into an out made afresh, so reading it allocated
// about twice the reply. What is read and handed on is the stream as it
// came, however its reads and the caller's are split.
func TestBareErrorsKeepItsBuffers(t *testing.T) {
	var sb strings.Builder
	for i := 0; sb.Len() < 4<<20; i++ {
		sb.WriteString(`data: {"type":"response.output_text.delta","delta":"some words of a long reply `)
		sb.WriteString(strings.Repeat("x", i%300))
		sb.WriteString("\"}\n\n")
	}
	stream := []byte(sb.String())
	for _, c := range []struct{ chunk, into int }{{0, 32 << 10}, {4 << 10, 32 << 10}, {1500, 512}, {64 << 10, 1 << 10}} {
		var out bytes.Buffer
		out.Grow(len(stream))
		buf := make([]byte, c.into)
		r := bareErrors(iotest.HalfReader(bytes.NewReader(stream)))
		if c.chunk > 0 {
			r = bareErrors(&chunked{stream, c.chunk})
		}
		alloc := allocated(func() {
			for {
				k, err := r.Read(buf)
				out.Write(buf[:k])
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		})
		if !bytes.Equal(out.Bytes(), stream) {
			t.Fatalf("chunk %d into %d: the stream changed (%d bytes of %d)", c.chunk, c.into, out.Len(), len(stream))
		}
		t.Logf("chunk %d into %d: %d bytes for a %d-byte stream", c.chunk, c.into, alloc, len(stream))
		if alloc > 512<<10 {
			t.Errorf("chunk %d into %d: reading a %d-byte stream allocated %d bytes", c.chunk, c.into, len(stream), alloc)
		}
	}
}
