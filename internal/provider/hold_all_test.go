package provider

import (
	"slices"
	"testing"
)

// HeldAll builds what isn't held in one call, and what it built is held
// for Held as Held's own builds are: DetectedIn's looks, made together,
// are what an agent's Detected then gives.
func TestHeldAllBuildsTheMissesTogether(t *testing.T) {
	var calls [][]int
	vals := map[string]int{"a": 10, "b": 20, "c": 30}
	keys := []string{"t-all-a", "t-all-b", "t-all-c", "t-all-b"}
	build := func(miss []int) []int {
		calls = append(calls, slices.Clone(miss))
		out := make([]int, len(miss))
		for j, i := range miss {
			out[j] = vals[keys[i][len("t-all-"):]]
		}
		return out
	}
	want := []int{10, 20, 30, 20}

	release := Hold()
	defer release()
	heldOf("t-all-a", func() int { return 10 })
	if got := HeldAll(keys, build); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if len(calls) != 1 || !slices.Equal(calls[0], []int{1, 2, 3}) {
		t.Fatalf("built %v, want once, of the three not held ([1 2 3])", calls)
	}
	if v := heldOf("t-all-c", func() int { t.Fatal("c built again by Held"); return 0 }); v != 30 {
		t.Fatalf("Held gave %d for c, want HeldAll's 30", v)
	}
	if got := HeldAll(keys, build); !slices.Equal(got, want) || len(calls) != 1 {
		t.Fatalf("held: got %v and built %v, want %v built once", got, calls, want)
	}
	Changed()
	if got := HeldAll(keys, build); !slices.Equal(got, want) || len(calls) != 2 || !slices.Equal(calls[1], []int{0, 1, 2, 3}) {
		t.Fatalf("after a write: got %v and built %v, want %v and every key built again", got, calls, want)
	}
	release()
	if got := HeldAll(keys, build); !slices.Equal(got, want) || len(calls) != 3 || len(calls[2]) != 4 {
		t.Fatalf("not held: got %v and built %v, want %v and every key built", got, calls, want)
	}
	if len(heldFlight) != 0 {
		t.Fatalf("%d builds left in flight", len(heldFlight))
	}
}
