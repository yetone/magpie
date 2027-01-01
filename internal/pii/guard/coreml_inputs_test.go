package guard

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// fakeNet is a net with random embeddings over a small vocabulary: all
// embed reads.
func fakeNet() *net {
	r := rand.New(rand.NewPCG(1, 2))
	const vocab = 64
	nt := &net{
		word:      make([]uint8, vocab*hidden),
		wordScale: make([]float32, hidden),
		wordZP:    make([]int32, hidden),
		pos:       make([]float32, (maxPos+2)*hidden),
		typ:       make([]float32, hidden),
		posIDs:    make([]int64, maxPos),
		embLNw:    make([]float32, hidden),
		embLNb:    make([]float32, hidden),
	}
	for i := range nt.word {
		nt.word[i] = uint8(r.IntN(256))
	}
	for i := range hidden {
		nt.wordScale[i], nt.wordZP[i] = r.Float32()/64, int32(r.IntN(256))
		nt.typ[i], nt.embLNw[i], nt.embLNb[i] = r.Float32(), 1+r.Float32(), r.Float32()-.5
	}
	for i := range nt.pos {
		nt.pos[i] = r.Float32() - .5
	}
	for t := range nt.posIDs {
		nt.posIDs[t] = int64(t + 2)
	}
	return nt
}

// A run's inputs from a kept buffer are the ones made afresh, whatever
// ran in it before: a longer text's rows past this one's are zero again
// and masked, a shorter one's unmasked.
func TestCoreMLInputsKeptAsFresh(t *testing.T) {
	nt := fakeNet()
	ids := func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = (i*7 + n) % 64
		}
		return out
	}
	for _, n := range []int{300, 5, maxPos, 1, 40, 41, 2, maxPos - 1} {
		in := windowInputs(nt, ids(n))
		want := nt.embed(ids(n), maxPos)
		mask := make([]float32, maxPos)
		for t := n; t < maxPos; t++ {
			mask[t] = -1e4
		}
		if !slices.Equal(in.x, want) {
			t.Fatalf("%d tokens: embeddings differ from fresh ones", n)
		}
		if !slices.Equal(in.mask, mask) {
			t.Fatalf("%d tokens: mask differs from a fresh one", n)
		}
		// as coremlLogits does: back on the shelf as Run returns
		windowIns.Put(in)
	}
}

// A run's inputs are not made again for each run: a window's embeddings
// were 768 KB each, however short the text.
func TestCoreMLInputsNotMadePerRun(t *testing.T) {
	if raceOn {
		t.Skip("under -race the allocations are the detector's too")
	}
	nt := fakeNet()
	ids := []int{0, 5, 9, 2}
	windowIns.Put(windowInputs(nt, ids))
	if a := testenv.AllocsPerRun(50, func() { windowIns.Put(windowInputs(nt, ids)) }); a >= 1 {
		t.Fatalf("%.2f allocations a run", a)
	}
}

func BenchmarkCoreMLInputs(b *testing.B) {
	nt := fakeNet()
	for _, n := range []int{24, 512} {
		ids := make([]int, n)
		for i := range ids {
			ids[i] = i % 64
		}
		b.Run(map[int]string{24: "short", 512: "window"}[n], func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				windowIns.Put(windowInputs(nt, ids))
			}
		})
	}
}
