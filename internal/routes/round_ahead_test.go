package routes

import "testing"

// Ahead counts what kept conversations charged past a key's share
// (MoveRound): a round left to pick stays within a request of it, and
// every request kept on one key runs that key further ahead, by its
// share of the others' weight, while a peeked pool reads the same.
func TestAhead(t *testing.T) {
	const pool = "ahead-test"
	t.Cleanup(func() { Forget(pool) })
	keys, weights, rests := []string{"a", "b", "c"}, []int{1, 1, 1}, []bool{false, false, false}
	for range 30 {
		Round(pool, keys, weights, rests)
	}
	for _, k := range keys {
		if n := Ahead(pool, k); n < -1 || n > 1 {
			t.Fatalf("%s ahead %v after a round left to pick", k, n)
		}
	}
	for range 30 {
		picked := keys[Round(pool, keys, weights, rests)]
		MoveRound(pool, picked, "a")
	}
	// 30 kept on a, a third of each its share: 20 over it
	if n := Ahead(pool, "a"); n < 19 || n > 21 {
		t.Fatalf("a ahead %v after 30 kept on it, want 20", n)
	}
	if n := Ahead(pool, "b"); n > -9 || n < -11 {
		t.Fatalf("b ahead %v, want -10", n)
	}
	if Ahead(Peek(pool), "a") != Ahead(pool, "a") {
		t.Fatalf("a peeked pool reads another round")
	}
	if Ahead("no-such-pool", "a") != 0 {
		t.Fatalf("a pool never routed is ahead")
	}
}
