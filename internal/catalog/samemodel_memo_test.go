package catalog

import (
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
)

// TestSameModelHeldAsWorkedOut: an id SameModel answers from what it
// holds gets the answer it works out, the first time and after, for ids
// it spells anew and ids it doesn't, and while the memo empties when
// full.
func TestSameModelHeldAsWorkedOut(t *testing.T) {
	ids := []string{"gpt-5.4", "GPT-6 Sol", "claude-opus-5.5-20260801", "deepseek-v4p1", "anthropic/Claude-Sonnet-5",
		"  gpt_6__sol  ", "kimi-k2-0905", "gpt-4o-2024-08-06", "glm-5:free", "deepseek-v4-1-flash-261214",
		"accounts/fireworks/models/qwen3p5-235b", "vertex@20260801", "a b", "ÉCLAIR-1.2", "-5.4-", "x.y", "1.2.3", "", "p", "5p"}
	r := rand.New(rand.NewPCG(1, 2))
	const alpha = "aZ-_ .p59/@0"
	for range 20000 {
		b := make([]byte, 1+r.IntN(14))
		for i := range b {
			b[i] = alpha[r.IntN(len(alpha))]
		}
		ids = append(ids, string(b))
	}
	for round := range 3 {
		for _, id := range ids {
			k, d := sameModelDated(id)
			wk, wd := sameModelOf(id)
			if k != wk || d != wd {
				t.Fatalf("round %d %q: %q %q, worked out %q %q", round, id, k, d, wk, wd)
			}
		}
	}
	sameMemo.RLock()
	n := len(sameMemo.of)
	sameMemo.RUnlock()
	if n > sameMemoCap {
		t.Fatalf("memo holds %d, cap %d", n, sameMemoCap)
	}
}

// TestSameModelRespelledWithoutCopies: a model id SameModel spells anew
// (gpt-5.4 as gpt-5-4) costs no copy when it is asked again, as the
// catalog asks it of one model for each thing it looks up.
func TestSameModelRespelledWithoutCopies(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	for _, id := range []string{"gpt-5.4", "Claude-Opus-5.5", "GPT-6 Sol", "claude-sonnet-5"} {
		want := SameModel(id)
		if n := testing.AllocsPerRun(100, func() {
			if SameModel(id) != want {
				t.Fatal("answer changed")
			}
		}); n != 0 {
			t.Errorf("SameModel(%q): %v allocations, want none", id, n)
		}
	}
}

// TestSameModelHeldConcurrently: callers asking at once, while the memo
// fills and empties, each get the answer worked out (run with -race).
func TestSameModelHeldConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 3000 {
				id := fmt.Sprintf("Model-%d.%d", g, i%(sameMemoCap/2))
				if k, _ := sameModelDated(id); k != SameModel(id) || k != fmt.Sprintf("model-%d-%d", g, i%(sameMemoCap/2)) {
					t.Errorf("%q: %q", id, k)
					return
				}
			}
		}()
	}
	wg.Wait()
}
