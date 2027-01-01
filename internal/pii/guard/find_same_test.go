package guard

import (
	"math"
	"math/rand"
	randv2 "math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/pii/guard/coreml"
	"github.com/yetone/magpie/internal/pii/guard/levelzero"
	"github.com/yetone/magpie/internal/testenv"
)

// refFind is Find as it was, everything it works in made for the text:
// every window's scores by logits first, then each token's label.
func refFind(tk *tokenizer, text string, logits func(ids []int) []float32) []Span {
	toks := tk.refEncode(text)
	n := len(toks)
	if n == 0 {
		return nil
	}
	var starts []int
	for start := 0; ; start += window - overlap {
		starts = append(starts, start)
		if start+window >= n {
			break
		}
	}
	lgs := make([][]float32, len(starts))
	for w, start := range starts {
		ids := []int{0}
		for _, t := range toks[start:min(start+window, n)] {
			ids = append(ids, t.id)
		}
		lgs[w] = logits(append(ids, 2))
	}
	lab := make([]int, n)
	prob := make([]float64, n)
	margin := make([]int, n)
	for i := range margin {
		margin[i] = -1
	}
	k := len(labels)
	for w, start := range starts {
		end := min(start+window, n)
		lg := lgs[w]
		for i := 0; i < end-start; i++ {
			j := start + i
			mg := min(i, end-start-1-i)
			if mg <= margin[j] {
				continue
			}
			row := lg[(i+1)*k : (i+2)*k]
			best, mx := 0, row[0]
			for c, v := range row {
				if v > mx {
					best, mx = c, v
				}
			}
			var sum float64
			for _, v := range row {
				sum += math.Exp(float64(v - mx))
			}
			margin[j], lab[j], prob[j] = mg, best, 1/sum
		}
	}
	return decode(toks, lab, prob)
}

// findNet is an encoder of random weights whose embeddings have a row for
// each of tk's pieces.
func findNet(t testing.TB, tk *tokenizer) *net {
	nt, emb := randNet(t), fakeNet()
	r := rand.New(rand.NewSource(3))
	nt.labels = len(labels)
	nt.cls, nt.clsBias = *randMat(randv2.New(randv2.NewPCG(1, 4)), hidden, nt.labels), make([]float32, nt.labels)
	nt.word = make([]uint8, len(tk.scores)*hidden)
	for i := range nt.word {
		nt.word[i] = uint8(r.Intn(256))
	}
	nt.wordScale, nt.wordZP, nt.pos, nt.typ, nt.posIDs = emb.wordScale, emb.wordZP, emb.pos, emb.typ, emb.posIDs
	nt.embLNw, nt.embLNb = emb.embLNw, emb.embLNb
	fillMats(filepath.Join(t.TempDir(), "net"), nt.mats())
	return nt
}

// rowLogits is a run that is none: each row's scores are its first
// embeddings, a masked row's garbage.
func rowLogits(out, x, mask []float32, s, h, k int) error {
	for t := range s {
		for c := range k {
			out[t*k+c] = 4 * x[t*h+c]
			if mask[t] != 0 {
				out[t*k+c] = float32(math.NaN())
			}
		}
	}
	return nil
}

// Find gives what it gave when it made all it works in for each text,
// however long the text before was, on each way it reads: a run's windows
// one after another, bert.go's at once.
func TestFindSame(t *testing.T) {
	tk := madeTokenizer()
	nt := findNet(t, tk)
	t.Cleanup(func() { coremlRead, npuRead = coremlLogits, npuLogits })
	coremlRead = func(_ *coreml.Model, nt *net, ids []int, to []float32) ([]float32, error) {
		return windowLogits(rowLogits, nt, ids, to)
	}
	npuRead = func(_ *levelzero.Model, nt *net, ids []int, to []float32) ([]float32, error) {
		return windowLogits(rowLogits, nt, ids, to)
	}
	byRun := func(least int) func(ids []int) []float32 {
		return func(ids []int) []float32 {
			if len(ids) < least {
				return nt.logits(ids, 1)
			}
			out := make([]float32, maxPos*nt.labels)
			mask := make([]float32, maxPos)
			_ = rowLogits(out, nt.embed(ids, maxPos), mask, maxPos, hidden, nt.labels)
			return out
		}
	}
	r := rand.New(rand.NewSource(5))
	texts := []string{"", " ", "a", mixedText(r, 1200), "the password: 4", mixedText(r, 300), mixedText(r, 6), mixedText(r, 700), mixedText(r, 30)}
	for _, way := range []struct {
		name   string
		m      *Model
		logits func(ids []int) []float32
	}{
		{"CoreML", &Model{tok: tk, net: nt, ml: new(coreml.Model)}, byRun(coremlMin)},
		{"NPU", &Model{tok: tk, net: nt, npu: new(levelzero.Model)}, byRun(npuMin)},
		{"CPU", &Model{tok: tk, net: nt}, func(ids []int) []float32 { return nt.logits(ids, 1) }},
	} {
		t.Run(way.name, func(t *testing.T) {
			some := 0
			for i, text := range texts {
				want, got := refFind(tk, text, way.logits), way.m.Find(text)
				if !slices.Equal(got, want) {
					t.Fatalf("text %d, %d bytes:\n got %v\nwant %v", i, len(text), got, want)
				}
				some += len(got)
			}
			if some == 0 {
				t.Error("nothing was found in any")
			}
		})
	}
}

// A Find on the GPU or an NPU works in what the last one did: what it
// makes is its answer. Made for each, a text of 4 KB was ~800 KB of it.
func TestFindNoGarbage(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	tk := madeTokenizer()
	m := &Model{tok: tk, net: findNet(t, tk), ml: new(coreml.Model)}
	t.Cleanup(func() { coremlRead = coremlLogits })
	coremlRead = func(_ *coreml.Model, nt *net, ids []int, to []float32) ([]float32, error) {
		return windowLogits(func(out, _, _ []float32, _, _, k int) error {
			clear(out)
			for i := range out {
				if i%k == 0 {
					out[i] = 9 // the label of nothing
				}
			}
			return nil
		}, nt, ids, to)
	}
	text := strings.Repeat("the password: 北京市，│ 4 é ", 120)
	if n := len(tk.encode(text)); n < 2*window {
		t.Fatalf("%d tokens are no more than two windows", n)
	}
	m.Find(text)
	if a := testenv.AllocsPerRun(20, func() {
		if got := m.Find(text); len(got) != 0 {
			t.Errorf("found %v", got)
		}
	}); a > 2 {
		t.Errorf("%v allocations a text", a)
	}
}

// A text that fills a window is read in one run, and a longer one in runs
// that overlap up to its end.
func TestWindows(t *testing.T) {
	step := window - overlap
	for n, want := range map[int][]int{
		1: {0}, window: {0}, window + 1: {0, step}, window + step: {0, step}, window + step + 1: {0, step, 2 * step},
	} {
		if got := slices.Collect(windows(n)); !slices.Equal(got, want) {
			t.Errorf("%d tokens are read from %v, want %v", n, got, want)
		}
	}
}
