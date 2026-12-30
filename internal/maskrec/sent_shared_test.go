package maskrec

import (
	"encoding/hex"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/textkeep"
)

// sentBlock is the size textkeep cuts a request into.
const sentBlock = 32 << 10

// A conversation's requests each repeat the one before with a turn added:
// memory keeps what they share once, so the latest keepSent of a long
// conversation take about two requests' room, not keepSent of them, and
// each comes back whole.
func TestSentSharesWhatRequestsRepeat(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	sandbox(t, now)
	rnd := rand.New(rand.NewPCG(1, 2))
	turn := func(n int) string {
		b := make([]byte, n/2)
		for i := range b {
			b[i] = byte(rnd.Uint32())
		}
		return hex.EncodeToString(b) // compresses to about half
	}
	const p = "{{API_KEY_eeeeffff}}"
	var conv strings.Builder
	conv.WriteString(`{"messages":[` + turn(600<<10))
	var bodies []string
	var keys []int64
	for i := range 40 {
		conv.WriteString(`,{"role":"user","content":"` + p + turn(3000+i*97) + `"}`)
		body := conv.String() + `],"system":"you help","stream":true}`
		r := Add(Record{Time: now, What: "chat", N: 1, Sent: body,
			Values: []Value{{Placeholder: p, Kind: "API_KEY", By: "rule", Len: 40}}})
		bodies, keys = append(bodies, body), append(keys, r.Key)
	}
	store.mu.Lock()
	stored := store.sentSize.Size()
	store.mu.Unlock()
	last := len(bodies[len(bodies)-1])
	// one frame each would be ~40 × half a request, 14 MB; shared, the
	// start once and each request's last block or two of its own
	if stored > 2*last {
		t.Fatalf("40 requests of up to %d bytes, sharing their start, kept in %d bytes", last, stored)
	}
	for i, k := range keys {
		if got, ok := SentOf(k); !ok || got != bodies[i] {
			t.Fatalf("request %d: %d bytes back, %v; want %d", i, len(got), ok, len(bodies[i]))
		}
	}
}

// Requests that share no start share no block, even when a block of each
// is the same text: what comes back is each one's own. A request whose
// length is a whole number of blocks comes back too.
func TestSentSharesOnlyTheSameStart(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	sandbox(t, now)
	same := strings.Repeat("y", sentBlock)
	a := strings.Repeat("a", sentBlock) + same + "end a"
	b := strings.Repeat("b", sentBlock) + same + "end b"
	whole := strings.Repeat("c", 3*sentBlock)
	var keys []int64
	for _, body := range []string{a, b, whole} {
		keys = append(keys, Add(Record{Time: now, What: "chat", N: 1, Sent: body}).Key)
	}
	for i, want := range []string{a, b, whole} {
		if got, ok := SentOf(keys[i]); !ok || got != want {
			t.Fatalf("request %d: %d bytes back, %v; want %d", i, len(got), ok, len(want))
		}
	}
	store.mu.Lock()
	n := store.sentSize.Blocks()
	store.mu.Unlock()
	if n != 2+2+3 {
		t.Fatalf("%d blocks kept, want 7: none shared between different starts", n)
	}
}

// A block goes once the last request that has it goes; Clear lets every
// one go.
func TestSentBlocksGoWithTheirRequests(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	sandbox(t, now)
	start := strings.Repeat("s", 2*sentBlock)
	first := Add(Record{Time: now, What: "chat", N: 1, Sent: start + "one"})
	for i := range keepSent {
		// each its own start: none shares first's blocks
		Add(Record{Time: now, What: "chat", N: 1, Sent: strings.Repeat(string(rune('A'+i%26)), sentBlock) + "x"})
	}
	if _, ok := SentOf(first.Key); ok {
		t.Fatal("the oldest body outlived keepSent")
	}
	store.mu.Lock()
	n := store.sentSize.Blocks()
	var again textkeep.Tally
	for _, k := range store.sent {
		again.Add(k.text)
	}
	sum := again.Size()
	stored := store.sentSize.Size()
	store.mu.Unlock()
	// 26 distinct starts, shared by the 100 kept; first's two blocks gone
	if n != 26 {
		t.Fatalf("%d blocks kept, want 26", n)
	}
	if sum != stored {
		t.Fatalf("sentBytes %d, the blocks and tails kept take %d", stored, sum)
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	n, stored = store.sentSize.Blocks(), store.sentSize.Size()
	store.mu.Unlock()
	if n != 0 || stored != 0 {
		t.Fatalf("after Clear: %d blocks, %d bytes", n, stored)
	}
}
