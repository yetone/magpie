package gateway

import (
	"bytes"
	"strings"
	"testing"
	"unsafe"
)

// A held body's long escaped string is decoded once: the facts and the
// prompt read the same text, and the second read gets the first's string.
// It is decoded again once the hold ends, and a body never held is
// decoded each time; a short string isn't kept.
func TestHeldStringDecodedOnce(t *testing.T) {
	text, note := strings.Repeat("line \"quoted\"\n", 400), "a \"b\"" // escaped, ~6 KB and 6 bytes
	body := mustJSON(map[string]any{"messages": []any{map[string]any{"role": "user", "content": text}}, "note": note, "pad": strings.Repeat("x", validMemoMin)})
	in := func(v string) []byte {
		q := mustJSON(v)
		at := bytes.Index(body, q)
		if at < 0 {
			t.Fatalf("%q not in the body", v)
		}
		return body[at : at+len(q)]
	}
	long, short := in(text), in(note)
	same := func(a, b string) bool { return unsafe.StringData(a) == unsafe.StringData(b) }
	read := func(raw []byte, want string) string {
		s, ok := factStringView(raw)
		if !ok || s != want {
			t.Fatalf("decoded %d bytes, ok %v; want %d", len(s), ok, len(want))
		}
		return s
	}
	if a, b := read(long, text), read(long, text); same(a, b) {
		t.Fatal("a body never held kept its decoded string")
	}
	release := holdBodyScoped(body, nil)
	if release == nil {
		t.Fatal("not held")
	}
	a := read(long, text)
	if b := read(long, text); !same(a, b) {
		t.Fatal("a held body's string was decoded twice")
	}
	if a, b := read(short, note), read(short, note); same(a, b) {
		t.Fatal("a short string was kept")
	}
	release()
	heldBodies.Lock()
	n := len(heldBodies.unq)
	heldBodies.Unlock()
	if n != 0 {
		t.Fatalf("%d bodies' strings kept after their hold ended", n)
	}
	if b := read(long, text); same(a, b) {
		t.Fatal("a string kept past its body's hold")
	}
}
