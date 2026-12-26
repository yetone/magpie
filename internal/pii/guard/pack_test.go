package guard

import (
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// mulGo and quantGo are mulFast and quantFast in Go, for the layout's
// tests on a CPU without them.
func mulGo(a []int16, k int, w []int8, sums, zp []int32, f, out []float32, n int) {
	for r := range mulRows {
		for c := range packCols {
			var v int32
			for i := range k {
				v += int32(a[r*k+i]) * int32(w[i/4*4*packCols+c*4+i%4])
			}
			out[r*n+c] = float32(v-zp[c]*sums[r]) * f[c]
		}
	}
}

func quantGo(x []float32, scale float32, zp int32, a []int16) (sum int32) {
	for i, v := range x {
		q := int32(math.RoundToEven(float64(v/scale))) + zp
		a[i] = int16(min(255, max(0, q)) - zp)
		sum += int32(a[i])
	}
	return sum
}

// kernels runs f with the products of a packed matrix in Go, and with
// this CPU's, where it has them; plain runs f with none of the kernels a
// CPU may lack.
func kernels(t *testing.T, f func(t *testing.T)) {
	mul, qu := mulFast, quantFast
	defer func() { mulFast, quantFast = mul, qu }()
	mulFast, quantFast = mulGo, quantGo
	t.Run("go", f)
	if mul != nil {
		mulFast, quantFast = mul, qu
		t.Run("cpu", f)
	}
}

func plain(f func()) {
	a, b, c, d, e := mulFast, quantFast, rangeFast, scaleFast, addFast
	m, x, g := mixFast, expSubFast, geluFast
	defer func() {
		mulFast, quantFast, rangeFast, scaleFast, addFast = a, b, c, d, e
		mixFast, expSubFast, geluFast = m, x, g
	}()
	mulFast, quantFast, rangeFast, scaleFast, addFast = nil, nil, nil, nil, nil
	mixFast, expSubFast, geluFast = nil, nil, nil
	f()
}

func sameBits(t *testing.T, what string, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d values, want %d", what, len(got), len(want))
	}
	for i := range got {
		if math.Float32bits(got[i]) != math.Float32bits(want[i]) {
			t.Fatalf("%s [%d]: %v (%#x), want %v (%#x)", what, i, got[i], math.Float32bits(got[i]), want[i], math.Float32bits(want[i]))
		}
	}
}

// randMat is a matrix of columns of k random weights, its parts ns wide,
// the extremes among them.
func randMat(r *rand.Rand, k int, ns ...int) *qmat {
	m := &qmat{k: k}
	for _, n := range ns {
		p := make([]byte, k*n)
		for i := range p {
			p[i] = byte(r.IntN(256))
			if r.IntN(8) == 0 {
				p[i] = []byte{0x80, 0x7f}[r.IntN(2)]
			}
		}
		m.src = append(m.src, p)
		m.n += n
		for range n {
			m.scale = append(m.scale, r.Float32()/float32(k))
			m.zp = append(m.zp, int32(r.IntN(5)-2))
		}
	}
	return m
}

// both is m as a CPU without the packed kernel has it, and as one with it
// has it.
func both(t *testing.T, m *qmat) (byCol, packed *qmat) {
	t.Helper()
	c, p := *m, *m
	plain(func() { fillMats(filepath.Join(t.TempDir(), "c"), []*qmat{&c}) })
	fillMats(filepath.Join(t.TempDir(), "p"), []*qmat{&p})
	if c.packed || !p.packed {
		t.Fatalf("%dx%d: packed %v without the kernel, %v with it", m.k, m.n, c.packed, p.packed)
	}
	return &c, &p
}

