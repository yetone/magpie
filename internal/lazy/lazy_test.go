package lazy

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

var asked int

func answer() map[string]bool { asked++; return map[string]bool{"a": true} }

// TestValueAsksOnce: f runs on the first call only, its answer kept for
// every later one, and not at all when nothing asks.
func TestValueAsksOnce(t *testing.T) {
	asked = 0
	v := Value(answer)
	if asked != 0 {
		t.Fatalf("asked %d times before a call", asked)
	}
	for range 3 {
		if !v()["a"] {
			t.Fatal("lost the answer")
		}
	}
	if asked != 1 {
		t.Fatalf("asked %d times, want 1", asked)
	}
	var zero int
	n := Value(func() int { zero++; return 0 })
	_ = n
	if zero != 0 {
		t.Fatal("asked with no call")
	}
}

// count stands for a caller that hands its lazy value on, as roomIn and
// CodexTiersWith are handed one.
//
//go:noinline
func count(get func() int, n int) int {
	s := 0
	for range n {
		s += get()
	}
	return s
}

// TestValueStaysOnTheStack is the reason for the package: a caller that
// keeps its value to itself, or hands it to a function that doesn't keep
// it, makes no heap allocation for it. Each sync.OnceValue made two, for
// every list of models and every request's candidates.
func TestValueStaysOnTheStack(t *testing.T) {
	if raceOn {
		t.Skip("the race detector's instrumentation allocates")
	}
	k := 7
	if n := testenv.AllocsPerRun(200, func() {
		v := Value(func() int { return k })
		if v()+v() != 14 || count(v, 3) != 21 {
			t.Fatal("wrong answer")
		}
	}); n != 0 {
		t.Fatalf("%v allocations a use, want 0", n)
	}
}
