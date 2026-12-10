package gateway

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/maskrec"
)

// maskedBody is a 300 KB chat body whose last turn is a placeholder
// alone, as a masked agent turn goes to its vendor: its snip is the
// whole JSON string, cut from the body as it is.
func maskedBody(p string) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"m1","messages":[`)
	for i := 0; b.Len() < 300<<10; i++ {
		b.WriteString(`{"role":"user","content":"read the file and tell me what main does, line by line"},`)
	}
	b.WriteString(`{"role":"user","content":"deploy with this key tonight"},`)
	b.WriteString(`{"role":"user","content":"` + p + `"}]}`)
	return []byte(b.String())
}

// sentOf reads the body in place, so the record must keep nothing of it:
// once noteMasked returns, the body's bytes can be reused (a pooled read
// buffer) without changing what the record shows or gives back.
func TestMaskedSentOutlivesNoBody(t *testing.T) {
	const p = "{{API_KEY_eeee7777}}"
	body := maskedBody(p)
	want := string(body)
	h := maskHits{n: 1, hits: []gwmw.Hit{{Placeholder: p, Kind: "API_KEY", By: "rule", Len: 40}}}
	m := noteMasked(nil, "chat", h, sentOf(h, body), 0, "fake", "m1")
	if m == nil {
		t.Fatal("no record")
	}
	r, ok := maskrec.Get(m.Key)
	if !ok {
		t.Fatal("record not kept")
	}
	if r.Snips[p] != p {
		t.Fatalf("snip %q", r.Snips[p])
	}
	copy(body, bytes.Repeat([]byte{'Z'}, len(body)))
	r, _ = maskrec.Get(m.Key)
	if r.Snips[p] != p {
		t.Fatalf("the snip changed with the body: %q", r.Snips[p])
	}
	if sent, ok := maskrec.SentOf(m.Key); !ok || sent != want {
		t.Fatalf("sent changed with the body: %d bytes, %v", len(sent), ok)
	}
}

// BenchmarkNoteMaskedSent is a masked 300 KB turn's record, from body.
func BenchmarkNoteMaskedSent(b *testing.B) {
	const p = "{{API_KEY_eeee7777}}"
	h := maskHits{n: 1, hits: []gwmw.Hit{{Placeholder: p, Kind: "API_KEY", By: "rule", Len: 40}}}
	bodies := make([][]byte, 200)
	for i := range bodies {
		bodies[i] = maskedBody(p)
		bodies[i][1] = byte('a' + i%26) // each its own first block
		bodies[i][2] = byte('a' + i/26)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		body := bodies[i%len(bodies)]
		noteMasked(nil, "chat", h, sentOf(h, body), 0, "fake", "m1")
	}
}