// A packed matrix gives what the same one by column does, to the bit, at
// every edge of a tile and a panel, over any number of goroutines, and
// reads back as the same weights.
func TestPackedProductSameBits(t *testing.T) {
	kernels(t, func(t *testing.T) {
		r := rand.New(rand.NewPCG(5, 6))
		for _, d := range [][]int{{16, 1}, {16, 8}, {32, 5}, {48, 9, 9, 9}, {384, 13}, {1536, 24}} {
			m := randMat(r, d[0], d[1:]...)
			c, p := both(t, m)
			for i := range m.n {
				if !slices.Equal(p.col(i, nil), c.col(i, nil)) {
					t.Fatalf("%v: column %d differs", d, i)
				}
			}
			sameBits(t, fmt.Sprint(d, " floats"), p.floats(), c.floats())
			for _, rows := range []int{1, 2, 5, 6, 7, 12, 49, 100} {
				for kind := range 5 {
					x := make([]float32, rows*m.k)
					for i := range x {
						switch kind {
						case 0:
							x[i] = r.Float32()*2 - 1
						case 1: // no value under 0: zero point 0
							x[i] = r.Float32() * 9
						case 2: // and none over it: 255
							x[i] = -r.Float32() * 9
						case 3: // only halves, which round to even
							x[i] = float32(r.IntN(511)-255) / 2
						}
					}
					if kind == 3 {
						x[0], x[1] = -127.5, 127.5
					}
					var want []float32
					plain(func() { want = c.matmul(nil, x, rows, 1) })
					what := fmt.Sprint(d, " ", rows, " rows, kind ", kind)
					sameBits(t, what, p.matmul(nil, x, rows, 1), want)
					sameBits(t, what+", 3 goroutines in used memory", p.matmul(slices.Repeat([]float32{7}, rows*m.n+9), x, rows, 3), want)
				}
			}
		}
	})
}

// oldNorm is layerNorm one row after another.
func oldNorm(x []float32, rows int, w, b []float32) {
	for r := 0; r < rows; r++ {
		row := x[r*hidden : r*hidden+hidden]
		var mean float32
		for _, v := range row {
			mean += v
		}
		mean /= hidden
		var vr float32
		for _, v := range row {
			d := v - mean
			vr += d * d
		}
		vr /= hidden
		inv := float32(1 / math.Sqrt(float64(vr)+1e-12))
		for i, v := range row {
			row[i] = (v-mean)*inv*w[i] + b[i]
		}
	}
}

// Sums added for several rows side by side, and what a kernel does to a
// row at once, are what one row, one value at a time gives, to the bit.
func TestRowsTogetherSameBits(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	some := func(n int, by float32) []float32 {
		p := make([]float32, n)
		for i := range p {
			p[i] = (r.Float32()*2 - 1) * by
		}
		return p
	}
	w, b := some(hidden, 2), some(hidden, 1)
	for rows := range 10 {
		got := some(rows*hidden, 3)
		want := slices.Clone(got)
		layerNorm(got, rows, w, b)
		oldNorm(want, rows, w, b)
		sameBits(t, fmt.Sprint("layer norm of ", rows), got, want)
	}
	for _, n := range []int{1, 7, 8, 9, 37, 512} {
		p := some(20*(n+3), 1)
		for _, rows := range []int{0, 1, 7, 8, 9, 16, 20} {
			got, want := make([]float32, rows), make([]float32, rows)
			sumRows(p, n+3, n, got)
			for i := range want {
				for _, v := range p[i*(n+3):][:n] {
					want[i] += v
				}
			}
			sameBits(t, fmt.Sprint("sums of ", rows, " rows of ", n), got, want)
		}
		x, y := some(n, 5), some(n, 5)
		var c, d [32]float32
		copy(c[:], some(32, 1))
		d = c
		v := some(32*n, 1)
		got, want := slices.Clone(x), slices.Clone(x)
		do := func(x []float32, c *[32]float32) {
			scaleBy(x, 1/float32(3.3))
			addTo(x, y)
			mix(c, x, v)
		}
		do(got, &c)
		plain(func() { do(want, &d) })
		sameBits(t, fmt.Sprint("scaled and added ", n), got, want)
		sameBits(t, fmt.Sprint("mixed ", n), c[:], d[:])
		if scaleFast == nil {
			t.Log("no kernels on this CPU")
		}
	}
}

// randNet is an encoder of random weights, all its matrices the sizes the
// model has.
func randNet(t testing.TB) *net {
	r := rand.New(rand.NewPCG(9, 10))
	some := func(n int, at, by float32) []float32 {
		p := make([]float32, n)
		for i := range p {
			p[i] = at + (r.Float32()*2-1)*by
		}
		return p
	}
	nt := &net{labels: 5, cls: *randMat(r, hidden, 5), clsBias: some(5, 0, 1)}
	for i := range nt.layers {
		nt.layers[i] = layer{
			qkv: *randMat(r, hidden, hidden, hidden, hidden), qkvBias: some(3*hidden, 0, .1),
			attnOut: *randMat(r, hidden, hidden), attnBias: some(hidden, 0, .1),
			ln1w: some(hidden, 1, .5), ln1b: some(hidden, 0, .5),
			up: *randMat(r, hidden, inter), upBias: some(inter, 0, .1), smooth: some(inter, 1, .3),
			down: *randMat(r, inter, hidden), downBias: some(hidden, 0, .1),
			ln2w: some(hidden, 1, .5), ln2b: some(hidden, 0, .5),
		}
	}
	return nt
}

