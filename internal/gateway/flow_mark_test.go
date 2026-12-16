package gateway

import (
	"math/rand/v2"
	"testing"
	"time"
	"unsafe"
)

// TestFlowMarksAMillisecondEach: content that comes within one millisecond
// is one mark, holding the bytes come by its end, and a mark is 8 bytes; a
// mark a write, of a Duration and an int, held ~138 KB a long reply.
func TestFlowMarksAMillisecondEach(t *testing.T) {
	var f firstToken
	for _, at := range []time.Duration{1100 * time.Microsecond, 1200 * time.Microsecond, 1999 * time.Microsecond, 2 * time.Millisecond, 2500 * time.Microsecond, 7 * time.Millisecond} {
		f.mark(at, 10)
	}
	want := []flowMark{{ms: 1, sum: 30}, {ms: 2, sum: 50}, {ms: 7, sum: 60}}
	if len(f.flow) != len(want) {
		t.Fatalf("marks %v, want %v", f.flow, want)
	}
	for i := range want {
		if f.flow[i] != want[i] {
			t.Fatalf("marks %v, want %v", f.flow, want)
		}
	}
	if n := unsafe.Sizeof(flowMark{}); n != 8 {
		t.Errorf("a mark is %d bytes, want 8", n)
	}
}

// flowMsWas is flowMs as it was, over a mark a write at the write's own
// nanosecond.
func flowMsWas(at []time.Duration, n []int, from int64) int64 {
	type mark struct {
		at  time.Duration
		sum int
	}
	var flow []mark
	sum := 0
	for i := range at {
		sum += n[i]
		if k := len(flow); k > 0 && flow[k-1].at == at[i] {
			flow[k-1].sum = sum
			continue
		}
		flow = append(flow, mark{at[i], sum})
	}
	if from <= 0 || len(flow) == 0 {
		return 0
	}
	base := 0
	for _, m := range flow {
		if m.at.Milliseconds() >= from {
			break
		}
		base = m.sum
	}
	total := sum - base
	if total <= 0 {
		return 0
	}
	pick := func(share int) time.Duration {
		for _, m := range flow {
			if (m.sum-base)*100 >= total*share && m.at.Milliseconds() >= from {
				return m.at
			}
		}
		return flow[len(flow)-1].at
	}
	return max((pick(90)-pick(10)).Milliseconds()*10/8, 1)
}

// TestFlowMsAsBefore: a reply's flow, told from marks a millisecond each,
// is what it was from a mark a write, but for the millisecond each of its
// window's two ends is now read to (at most 2 ms after the 10/8): steady,
// bursty and sparse replies, from every start.
func TestFlowMsAsBefore(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	told, wide := 0, 0
	for range 20000 {
		var f firstToken
		var at []time.Duration
		var n []int
		d := time.Duration(rng.IntN(3000)) * time.Microsecond
		gap := []int{20, 300, 1500, 40000}[rng.IntN(4)]
		for range rng.IntN(400) + 1 {
			d += time.Duration(rng.IntN(gap)+1) * time.Microsecond
			if rng.IntN(50) == 0 {
				d += time.Duration(rng.IntN(2000)) * time.Millisecond // a pause, then a burst
			}
			k := rng.IntN(300) + 1
			at, n = append(at, d), append(n, k)
			f.mark(d, k)
		}
		from := int64(rng.IntN(int(d.Milliseconds()) + 2))
		got, was := f.flowMs(from), flowMsWas(at, n, from)
		if got != was {
			// the window's ends, each read to its millisecond, move it by
			// at most one, scaled by 10/8
			if got < was-2 || got > was+2 {
				t.Fatalf("from %d over %d writes: flow %d ms, was %d", from, len(at), got, was)
			}
			wide++
		}
		if was > 1 {
			told++
		}
	}
	if told < 5000 || wide == 0 || wide == told {
		t.Fatalf("%d flows told, %d a millisecond apart: the flow is not tested", told, wide)
	}
}
