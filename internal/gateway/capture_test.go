package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"unsafe"
)

func TestCaptureRequestBodyLimit(t *testing.T) {
	body := []byte(strings.Repeat("x", callBodyLimit+17))
	got, truncated := captureRequestBody(body)
	if len(got) != callBodyLimit || !truncated {
		t.Fatalf("captured %d bytes, truncated=%v", len(got), truncated)
	}
	for _, n := range []int{0, 5, callBodyLimit} {
		in := []byte(strings.Repeat("y", n))
		if got, truncated := captureRequestBody(in); got != string(in) || truncated {
			t.Fatalf("%d bytes captured as %d, truncated=%v", n, len(got), truncated)
		}
	}
	// copied once: the capture is all a request's capture allocates
	if n := allocated(func() { captureRequestBody(body) }); n > callBodyLimit*5/4 {
		t.Fatalf("capturing %d bytes allocated %d", callBodyLimit, n)
	}
	// and it is a copy: the body's memory is not the capture's
	body[0] = 'z'
	if got[0] != 'x' {
		t.Fatal("the capture reads the body's memory")
	}
}

func TestCaptureResponseWriterPreservesResponse(t *testing.T) {
	r := httptest.NewRecorder()
	w := &captureResponseWriter{ResponseWriter: r}
	_, _ = w.Write([]byte(`{"ok":true}`))
	if got := w.body.text(); got != `{"ok":true}` {
		t.Fatalf("capture = %q", got)
	}
	if got := r.Body.String(); got != `{"ok":true}` {
		t.Fatalf("response = %q", got)
	}
}

// A conversation's requests past the cut keep one copy of the start they
// share in the Recent-calls ring; another conversation's start, or one
// that differs only in its last byte before the cut, gets its own.
func TestRecentCallsShareACutStart(t *testing.T) {
	s := &Server{}
	start := strings.Repeat("system and history ", callBodyLimit/19+1)[:callBodyLimit]
	keep := func(body string) string {
		got, cut := s.keptRequestBody([]byte(body))
		if !cut || got != body[:callBodyLimit] {
			t.Fatalf("kept %d bytes, cut %v", len(got), cut)
		}
		s.record(Call{RequestBody: got, RequestTruncated: cut})
		return got
	}
	first := keep(start + "turn 1")
	next := []byte(start + "turn 2")
	if n := allocated(func() { s.keptRequestBody(next) }); n > 4<<10 {
		t.Errorf("a request repeating a kept start allocated %d B", n)
	}
	second := keep(start + "turn 1, turn 2")
	if unsafe.StringData(first) != unsafe.StringData(second) {
		t.Error("two requests with the same start keep it twice")
	}
	other := []byte(start)
	other[callBodyLimit-1] = '!'
	third := keep(string(other) + "turn 1")
	if unsafe.StringData(third) == unsafe.StringData(first) {
		t.Error("a start differing at the cut shared another's")
	}
	other = []byte(start)
	other[0] = '!'
	if fourth := keep(string(other) + "turn 1"); unsafe.StringData(fourth) == unsafe.StringData(first) {
		t.Error("a start differing at its first byte shared another's")
	}
	// a body under the cut is kept as before
	if got, cut := s.keptRequestBody([]byte("short")); got != "short" || cut {
		t.Errorf("short body kept as %q, cut %v", got, cut)
	}
}
