package plugin

import (
	"bytes"
	"io"
	"runtime"
	"testing"
)

// A request's line is what json.Marshal writes of it, whatever its body's
// length leaves over of a piece.
func TestFetchLineInPieces(t *testing.T) {
	sizes := []int{0, 1, 2, 3, 4, 3 * piece, 1 << 20}
	// around where the first piece is full, with the head and the end in it
	for n := piece/4*3 - 300; n <= piece/4*3+3; n++ {
		sizes = append(sizes, n)
	}
	for _, n := range sizes {
		body := make([]byte, n)
		for i := range body {
			body[i] = byte(i * 7)
		}
		r := FetchRequest{Provider: "p", URL: "https://x/v1", Method: "POST", Headers: map[string]string{"a": "b"}, Body: body}
		line, err := fetchLine(7, r)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := line.writeTo(&got); err != nil {
			t.Fatal(err)
		}
		if want := expectedFrame(t, 7, r); !bytes.Equal(got.Bytes(), want) {
			t.Errorf("a body of %d bytes went as %s, not %s", n, clip(got.Bytes()), clip(want))
		}
	}
}

// A request's body is encoded a piece at a time as its line is written,
// never whole beside it.
func TestFetchLineHoldsNoBody(t *testing.T) {
	r := FetchRequest{Provider: "p", URL: "https://x/v1", Method: "POST", Body: make([]byte, 8<<20)}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	line, err := fetchLine(7, r)
	if err == nil {
		err = line.writeTo(io.Discard)
	}
	runtime.ReadMemStats(&after)
	if took := after.TotalAlloc - before.TotalAlloc; err != nil || took > 1<<20 {
		t.Errorf("a body of %d bytes: %v, with %d bytes allocated", len(r.Body), err, took)
	}
}

// A line that fits in a piece is one write, and a longer one no more than
// it has pieces: each is a call of the system's, and wakes the host.
func TestFetchLineWrites(t *testing.T) {
	for _, c := range []struct{ body, writes int }{{0, 2}, {5, 1}, {40 << 10, 1}, {60 << 10, 2}, {3 << 20, 65}} {
		line, err := fetchLine(7, FetchRequest{Provider: "p", Body: make([]byte, c.body)})
		if err != nil {
			t.Fatal(err)
		}
		w := &pipeGone{n: 1 << 20}
		if err := line.writeTo(w); err != nil || w.tried > c.writes {
			t.Errorf("a body of %d bytes: %v, %d writes, at most %d wanted", c.body, err, w.tried, c.writes)
		}
	}
}

// A line whose child goes away in the middle of its body is a failed
// write, and nothing more of it is tried.
func TestFetchLineWriteFails(t *testing.T) {
	line, err := fetchLine(7, FetchRequest{Provider: "p", Body: make([]byte, 2*piece)})
	if err != nil {
		t.Fatal(err)
	}
	const writes = 3
	for n := range writes {
		w := &pipeGone{n: n}
		if err := line.writeTo(w); err == nil || w.tried != n+1 {
			t.Errorf("a pipe gone after %d writes: %v after %d", n, err, w.tried)
		}
	}
	w := &pipeGone{n: writes}
	if err := line.writeTo(w); err != nil || w.tried != writes {
		t.Errorf("a whole line: %v after %d writes", err, w.tried)
	}
}
