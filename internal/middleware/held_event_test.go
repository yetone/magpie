package middleware

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func oldCommentLines(b []byte) int {
	n := 0
	for n < len(b) && (b[n] == ':' || b[n] == '\n' || b[n] == '\r') {
		i := bytes.IndexByte(b[n:], '\n')
		if i < 0 || b[n] == '\r' && i != 1 {
			break
		}
		n += i + 1
	}
	return n
}

func oldEventEnd(b []byte) (int, int) {
	i := bytes.Index(b, []byte("\n\n"))
	j := bytes.Index(b, []byte("\r\n\r\n"))
	switch {
	case i < 0 && j < 0:
		return -1, 0
	case j >= 0 && (i < 0 || j < i):
		return j, 4
	default:
		return i, 2
	}
}

// eventEnd and commentLines find what they did when each looked through
// all of what is held, begun anywhere the held bytes were known to end
// nothing.
func TestEventEndAsBefore(t *testing.T) {
	const of = "a:\r\n"
	var b []byte
	var each func(n int)
	each = func(n int) {
		if n > 0 {
			for i := range of {
				b = append(b, of[i])
				each(n - 1)
				b = b[:len(b)-1]
			}
			return
		}
		i, w := oldEventEnd(b)
		c := oldCommentLines(b)
		for had := 0; had <= len(b); had++ {
			from := 0
			if had > 0 {
				// what a write before this one left looked through
				if e, _ := oldEventEnd(b[:had]); e >= 0 || oldCommentLines(b[:had]) > 0 {
					break
				}
				from = eventUnended(b[:had])
			}
			if gi, gw := eventEnd(b, from); gi != i || gw != w {
				t.Fatalf("eventEnd(%q, %d) = %d, %d, was %d, %d", b, from, gi, gw, i, w)
			}
			if got := commentLines(b, from); got != c {
				t.Fatalf("commentLines(%q, %d) = %d, was %d", b, from, got, c)
			}
		}
	}
	for n := range 9 {
		each(n)
	}
}

// An event not ended yet is looked through once, however many writes it
// comes in: an end put into the bytes held is not found by the next write.
func TestHeldEventIsLookedThroughOnce(t *testing.T) {
	for name, first := range map[string]string{"an event": "data: ", "a comment": ": "} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "text/event-stream")
			rw := &writer{w: rec, run: &Run{set: &set{}}, ev: true, status: http.StatusOK}
			first += strings.Repeat("a", 100)
			io.WriteString(rw, first)
			held := rw.buf.Bytes()
			if string(held) != first {
				t.Fatalf("holds %q", held)
			}
			at := len(first) - 50
			copy(held[at:], "\n\n")
			io.WriteString(rw, "bbbb")
			if got := rw.buf.Len(); got != len(first)+4 {
				t.Fatalf("looked through what it held again: %d bytes left of %d", got, len(first)+4)
			}
			copy(rw.buf.Bytes()[at:], "aa")
			io.WriteString(rw, "\n")
			io.WriteString(rw, "\ndata: b\n\n")
			if rw.buf.Len() > 0 {
				t.Fatalf("still holds %q", rw.buf.Bytes())
			}
			if got, want := rec.Body.String(), first+"bbbb\n\ndata: b\n\n"; got != want {
				t.Fatalf("wrote %q, not %q", got, want)
			}
		})
	}
}
