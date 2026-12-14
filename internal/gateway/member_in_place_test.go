package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// memberStreamOf is a stream of n events, every fifth naming model m1,
// with text between and lines ended by eol.
func memberStreamOf(n int, eol string) string {
	var b strings.Builder
	for i := range n {
		if i%5 == 0 {
			fmt.Fprintf(&b, `data: {"type":"message_start","message":{"model":"m1","id":"msg_%d"}}`+"%s%s", i, eol, eol)
			continue
		}
		fmt.Fprintf(&b, "event: content_block_delta%sdata: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"word %d of the reply\"}}%s%s", eol, i, eol, eol)
	}
	return b.String() + "data: [DO"
}

// TestMemberStreamNamedInPieces: a stream written to the namer in pieces
// of every size, the caller's buffer written over after each write, comes
// out as written whole, each event's model named; a write's whole lines
// go on from where they were written, and only the line it cuts is held.
func TestMemberStreamNamedInPieces(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		stream := memberStreamOf(60, eol)
		run := func(piece int) (string, int) {
			rec := httptest.NewRecorder()
			m := &memberWriter{w: rec, naming: nameMember, paths: memberPaths}
			m.setMember("fake/m1", "m1")
			m.Header().Set("Content-Type", "text/event-stream")
			m.WriteHeader(200)
			buf := make([]byte, piece)
			held := 0
			for at := 0; at < len(stream); at += piece {
				k := copy(buf, stream[at:])
				m.Write(buf[:k])
				for j := range buf[:k] {
					buf[j] = 'X' // the caller's buffer is written over
				}
				held = max(held, m.buf.Cap())
			}
			m.finish()
			return rec.Body.String(), held
		}
		whole, _ := run(len(stream))
		if want := strings.ReplaceAll(stream, `"model":"m1"`, `"model":"fake/m1"`); whole != want {
			t.Fatalf("eol %q read whole:\n%q\nwant\n%q", eol, whole, want)
		}
		for piece := 1; piece <= 600; piece++ {
			if got, _ := run(piece); got != whole {
				t.Fatalf("eol %q in pieces of %d:\n%q\nwant\n%q", eol, piece, got, whole)
			}
		}
		long := memberStreamOf(4000, eol)
		stream = long
		if _, held := run(32 << 10); held > 4<<10 {
			t.Errorf("eol %q: held %d bytes writing a %d-byte stream in 32 KB pieces, more than a cut line", eol, held, len(long))
		}
	}
}
