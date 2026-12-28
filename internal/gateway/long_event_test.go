package gateway

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// aStream is an upstream's body that goes on with more until it has given
// most, a piece at a time.
type aStream struct {
	first, more string
	most, given int
}

func (s *aStream) Read(p []byte) (int, error) {
	if s.given >= s.most {
		return 0, io.EOF
	}
	from := s.more
	if s.given < len(s.first) {
		from = s.first[s.given:]
	}
	n := copy(p, from)
	s.given += n
	return n, nil
}

// A line that could be a bare error and doesn't end is held up to
// bareLimit, as one of many lines is, and then goes on as it comes
// (#5484).
func TestBareLineHeldToItsLimit(t *testing.T) {
	for name, first := range map[string]string{
		"an object":            `{"error":{"message":"`,
		"white space":          "   ",
		"after an event":       "data: {}\n\n" + `{"error":{"message":"`,
		"an object's next row": "{\n" + `"error":{"message":"`,
	} {
		t.Run(name, func(t *testing.T) {
			more := strings.Repeat("x", 4<<10)
			if name == "white space" {
				more = strings.Repeat(" ", 4<<10)
			}
			up := &aStream{first: first, more: more, most: 8 << 20}
			r := bareErrors(up)
			p := make([]byte, 32<<10)
			was, out := 0, 0
			for {
				n, err := r.Read(p)
				out += n
				if held := up.given - out; held > was {
					was = held
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if was > bareLimit+256<<10 {
				t.Errorf("held %d bytes, of at most %d", was, bareLimit)
			}
			if out != up.given {
				t.Errorf("%d bytes came out, of %d", out, up.given)
			}
		})
	}
}

// An event that doesn't end ends the stream with why once it is longer
// than any event is, in one line or in many, and one just as long as may
// be goes through (#5501).
func TestEndlessEventEndsTheStream(t *testing.T) {
	was := eventMost
	eventMost = 1 << 20
	t.Cleanup(func() { eventMost = was })
	row := "data: " + strings.Repeat("x", 90) + "\n"
	for name, up := range map[string]*aStream{
		"one line":           {first: "data: ", more: strings.Repeat("x", 4<<10)},
		"one line, no field": {first: "x", more: strings.Repeat("x", 4<<10)},
		"many lines":         {first: row, more: row},
	} {
		t.Run(name, func(t *testing.T) {
			up.most = 64 << 20
			n, err := io.Copy(io.Discard, bareErrors(up))
			if !errors.Is(err, errEventTooLong) {
				t.Fatalf("ended with %v after %d bytes", err, n)
			}
			if up.given > 2*eventMost {
				t.Errorf("read %d bytes of it, of at most %d", up.given, eventMost)
			}
		})
	}
	// many events, each as long as may be nearly, are one stream
	one := "data: " + strings.Repeat("y", eventMost-1<<10) + "\n\n"
	in := strings.Repeat(one, 6)
	if got, err := io.ReadAll(bareErrors(strings.NewReader(in))); err != nil || string(got) != in {
		t.Errorf("six long events: %d bytes of %d, %v", len(got), len(in), err)
	}
	// and comments between events, which are kept alive with, aren't one
	in = strings.Repeat(": keep-alive\n", 3*eventMost/13)
	if got, err := io.ReadAll(bareErrors(strings.NewReader(in))); err != nil || string(got) != in {
		t.Errorf("comments: %d bytes of %d, %v", len(got), len(in), err)
	}
}

// A line reader finds a line's end where it is, however its bytes come,
// and gives up on a line longer than any is.
func TestLineReaderLongLine(t *testing.T) {
	was := eventMost
	eventMost = 1 << 20
	t.Cleanup(func() { eventMost = was })
	up := &aStream{first: "data: ", more: strings.Repeat("x", 4<<10), most: 64 << 20}
	_, err := newLineReader(io.NopCloser(up)).next()
	if !errors.Is(err, errEventTooLong) {
		t.Fatalf("ended with %v", err)
	}
	if up.given > 2*eventMost {
		t.Errorf("read %d bytes of it, of at most %d", up.given, eventMost)
	}
}

// Text held back while a reply streams is joined piece by piece, not
// written out whole again at each.
func TestHeldTextIsJoinedOnce(t *testing.T) {
	const pieces = 20_000
	piece := strings.Repeat("held ", 5)
	each := func(f func(string)) func() {
		return func() {
			for range pieces {
				f(piece)
			}
		}
	}
	names := map[string]bool{"Read": true}
	nothing := func(Event) {}
	for name, run := range map[string]func(){
		"a line with pages": func() {
			c := &citer{hits: []Hit{{}}}
			each(func(s string) { c.feed(s, func(string, []map[string]any, bool) {}) })()
		},
		"Claude's bare calls": func() {
			c := &bareCalls{holding: true, held: "<"}
			each(func(s string) { c.push(s) })()
		},
		"an echo": func() {
			c := &continuation{echo: strings.Repeat(piece, pieces+1)}
			each(func(s string) { c.unecho(s) })()
		},
		"a call in text": func() {
			s := &textCallSee{names: names, see: nothing, holding: true, held: "<"}
			each(func(p string) { s.event(Event{Kind: KText, Text: p}) })()
		},
		"white space before the thinking": func() {
			d := &chatDecoder{}
			blank := strings.Repeat(" ", len(piece))
			each(func(string) { d.text(blank, nothing) })()
		},
	} {
		t.Run(name, func(t *testing.T) {
			// written whole at each piece it is 5 GB; the race detector's
			// own room is within the limit
			if made := madeBy(run); made > 256<<20 {
				t.Errorf("made %d MB for %d KB of text", made>>20, pieces*len(piece)>>10)
			}
		})
	}
}
