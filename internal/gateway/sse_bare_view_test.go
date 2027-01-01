package gateway

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// bareMixed is a stream whose lines go on as they came, beside what
// bareErrors writes itself: a pretty-printed value that is no error, held
// until it parses and then handed on as it came, and a bare error, written
// as a data event after a data line and after a blank one.
const bareMixed = "data: {\"a\":1}\n\n" +
	"{\n  \"not\": \"an error\"\n}\n" +
	"data: {\"b\":2}\n" +
	`{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}` + "\n" +
	"data: {\"c\":3}\n\n" +
	`{"type":"error","error":{"type":"overloaded_error","message":"busy"}}` + "\n" +
	": keepalive\n" +
	"data: {\"d\":\"a line cut " + "anywhere\"}\n\n" +
	"[\"held\"]\n" +
	"data: {\"e\":5}"

// chunkedPieces reads s in pieces of n bytes.
type chunkedPieces struct {
	s string
	n int
}

func (c *chunkedPieces) Read(p []byte) (int, error) {
	if c.s == "" {
		return 0, io.EOF
	}
	k := copy(p, c.s[:min(c.n, len(c.s))])
	c.s = c.s[k:]
	return k, nil
}

// TestBareErrorsHandOnLinesWhereTheyAre: a stream read through bareErrors
// in pieces of every size, into buffers of any size, comes out as read
// whole, the lines it writes itself among those it hands on from where
// they were read; and read whole it is the stream with its two bare
// errors as data events and the rest as it came.
func TestBareErrorsHandOnLinesWhereTheyAre(t *testing.T) {
	read := func(r io.Reader, into int) string {
		var out bytes.Buffer
		buf := make([]byte, into)
		for {
			k, err := r.Read(buf)
			out.Write(buf[:k])
			if err == io.EOF {
				return out.String()
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	whole := read(bareErrors(strings.NewReader(bareMixed)), 1<<20)
	want := strings.NewReplacer(
		`{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}`+"\n",
		"\n"+`data: {"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}`+"\n\n",
		`{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`+"\n",
		`data: {"type":"error","error":{"type":"overloaded_error","message":"busy"}}`+"\n\n",
	).Replace(bareMixed)
	if whole != want {
		t.Fatalf("read whole:\n%q\nwant\n%q", whole, want)
	}
	for piece := 1; piece <= len(bareMixed); piece++ {
		for _, into := range []int{1, 3, 64, 32 << 10} {
			if got := read(bareErrors(&chunkedPieces{bareMixed, piece}), into); got != whole {
				t.Fatalf("pieces of %d into %d:\n%q\nwant\n%q", piece, into, got, whole)
			}
		}
	}
}

// TestBareErrorsCopyNoLine: a long stream with nothing bare in it is
// handed on with no allocation a read once its buffer has grown; every
// line was copied into out, grown again for each reply.
func TestBareErrorsCopyNoLine(t *testing.T) {
	line := `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"a piece of the reply"}}` + "\n\n"
	r := bareErrors(&chunkedPieces{strings.Repeat(line, 40000), 1500})
	buf := make([]byte, 4<<10)
	for range 50 {
		r.Read(buf)
	}
	if n := testenv.AllocsPerRun(200, func() { r.Read(buf) }); n != 0 && !raceOn {
		t.Errorf("%.0f allocations a read, want 0", n)
	}
	if br := r.(*bareErrorReader); cap(br.own) != 0 {
		t.Errorf("own grew to %d bytes with nothing of its own written", cap(br.own))
	}
}
