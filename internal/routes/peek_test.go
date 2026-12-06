package routes

import (
	"slices"
	"testing"
)

// A group editor's preview (humorce on Discord) asks a pool's order by
// Peek: it is the order a request would get now, and it moves nothing —
// Rotate's turn, Round's credits, the seat Drain is on, Fastest's probe
// count — so the next request's order is the one the preview showed.
func TestPeekMovesNothing(t *testing.T) {
	Forget()
	t.Cleanup(func() { Forget() })
	seats := []Seat{{Key: "a", Known: true}, {Key: "b", Known: true}, {Key: "c", Known: true}}

	// Rotate: peeking again and again shows the same start, the request
	// after them starts there
	Apply(Rotate, "rot", seats)
	for range 4 {
		if got := Apply(Rotate, Peek("rot"), seats); !slices.Equal(got, []int{1, 2, 0}) {
			t.Fatalf("rotate peek: %v", got)
		}
	}
	if got := Apply(Rotate, "rot", seats); !slices.Equal(got, []int{1, 2, 0}) {
		t.Fatalf("rotate after peeks: %v, want the turn the peek showed", got)
	}

	// Round: a peek picks as the next real pick does, and charges nothing
	keys, w, rests := []string{"a", "b"}, []int{1, 3}, []bool{false, false}
	var real []int
	for range 4 {
		peek := Round(Peek("wr"), keys, w, rests)
		if again := Round(Peek("wr"), keys, w, rests); again != peek {
			t.Fatalf("round: a peek moved the round (%d then %d)", peek, again)
		}
		got := Round("wr", keys, w, rests)
		if got != peek {
			t.Fatalf("round: peek %d, then the real pick %d", peek, got)
		}
		real = append(real, got)
	}
	if !slices.Equal(real, []int{1, 0, 1, 1}) {
		t.Fatalf("round 1:3 over 4: %v", real)
	}

	// Drain: a peek with the first used up shows the next, and doesn't go
	// on to it — with the first renewed the pool still starts at it
	spent := slices.Clone(seats)
	spent[0].Used = 100
	if got := Apply(Drain, Peek("dr"), spent); got[0] != 1 {
		t.Fatalf("drain peek: %v", got)
	}
	if got := Apply(Drain, "dr", seats); got[0] != 0 {
		t.Fatalf("drain after a peek: %v, want the pool where it was", got)
	}

	// Fastest: peeks don't count toward the probe of the unmeasured seat
	timed := []Seat{{Key: "a", TTFT: 1}, {Key: "b"}}
	for range ProbeEvery * 2 {
		if got := Apply(Fastest, Peek("fa"), timed); got[0] != 0 {
			t.Fatalf("fastest peek probed: %v", got)
		}
	}
	for i := 1; i < ProbeEvery; i++ {
		if got := Apply(Fastest, "fa", timed); got[0] != 0 {
			t.Fatalf("fastest request %d probed early: %v", i, got)
		}
	}
	if got := Apply(Fastest, "fa", timed); got[0] != 1 {
		t.Fatalf("fastest request %d: %v, want the probe", ProbeEvery, got)
	}
}
