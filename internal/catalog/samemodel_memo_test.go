package catalog

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/testenv"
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
	if n := sameMemoLen(); n > sameMemoCap {
		t.Fatalf("memo holds %d, cap %d", n, sameMemoCap)
	}
	for i := range sameShards {
		s := &sameShards[i]
		s.mu.RLock()
		sn := len(s.of)
		s.mu.RUnlock()
		if sn > sameShardCap {
			t.Fatalf("shard %d holds %d, cap %d", i, sn, sameShardCap)
		}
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
		if n := testenv.AllocsPerRun(100, func() {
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

// #10938: a multi-provider working set exceeding the old 2,048 cap (e.g.
// 5,000+ spelledAnew() model IDs) stays resident across all 64 shards without
// full-map wipes, and heavy concurrent churn beyond sameMemoCap stays bounded
// with zero allocations on steady-state hits.
func TestSameModelLargeWorkingSetNoThrash(t *testing.T) {
	const workingSet = 6000
	ids := make([]string, workingSet)
	want := make([]string, workingSet)
	for i := range ids {
		ids[i] = fmt.Sprintf("Vendor%d/Model-%d.%d", i%17, i, i%9)
		want[i], _ = sameModelOf(ids[i])
	}
	// Warm the 6,000-model working set (larger than the reporter's 4,897)
	for i, id := range ids {
		if k, _ := sameModelDated(id); k != want[i] {
			t.Fatalf("warm %q: got %q, want %q", id, k, want[i])
		}
	}
	// Every entry in the 6,000-model working set should remain cached. The
	// cache is asked itself: testing.AllocsPerRun counts every goroutine's
	// allocations, and on a busy machine another's read as a miss here.
	misses := 0
	for i, id := range ids {
		s := &sameShards[sameShardIndex(id)]
		s.mu.RLock()
		e, ok := s.of[id]
		s.mu.RUnlock()
		if !ok || e.k != want[i] {
			misses++
		}
	}
	// 6000/64 ≈ 94 a shard, well under its cap: none is put out
	if misses > 0 {
		t.Fatalf("working set of %d models had %d cache misses after warming", workingSet, misses)
	}
	// and a hit allocates nothing: a miss anywhere is thousands over a round
	if !raceOn {
		if n := testenv.AllocsPerRun(3, func() {
			for i, id := range ids {
				if k := SameModel(id); k != want[i] {
					t.Fatalf("hit %q: got %q, want %q", id, k, want[i])
				}
			}
		}); n > workingSet/10 {
			t.Errorf("a round of %d hits allocated %.0f times", workingSet, n)
		}
	}
	// Concurrent miss storm well past sameMemoCap (24,000 unique IDs across 16 goroutines)
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 1500 {
				id := fmt.Sprintf("Storm-%d/Model_%d.%d", g, i, (g+i)%10)
				k, _ := sameModelDated(id)
				wk, _ := sameModelOf(id)
				if k != wk {
					t.Errorf("storm %q: got %q, want %q", id, k, wk)
					return
				}
			}
		}()
	}
	wg.Wait()
	if n := sameMemoLen(); n > sameMemoCap {
		t.Fatalf("memo holds %d after storm, cap %d", n, sameMemoCap)
	}
}

func BenchmarkSameModelLargeWorkingSetParallel(b *testing.B) {
	const workingSet = 5000
	ids := make([]string, workingSet)
	for i := range ids {
		ids[i] = fmt.Sprintf("Relay%d/Claude-Sonnet-%d.%d", i%13, i, i%7)
	}
	for _, id := range ids {
		SameModel(id)
	}
	b.ResetTimer()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			_ = SameModel(ids[i%workingSet])
			i++
		}
	})
}

// The memo takes room as ids come: each shard made room for all it may
// hold with its first id, 1.6 MB for the few hundred a magpie asks. An
// id kept is one string, its answer's two in it.
func TestSameModelMemoGrowsWithItsIds(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	for i := range sameShards {
		s := &sameShards[i]
		s.mu.Lock()
		s.of, s.ring, s.hand = nil, [sameShardCap]string{}, 0
		s.mu.Unlock()
	}
	ids := make([]string, 400)
	for i := range ids {
		ids[i] = fmt.Sprintf("Model-%d.%d-2026%02d%02d", i, i%7, 1+i%12, 1+i%28)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.GC() // what the first one's pools and finalizers held
	runtime.ReadMemStats(&before)
	for _, id := range ids {
		sameModelDated(id)
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	kept, objects := int64(after.HeapAlloc)-int64(before.HeapAlloc), int64(after.HeapObjects)-int64(before.HeapObjects)
	t.Logf("%d ids kept in %d bytes, %d objects", sameMemoLen(), kept, objects)
	if n := sameMemoLen(); n != len(ids) {
		t.Fatalf("%d ids kept, want %d", n, len(ids))
	}
	if kept < 10<<10 || kept > 256<<10 {
		t.Errorf("%d bytes kept, want 10 to 256 KB", kept)
	}
	for _, id := range ids {
		k, d := sameModelDated(id)
		wk, wd := sameModelOf(id)
		if k != wk || d != wd || d == "" {
			t.Fatalf("%s is %q %q, want %q %q", id, k, d, wk, wd)
		}
		// side by side after the id they are of, in one string
		s := &sameShards[sameShardIndex(id)]
		s.mu.RLock()
		for key, e := range s.of {
			if key == id && (unsafe.Add(unsafe.Pointer(unsafe.StringData(key)), len(key)) != unsafe.Pointer(unsafe.StringData(e.k)) || unsafe.Add(unsafe.Pointer(unsafe.StringData(e.k)), len(e.k)) != unsafe.Pointer(unsafe.StringData(e.date))) {
				t.Fatalf("%s and its answer are strings apart", id)
			}
		}
		s.mu.RUnlock()
	}
}
