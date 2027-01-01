package gateway

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The messages of a conversation read a piece at a time are known as they
// are read in one go, wherever it is cut, and nothing known of them points
// into the memory they were read in.
func TestFactsReadInPieces(t *testing.T) {
	seeds := uint64(60)
	if raceOn {
		seeds = 6
	}
	for proto, heads := range factsHeads {
		t.Run(string(proto), func(t *testing.T) {
			t.Parallel()
			var read, pieces int
			for seed := range seeds {
				g := newFactsGrown(proto, seed, seed%3 != 0)
				g.begin()
				for range 100 + g.r.IntN(400) {
					g.step()
				}
				talk, ok := factsTalkOf(proto, g.body(heads[int(seed)%len(heads)]))
				if !ok {
					continue
				}
				rest := elementsAfter(talk.list, 0)
				n, end := talk.cut(0, rest.els)
				if n == 0 {
					rest.done()
					continue
				}
				read++
				whole := talk
				want := whole.readOn(nil, rest.els[:n], end)
				for _, size := range []int{1, 300, 5000, 20000, end/2 - 1} {
					cut := talk
					for left := rest.els[:n]; ; {
						k, _ := cut.step(left, end, size)
						if k == 0 {
							break
						}
						// where a later request is read on from, no other place
						if !cut.replies(left[k-1]) || !cut.asks(left[k]) {
							t.Fatalf("seed %d, %d bytes at a time: cut between %.120s and %.120s", seed, size, left[k-1], left[k])
						}
						left = left[k:]
					}
					got := cut.readUpTo(nil, rest.els[:n], end, size)
					if cut.room != nil {
						pieces++
						clear(cut.room[:cap(cut.room)])
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("seed %d, %d bytes at a time: %+v, in one go %+v", seed, size, got, want)
					}
				}
				rest.done()
			}
			if read < int(seeds)/3 || pieces < read*3 {
				t.Fatalf("%d conversations read, %d times in pieces", read, pieces)
			}
		})
	}
}

// The first read of a long conversation makes no second copy of it.
func TestFactsFirstReadCopiesNoConversation(t *testing.T) {
	if raceOn {
		t.Skip("counts allocations")
	}
	for proto := range factsHeads {
		g, head := plainFacts(proto, 7, 1)
		for size := 0; size < 8*factsStep; {
			at := len(g.els)
			g.step()
			for _, el := range g.els[at:] {
				size += len(el)
			}
		}
		body := g.body(head)
		if off := holdBodyScoped(body, nil); off != nil {
			defer off()
		}
		want := wholeFacts(proto, body)
		if f, ok := factsSoFar(proto, body); !ok || f != want {
			t.Fatalf("%s: %+v (%v), whole %+v", proto, f, ok, want)
		}
		talk, _ := factsTalkOf(proto, body)
		rest := elementsAfter(talk.list, 0)
		n, end := talk.cut(0, rest.els)
		once := bytesAllocated(func() { c := talk; c.readOn(nil, rest.els[:n], end) })
		rest.done()
		first := bytesAllocated(func() {
			factsPast.forget()
			factsSoFar(proto, body)
		})
		t.Logf("%s: %d bytes allocated for a conversation of %d, %d when read at once", proto, first, len(body), once)
		if first+uint64(len(body))/2 > once {
			t.Errorf("%s: %d bytes allocated for a conversation of %d, %d when read at once: it was copied", proto, first, len(body), once)
		}
	}
}

// A Codex conversation's sealed reasoning is looked at where it lies: the
// whole conversation was copied for the first such item in it.
func TestFactsReadSealedReasoningWhereItLies(t *testing.T) {
	if raceOn {
		t.Skip("counts allocations")
	}
	var b strings.Builder
	b.WriteString(`{"model":"m","input":[{"type":"message","role":"user","content":"go on"}`)
	sealed := strings.Repeat("gAAAAABk", 1<<10)
	for range 100 {
		b.WriteString(`,{"type":"reasoning","summary":[],"encrypted_content":"` + sealed + `"}`)
	}
	b.WriteString(`]}`)
	body := []byte(b.String())
	read := func() {
		req, err := readRequest(provider.Responses, body, true, false)
		if err != nil || len(req.Messages) != 2 || len(req.Messages[1].Parts) != 100 {
			t.Fatalf("%+v, %v", req, err)
		}
	}
	if got := bytesAllocated(read); got > uint64(len(body))/2 {
		t.Errorf("%d bytes allocated for a conversation of %d", got, len(body))
	}
}