// The whole encoder gives the same numbers, to the bit, packed and by
// column, one goroutine or several, and after a longer text whose memory
// it works in: a CPU with the kernels masks what one without them does.
func TestEncoderSameWithEveryKernel(t *testing.T) {
	var old *net
	plain(func() {
		old = randNet(t)
		fillMats(filepath.Join(t.TempDir(), "old"), old.mats())
	})
	r := rand.New(rand.NewPCG(11, 12))
	x := make([]float32, 61*hidden)
	for i := range x {
		x[i] = r.Float32()*2 - 1
	}
	kernels(t, func(t *testing.T) {
		nt := randNet(t)
		fillMats(filepath.Join(t.TempDir(), "new"), nt.mats())
		if !nt.layers[0].qkv.packed || !nt.cls.packed {
			t.Fatal("the matrices aren't packed")
		}
		for _, n := range []int{61, 1, 17, 32} {
			var want, wantOut []float32
			plain(func() {
				want = old.hidden(x[:n*hidden], n, 1)
				wantOut = old.cls.matmul(nil, want, n, 1)
			})
			got := nt.hidden(x[:n*hidden], n, 1)
			sameBits(t, fmt.Sprint(n, " tokens"), got, want)
			sameBits(t, fmt.Sprint(n, " tokens' labels"), nt.cls.matmul(nil, got, n, 1), wantOut)
			sameBits(t, fmt.Sprint(n, " tokens, 3 goroutines"), nt.hidden(x[:n*hidden], n, 3), want)
		}
	})
}

// A window works in the memory of the one before. Each layer made its own
// before: some 100 MB for a whole window, 2 KB of an agent's tool result,
// to clear and to collect again.
func TestEncoderMemoryKept(t *testing.T) {
	if raceOn {
		t.Skip("under -race the allocations are the detector's too")
	}
	nt := randNet(t)
	fillMats(filepath.Join(t.TempDir(), "m"), nt.mats())
	const n = 64
	x := make([]float32, n*hidden)
	for i := range x {
		x[i] = float32(i%17) - 8
	}
	least := uint64(math.MaxUint64)
	for range 6 {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		nt.hidden(x, n, 1)
		runtime.ReadMemStats(&b)
		least = min(least, b.TotalAlloc-a.TotalAlloc)
	}
	// the result, 96 KB, is the caller's to keep, and little is made
	// beside it: the smallest of a layer's buffers made for each layer is
	// over 1 MB
	if limit := uint64(512 << 10); least > limit {
		t.Fatalf("%d KB made for %d tokens, over %d", least>>10, n, limit>>10)
	}
}

// The CPU reads a window in the memory of the one before: its embeddings,
// its hidden states and scores, the rows attention works in, and x
// quantized, packed or by columns. By columns, 4 KB of text made 130 MB
// before, most of it x, quantized into two new lists for each product. With
// AVX2 each row of attention made 8 bytes too, for a pointer it passed.
func TestCPUReadsInKeptMemory(t *testing.T) {
	if raceOn {
		t.Skip("under -race the allocations are the detector's too")
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2)) // one goroutine a window
	tk := madeTokenizer()
	toks := tk.encode(strings.Repeat("the password: 4 ", 30))
	if len(toks) > window {
		t.Fatalf("%d tokens are more than a window", len(toks))
	}
	made := func(t *testing.T) {
		m := &Model{tok: tk, net: findNet(t, tk)} // packed where the CPU can
		f := findings.New()
		least := uint64(math.MaxUint64)
		for range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f.begin(len(toks))
			m.findCPU(f, toks)
			runtime.ReadMemStats(&b)
			least = min(least, b.TotalAlloc-a.TotalAlloc)
		}
		t.Log(least, "bytes made for", len(toks), "tokens")
		// the window's scores alone are 40 KB
		if least > 48<<10 {
			t.Fatalf("%d bytes made for %d tokens", least, len(toks))
		}
	}
	plain(func() { t.Run("by columns", made) })
	t.Run("as this CPU does", made)
}

func BenchmarkEncoder(b *testing.B) {
	nt := randNet(b)
	fillMats(filepath.Join(b.TempDir(), "m"), nt.mats())
	x := make([]float32, maxPos*hidden)
	for i := range x {
		x[i] = float32(i%17) - 8
	}
	b.ReportAllocs()
	for b.Loop() {
		nt.hidden(x, maxPos, 1)
	}
}
