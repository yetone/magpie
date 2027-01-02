package routes

import (
	"strings"
	"testing"
)

// A request that orders a pool a second time, over other seats, takes its
// turn there anew (Again): the first, over fewer seats, leaves no mark, so
// each seat gets its share and the pool moves on once a request.
func TestAgainTakesTheTurnAnew(t *testing.T) {
	for _, n := range []int{2, 3, 4, 5} {
		all := strings.Split("a b c d e", " ")[:n]
		seats := make([]Seat, n)
		ones, none := make([]int, n), make([]bool, n)
		for i, k := range all {
			seats[i], ones[i] = Seat{Key: k}, 10
		}
		t.Run("round", func(t *testing.T) {
			Forget()
			served := map[string]int{}
			for range 6 * n {
				Round("p", all[1:], ones[1:], none[1:])
				served[all[Round(Again("p"), all, ones, none)]]++
			}
			for _, k := range all {
				if served[k] != 6 {
					t.Errorf("of %d, %s picked %d times, want 6: %v", n, k, served[k], served)
				}
			}
		})
		t.Run("turn", func(t *testing.T) {
			Forget()
			served := map[string]int{}
			for range 6 * n {
				Rotate.Order("q", seats[1:])
				served[all[Rotate.Order(Again("q"), seats)[0]]]++
			}
			for _, k := range all {
				if served[k] != 6 {
					t.Errorf("of %d, %s first %d times, want 6: %v", n, k, served[k], served)
				}
			}
		})
	}
}

// With nothing picked before, or a pick that found every key resting, there
// is nothing to take back.
func TestAgainWithNothingToTakeBack(t *testing.T) {
	Forget()
	keys, ones := []string{"a", "b"}, []int{10, 10}
	up, down := []bool{false, false}, []bool{true, true}
	if got := Round(Again("p"), keys, ones, up); got != 0 {
		t.Fatalf("a pool not routed yet picked %d, want 0", got)
	}
	Round("p", keys, ones, down)
	if got := Round(Again("p"), keys, ones, up); got != 1 {
		t.Fatalf("after a and a pick of none it picked %d, want 1", got)
	}
}
