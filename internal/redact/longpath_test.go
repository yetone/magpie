package redact

import (
	"fmt"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

// allocated is how many bytes f allocates.
func allocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// longPaths are JSON values whose every string has a long path: under one
// long key, and nested deep.
func longPaths() map[string]string {
	long := strings.Repeat("k", 100_000)
	return map[string]string{
		"long key": `{"` + long + `":[` + strings.Repeat(`"v",`, 4000) + `"v"]}`,
		"nested":   strings.Repeat("[", 9000) + `"v"` + strings.Repeat("]", 9000),
		"nested in objects": strings.Repeat(`{"key":["v",`, 4000) + `"v"` +
			strings.Repeat("]}", 4000),
	}
}

// A vendor's reply is put back in room of its own size, not of its size
// times the length of a path: 12 MB of it ended the process.
func TestLongPathsTakeNoRoom(t *testing.T) {
	m, _ := Mask("mail alice@nightjar.io", Options{Personal: true})
	ph := m[strings.Index(m, "{{"):]
	for name, v := range longPaths() {
		body := []byte(`{"say":"` + ph + `","x":` + v + `}`)
		var got string
		if n := allocated(func() { got = string(RestoreJSON(body)) }); n > 64*uint64(len(body)) {
			t.Errorf("%s: %d KB put back took %d KB", name, len(body)>>10, n>>10)
		}
		if want := strings.Replace(string(body), ph, "alice@nightjar.io", 1); got != want {
			t.Errorf("%s: put back as %d bytes, want %d", name, len(got), len(want))
		}
		// a stream, whose first event ends in what may be a placeholder
		// and whose second goes on with it
		ev := func(text string) string {
			return fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"content":%q}}],"x":%s}`+"\n\n", text, v)
		}
		rec := httptest.NewRecorder()
		in := ev("to "+ph[:5]) + ev(ph[5:]+" now")
		n := allocated(func() {
			w := NewWriter(rec)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(in))
			w.Finish()
		})
		if n > 160*uint64(len(in)) {
			t.Errorf("%s: %d KB of a stream put back took %d KB", name, len(in)>>10, n>>10)
		}
		if want := ev("to ") + ev("alice@nightjar.io now"); rec.Body.String() != want {
			t.Errorf("%s: a placeholder split between two events is put back as %.80q", name, rec.Body.String())
		}
	}
}

// The value a text is named by (pieces.of) goes into the name of each
// string under it: a long one is told apart from another by its sum.
func TestLongNamesTakeNoRoom(t *testing.T) {
	id := strings.Repeat("i", 100_000)
	ph := func() string {
		m, _ := Mask("mail alice@nightjar.io", Options{Personal: true})
		return m[strings.Index(m, "{{"):]
	}()
	ev := func(id, text, rest string) string {
		return fmt.Sprintf(`data: {"calls":[{"id":%q,"arguments":%q,"x":[%s"v"]}]}`+"\n\n", id, text, rest)
	}
	many := strings.Repeat(`"v",`, 4000)
	put := func(in string) (string, uint64) {
		rec := httptest.NewRecorder()
		n := allocated(func() {
			w := NewWriter(rec)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(in))
			w.Finish()
		})
		return rec.Body.String(), n
	}
	in := ev(id, "to "+ph[:5], many) + ev(id, ph[5:]+" now", many)
	got, n := put(in)
	if n > 160*uint64(len(in)) {
		t.Errorf("%d KB of a stream put back took %d KB", len(in)>>10, n>>10)
	}
	if want := ev(id, "to ", many) + ev(id, "alice@nightjar.io now", many); got != want {
		t.Errorf("a placeholder split between two events is put back as %.80q", got)
	}
	// another long id is another text: nothing moves over to it
	in = ev(id, "to "+ph[:5], "") + ev(id+"j", ph[5:]+" now", "")
	if got, _ := put(in); got != in {
		t.Errorf("a start went on with another call's text: %d bytes, want %d as they came", len(got), len(in))
	}
}

// A request whose every item has something of its own to say (a block the
// vendor signed, a tool call's arguments, a picture) is masked in room of
// its own size too, however long the path to the items is: 402 KB of
// thinking blocks under one long key took 783 MB.
func TestLongPathsMaskedInNoRoom(t *testing.T) {
	const email = "alice@nightjar.io"
	for name, item := range map[string]string{
		"thinking":      `{"type":"thinking","thinking":"v","signature":"x"}`,
		"tool_use":      `{"type":"tool_use","input":{"q":"` + email + `"}}`,
		"function_call": `{"type":"function_call","arguments":"` + email + `"}`,
		"image":         `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + pngHead + `"}}`,
	} {
		for shape, ends := range map[string][2]string{
			"long key": {`{"` + strings.Repeat("k", 100_000) + `":[`, `]}`},
			"nested":   {`{"x":` + strings.Repeat(`{"key":[`, 400), strings.Repeat("]}", 400) + `}`},
		} {
			const n = 2000
			body := []byte(ends[0] + strings.Repeat(item+",", n-1) + item + ends[1])
			most := 40 * uint64(len(body))
			var out []byte
			if got := allocated(func() { out, _ = MaskJSON(body, Options{Personal: true}) }); got > most {
				t.Errorf("%s, %s: %d KB masked took %d KB", name, shape, len(body)>>10, got>>10)
			}
			if want := strings.Contains(item, email); want == strings.Contains(string(out), email) && want {
				t.Errorf("%s, %s: the address goes unmasked", name, shape)
			}
			var imgs []Image
			if got := allocated(func() { imgs = Images(body) }); got > most {
				t.Errorf("%s, %s: the images of %d KB took %d KB", name, shape, len(body)>>10, got>>10)
			}
			if want := map[bool]int{true: n}[name == "image"]; len(imgs) != want {
				t.Errorf("%s, %s: %d images, want %d", name, shape, len(imgs), want)
			}
		}
	}
}
