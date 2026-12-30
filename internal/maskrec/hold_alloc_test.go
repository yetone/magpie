package maskrec

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heldConversation is a request as an agent sends it on a later turn:
// some 200 KB of conversation and a 100 KB screenshot's base64, which
// doesn't compress.
func heldConversation() string {
	rnd := rand.New(rand.NewPCG(3, 4))
	raw := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(rnd.Uint32())
		}
		return b
	}
	var b strings.Builder
	b.WriteString(`{"model":"claude-sonnet-4-5","messages":[`)
	for i := 0; b.Len() < 200<<10; i++ {
		fmt.Fprintf(&b, `{"role":"user","content":"turn %d: read {{API_KEY_eeeeffff}} and %s"},`, i, hex.EncodeToString(raw(700)))
	}
	b.WriteString(`{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`)
	b.WriteString(base64.StdEncoding.EncodeToString(raw(75 << 10)))
	b.WriteString(`"}}]}`)
	return b.String()
}

func heldRecord(sent string) Record {
	return Record{What: "chat", N: 1, Sent: sent,
		Values: []Value{{Placeholder: "{{API_KEY_eeeeffff}}", Kind: "API_KEY", By: "rule", Len: 40}}}
}

// requests are n requests of conv's size, each sharing no block with
// another; turns are n next turns of conv. Built before they are held, so
// what is measured is Hold.
func requests(conv string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(`{"n":%d,`, i) + conv[1:]
	}
	return out
}

func turns(conv string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = conv + fmt.Sprintf(`,{"role":"user","content":"turn %d %s"}]}`, i, strings.Repeat("next ", 600))
	}
	return out
}

// A request held is compressed into blocks of its own size: what Hold
// allocates is about the frames it keeps, not the request again and
// room grown for each block (BenchmarkHoldSent).
func TestHoldAllocatesAboutWhatItKeeps(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	sandbox(t, now)
	conv := heldConversation()
	const n = 10
	reqs := requests(conv, n+1)
	Hold(heldRecord(reqs[n])) // the encoder made
	store.mu.Lock()
	first := store.sentSize.Size()
	store.mu.Unlock()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, r := range reqs[:n] {
		Hold(heldRecord(r))
	}
	runtime.ReadMemStats(&after)
	per := int((after.TotalAlloc - before.TotalAlloc) / n)
	if per > first+first/4+8<<10 {
		t.Fatalf("a %d-byte request held allocated %d bytes, keeping %d", len(conv), per, first)
	}
}

// BenchmarkHoldSent is what Hold allocates for a 300 KB request: "new"
// shares no block with one kept, "turn" is the next turn of a
// conversation kept. Twice keepSent of each, so the oldest is let go
// before it comes round again.
func BenchmarkHoldSent(b *testing.B) {
	conv := heldConversation()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name string
		reqs []string
	}{{"new", requests(conv, 2*keepSent)}, {"turn", turns(conv, 2*keepSent)}} {
		b.Run(c.name, func(b *testing.B) {
			sandbox(b, now)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				Hold(heldRecord(c.reqs[i%len(c.reqs)]))
			}
		})
	}
}
