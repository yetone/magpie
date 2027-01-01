package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"
)

// A request's line is what json.Marshal writes of it, and its body comes
// after it as it is, whatever its length leaves over of a piece.
func TestFetchLineInPieces(t *testing.T) {
	sizes := []int{0, 1, 2, 3, 4, 3 * piece, 1 << 20}
	// around where the first piece is full, with the head and the end in it
	for n := piece - 300; n <= piece+3; n++ {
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

// A request's body is written from the caller's own bytes, never copied
// whole.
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
	for _, c := range []struct{ body, writes int }{{0, 2}, {5, 1}, {40 << 10, 1}, {65 << 10, 2}, {3 << 20, 49}} {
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

// A body reaches the vendor byte for byte through a real host, several at
// once and of every kind: text, text past Latin-1, bytes that aren't UTF-8,
// lines of its own, one that looks like a message of magpie's, and none.
func TestFetchBodyArrivesAsItIs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := sha256.New()
		n, err := io.Copy(h, r.Body)
		if err != nil {
			t.Errorf("reading a body: %v", err)
		}
		fmt.Fprintf(w, "%d %x", n, h.Sum(nil))
	}))
	defer srv.Close()
	base := fakeSignedIn(t, srv.URL+"/v1")
	big := bytes.Repeat([]byte(`{"text":"a line of a request's body"},`), 50<<10)
	bodies := [][]byte{
		[]byte(`{"a":1}`), nil, []byte("\n"), []byte("\ufeff你好 🐦"), {0xff, '\n', 0, 0x80},
		[]byte("a\n{\"method\":\"abort\",\"params\":{\"id\":1}}\n\n"),
		big, append(bytes.Clone(big), "你好"...), append(bytes.Clone(big), 0xff, 0xfe),
		make([]byte, piece), []byte(`{}`),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	for range 2 {
		for i, body := range bodies {
			wg.Go(func() {
				res, err := Fetch(ctx, FetchRequest{
					Provider: "fakeco", Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
					URL: base + "/body", Method: "POST", Body: body,
				})
				if err != nil {
					t.Errorf("body %d: %v", i, err)
					return
				}
				defer res.Body.Close()
				got, err := io.ReadAll(res.Body)
				if want := fmt.Sprintf("%d %x", len(body), sha256.Sum256(body)); err != nil || string(got) != want {
					t.Errorf("body %d came as %s (%v), want %s", i, got, err, want)
				}
			})
		}
	}
	wg.Wait()
}
