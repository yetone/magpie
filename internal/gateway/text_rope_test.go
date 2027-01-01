package gateway

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestTextRopeIsWhatWasWritten: writes of every size, the text taken
// between them, come out as a strings.Builder gives them, and text taken
// early never changes, whatever is written after.
func TestTextRopeIsWhatWasWritten(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		var r textRope
		var want strings.Builder
		var taken []string
		var was []string
		for range rng.IntN(60) {
			n := []int{0, 1, 7, 255, 256, 257, 4000, 16 << 10, 40 << 10}[rng.IntN(9)]
			s := strings.Repeat(string(rune('a'+rng.IntN(26))), rng.IntN(n+1))
			r.WriteString(s)
			want.WriteString(s)
			if rng.IntN(4) == 0 {
				taken = append(taken, r.String())
				was = append(was, want.String())
			}
			if r.Len() != want.Len() {
				t.Fatalf("Len %d, want %d", r.Len(), want.Len())
			}
		}
		if r.String() != want.String() {
			t.Fatalf("%d bytes differ at %d", r.Len(), firstDiff(r.String(), want.String()))
		}
		for i := range taken {
			if taken[i] != was[i] {
				t.Fatalf("text taken early changed at byte %d", firstDiff(taken[i], was[i]))
			}
		}
		r.Reset()
		if r.String() != "" || r.Len() != 0 {
			t.Fatal("not empty after Reset")
		}
	}
}

// TestTextRopeAllocatesTheText: a reply's 44 KB of text in its deltas
// allocates little more than the text, and taking it whole once its size
// again, and taking it again nothing; a strings.Builder allocated ~177
// KB.
func TestTextRopeAllocatesTheText(t *testing.T) {
	delta := "word 1234 of the reply, "
	const deltas = 2000
	n := allocBytes(func() {
		var r textRope
		for range deltas {
			r.WriteString(delta)
		}
		_ = r.String()
	})
	text := uint64(len(delta) * deltas)
	if n > text*5/2 && !raceOn {
		t.Errorf("%d bytes allocated for %d of text, want at most %d", n, text, text*5/2)
	}
	var r textRope
	for range deltas {
		r.WriteString(delta)
	}
	_ = r.String()
	if n := testenv.AllocsPerRun(20, func() { _ = r.String() }); n != 0 && !raceOn {
		t.Errorf("text taken again: %.0f allocations, want 0", n)
	}
	n = allocBytes(func() {
		var r textRope
		for range deltas {
			r.WriteString(delta)
		}
	})
	if n > text*5/4 && !raceOn {
		t.Errorf("gathered only: %d bytes allocated for %d of text, want at most %d", n, text, text*5/4)
	}
}
