package guard

import (
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/yetone/magpie/internal/shelf"
)

// The network: a 12-layer BERT (Multilingual-MiniLM, 384 wide, 12
// heads) with a token classifier, as the publisher quantized it to int8
// for ONNX Runtime. Its weights are int8 (per column, with a scale and a
// zero point), and each matmul's input is quantized as it comes, to uint8
// over its own range (DynamicQuantizeLinear). This does what ONNX Runtime
// does with the same weights: the integer sums exactly, the rest in
// float32, so what it labels is what the publisher's int8 model labels.

const (
	hidden = 384
	heads  = 12
	inter  = 1536
	layers = 12
	maxPos = 512
)

// qmat is a quantized weight [k, n], kept by column (w[c*k : c*k+k]) so
// that each output is one contiguous dot product, or packed for a kernel
// that takes several columns at once (pack.go).
type qmat struct {
	k, n   int
	packed bool
	w      []int8
	scale  []float32
	zp     []int32
	sum    []int32 // each column's sum of w
	// src is w as the model has it, [k, n_i] by row, until fillMats
	// lays it out
	src [][]byte
}

type layer struct {
	qkv        qmat
	qkvBias    []float32
	attnOut    qmat
	attnBias   []float32
	ln1w, ln1b []float32
	up         qmat
	upBias     []float32
	smooth     []float32
	down       qmat
	downBias   []float32
	ln2w, ln2b []float32
}

type net struct {
	// the word embeddings as the model has them, [vocabSize, hidden]
	// uint8 with a scale and zero point per column (15 MB, where
	// dequantized they would be 61), and the position and type ones
	// dequantized
	word           []uint8
	wordScale      []float32
	wordZP         []int32
	pos, typ       []float32
	posIDs         []int64
	embLNw, embLNb []float32
	layers         [layers]layer
	cls            qmat
	clsBias        []float32
	labels         int
}

func loadNet(path string) (*net, error) {
	ts, err := readONNX(path)
	if err != nil {
		return nil, err
	}
	var missing error
	get := func(name string, dtype int, dims ...int64) *tensor {
		t := ts[name]
		if missing != nil {
			return t
		}
		if t == nil {
			missing = fmt.Errorf("the model has no %s", name)
			return nil
		}
		if t.dtype != dtype || len(t.dims) != len(dims) {
			missing = fmt.Errorf("%s is %d %v", name, t.dtype, t.dims)
			return nil
		}
		for i, d := range dims {
			if d >= 0 && t.dims[i] != d {
				missing = fmt.Errorf("%s is %v", name, t.dims)
				return nil
			}
		}
		return t
	}
	fl := func(name string, n int64) []float32 {
		t := get(name, tFloat, n)
		if t == nil {
			return nil
		}
		return t.floats()
	}
	embQ := func(name string, rows int64) ([]uint8, []float32, []int32) {
		q := get(name+".weight_quantized", tUint8, rows, hidden)
		s := get(name+".weight_scale", tFloat, hidden)
		z := get(name+".weight_zero_point", tUint8, hidden)
		if missing != nil {
			return nil, nil, nil
		}
		zp := make([]int32, hidden)
		for c := range zp {
			zp[c] = int32(z.raw[c])
		}
		word := q.raw
		if !q.mapped {
			// a copy: raw is a slice of the whole data file, let go after
			word = slices.Clone(word)
		}
		return word, s.floats(), zp
	}
	emb := func(name string, rows int64) []float32 {
		q, sc, zp := embQ(name, rows)
		if q == nil {
			return nil
		}
		out := make([]float32, len(q))
		for i, b := range q {
			c := i % hidden
			out[i] = float32(int32(b)-zp[c]) * sc[c]
		}
		return out
	}
	mat := func(prefix string, k, n int64) qmat {
		q := get(prefix+"_quantized", tInt8, k, n)
		if missing != nil {
			return qmat{}
		}
		n = q.dims[1]
		s := get(prefix+"_scale", tFloat, n)
		z := get(prefix+"_zero_point", tInt8, n)
		if missing != nil {
			return qmat{}
		}
		m := qmat{k: int(k), n: int(n), scale: s.floats(), zp: make([]int32, n), src: [][]byte{q.raw}}
		for c := range m.zp {
			m.zp[c] = int32(int8(z.raw[c]))
		}
		return m
	}
	nt := &net{}
	nt.word, nt.wordScale, nt.wordZP = embQ("inner.bert.embeddings.word_embeddings", vocabSize)
	nt.pos = emb("inner.bert.embeddings.position_embeddings", maxPos)
	nt.typ = emb("inner.bert.embeddings.token_type_embeddings", 2)
	if t := get("onnx::Slice_206", tInt64, 1, maxPos); t != nil {
		nt.posIDs = t.int64s()
	}
	nt.embLNw = fl("inner.bert.embeddings.LayerNorm.weight", hidden)
	nt.embLNb = fl("inner.bert.embeddings.LayerNorm.bias", hidden)
	for i := range nt.layers {
		l := &nt.layers[i]
		p := fmt.Sprintf("inner.bert.encoder.layer.%d.", i)
		m := 1299 + 16*i // the exporter's names for the layer's three matmuls
		l.qkv = mat(fmt.Sprintf("Attention_%d_qkv_weight", i), hidden, 3*hidden)
		l.qkvBias = fl(fmt.Sprintf("Attention_%d_qkv_bias", i), 3*hidden)
		l.attnOut = mat(fmt.Sprintf("onnx::MatMul_%d", m), hidden, hidden)
		l.attnBias = fl(p+"attention.output.dense.bias", hidden)
		l.ln1w = fl(p+"attention.output.LayerNorm.weight", hidden)
		l.ln1b = fl(p+"attention.output.LayerNorm.bias", hidden)
		l.up = mat(fmt.Sprintf("onnx::MatMul_%d", m+1), hidden, inter)
		l.upBias = fl(p+"intermediate.dense.bias", inter)
		l.smooth = fl(fmt.Sprintf("r15_smooth_inv_s_%d", i), inter)
		l.down = mat(fmt.Sprintf("onnx::MatMul_%d", m+2), inter, hidden)
		l.downBias = fl(p+"output.dense.bias", hidden)
		l.ln2w = fl(p+"output.LayerNorm.weight", hidden)
		l.ln2b = fl(p+"output.LayerNorm.bias", hidden)
	}
	nt.cls = mat("onnx::MatMul_1478", hidden, -1)
	if missing == nil {
		nt.labels = nt.cls.n
		nt.clsBias = fl("inner.classifier.bias", int64(nt.labels))
	}
	if missing != nil {
		return nil, missing
	}
	fillMats(path+".prep", nt.mats())
	return nt, nil
}

// quantRow is DynamicQuantizeLinear of a row, over the scale and zero
// point of the whole of it (quantOver), as ONNX Runtime computes them: its
// uint8 q in s as q-128, for the kernels that take int8. sum is Σ q.
func quantRow(s []int8, row []float32, scale float32, zp int32) (sum int32) {
	for i, v := range row {
		q := min(255, max(0, int32(math.RoundToEven(float64(v/scale)))+zp))
		sum += q
		s[i] = int8(q - 128)
	}
	return sum
}

// matmul is x [rows, m.k] quantized, times m: float32(Σ (x-xz)(w-wz)) *
// (xs*ws), as MatMulInteger, Cast and Mul do it, [rows, m.n], over t
// goroutines, in out's memory where it has room.
func (m *qmat) matmul(out, x []float32, rows, t int) []float32 {
	out = grown(out, rows*m.n)
	if m.packed {
		m.matmulPacked(out, x, rows, t)
	} else {
		m.matmulByCol(out, x, rows, t)
	}
	return out
}

// colWork is what a product by columns works in: x quantized, and each
// row's sum.
type colWork struct {
	s    []int8
	xsum []int32
}

var colWorks = shelf.Of[colWork]{New: func() *colWork { return new(colWork) }}

// matmulByCol is matmul a column at a time. The kernels take int8 on both
// sides, so x's uint8 q goes as q-128, and Σ q·w = Σ (q-128)·w + 128·Σ w.
func (m *qmat) matmulByCol(out, x []float32, rows, t int) {
	xs, xz := quantOver(x)
	cw := colWorks.Get()
	defer colWorks.Put(cw)
	s, xsum := grown(cw.s, rows*m.k), grown(cw.xsum, rows)
	cw.s, cw.xsum = s, xsum
	for r := range rows {
		xsum[r] = quantRow(s[r*m.k:][:m.k], x[r*m.k:][:m.k], xs, xz)
	}
	groups := (m.n + 3) / 4
	parallel(t, groups, func(g0, g1 int) {
		var acc [4]int32
		var bufs [4][]int8
		for g := g0; g < g1; g++ {
			c0 := 4 * g
			nc := min(4, m.n-c0)
			for j := range nc {
				bufs[j] = m.col(c0+j, bufs[j])
			}
			for r := 0; r < rows; r++ {
				a := s[r*m.k : r*m.k+m.k]
				if nc == 4 && !m.packed {
					dot4(a, m.w[c0*m.k:(c0+4)*m.k], &acc)
				} else {
					for j := 0; j < nc; j++ {
						acc[j] = dot(a, bufs[j])
					}
				}
				for j := 0; j < nc; j++ {
					c := c0 + j
					wz := m.zp[c]
					v := acc[j] + 128*m.sum[c] - wz*xsum[r] - xz*m.sum[c] + int32(m.k)*xz*wz
					out[r*m.n+c] = float32(v) * (xs * m.scale[c])
				}
			}
		}
	})
}

// parallel calls f over [0, n) in t parts at once; a panic in one is
// panicked again here once all have ended.
func parallel(t, n int, f func(a, b int)) {
	t = min(t, n)
	if t <= 1 {
		f(0, n)
		return
	}
	var wg sync.WaitGroup
	var c carried
	step := (n + t - 1) / t
	for a := 0; a < n; a += step {
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			defer c.catch()
			f(a, b)
		}(a, min(n, a+step))
	}
	wg.Wait()
	c.rethrow()
}

// layerNorm sets each row of x to its layer norm (epsilon 1e-12). Four
// rows' sums are added side by side, each in the order it has alone, for
// what sumRows says.
func layerNorm(x []float32, rows int, w, b []float32) {
	r := 0
	for ; r+4 <= rows; r += 4 {
		x0 := (*[hidden]float32)(x[r*hidden:])
		x1 := (*[hidden]float32)(x[(r+1)*hidden:])
		x2 := (*[hidden]float32)(x[(r+2)*hidden:])
		x3 := (*[hidden]float32)(x[(r+3)*hidden:])
		var m0, m1, m2, m3 float32
		for i := range x0 {
			m0 += x0[i]
			m1 += x1[i]
			m2 += x2[i]
			m3 += x3[i]
		}
		m0 /= hidden
		m1 /= hidden
		m2 /= hidden
		m3 /= hidden
		var v0, v1, v2, v3 float32
		for i := range x0 {
			d0, d1, d2, d3 := x0[i]-m0, x1[i]-m1, x2[i]-m2, x3[i]-m3
			v0 += d0 * d0
			v1 += d1 * d1
			v2 += d2 * d2
			v3 += d3 * d3
		}
		normRow(x0, m0, v0, w, b)
		normRow(x1, m1, v1, w, b)
		normRow(x2, m2, v2, w, b)
		normRow(x3, m3, v3, w, b)
	}
	for ; r < rows; r++ {
		row := (*[hidden]float32)(x[r*hidden:])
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
		normRow(row, mean, vr, w, b)
	}
}

// normRow is a row's layer norm, of its mean and the sum of its squared
// differences from it.
func normRow(row *[hidden]float32, mean, vr float32, w, b []float32) {
	vr /= hidden
	inv := float32(1 / math.Sqrt(float64(vr)+1e-12))
	w, b = w[:hidden], b[:hidden]
	for i, v := range row {
		row[i] = (v-mean)*inv*w[i] + b[i]
	}
}

// logits are the classifier's scores for each of ids, a sequence of up to
// maxPos tokens with its <s> and </s>: [len(ids), labels], read over procs
// goroutines.
func (nt *net) logits(ids []int, procs int) []float32 {
	return nt.logitsIn(nil, ids, procs)
}

// logitsIn is logits in to's memory where it has room.
func (nt *net) logitsIn(to []float32, ids []int, procs int) []float32 {
	lw := layerWorks.Get()
	defer layerWorks.Put(lw)
	n := len(ids)
	lw.x = nt.embedIn(grown(lw.x, n*hidden), ids)
	lw.o = nt.layersIn(lw.o, lw, lw.x, n, procs)
	return nt.classify(to, lw.o, n, procs)
}

// embed is the layer-normed embeddings of ids, [len(ids), hidden], in a
// slice of at least rows rows (the rest zero).
func (nt *net) embed(ids []int, rows int) []float32 {
	return nt.embedIn(make([]float32, max(len(ids), rows)*hidden), ids)
}

// embedIn writes the layer-normed embeddings of ids into x's first
// len(ids) rows, and leaves the rest of x as it is.
func (nt *net) embedIn(x []float32, ids []int) []float32 {
	n := len(ids)
	for t, id := range ids {
		row := x[t*hidden : t*hidden+hidden]
		w := nt.word[id*hidden : id*hidden+hidden]
		p := nt.pos[int(nt.posIDs[t])*hidden:]
		for i := range row {
			row[i] = (float32(int32(w[i])-nt.wordZP[i])*nt.wordScale[i] + nt.typ[i]) + p[i]
		}
	}
	layerNorm(x, n, nt.embLNw, nt.embLNb)
	return x
}

// classify is the classifier's scores for the hidden states x of n tokens,
// over procs goroutines, in out's memory where it has room.
func (nt *net) classify(out, x []float32, n, procs int) []float32 {
	out = nt.cls.matmul(out, x, n, procs)
	for t := 0; t < n; t++ {
		row := out[t*nt.labels : t*nt.labels+nt.labels]
		for i := range row {
			row[i] = nt.clsBias[i] + row[i]
		}
	}
	return out
}

// layerWork is what a window is read in, its embeddings x and hidden
// states o with it: about 8 MB for a whole one, made anew for each layer
// before, 100 MB a window to clear and collect.
type layerWork struct {
	x, o, qkv, ctx, a, h, q, kt, v []float32
}

// A shelf and not a sync.Pool: that one is a list a processor, so windows
// one after another each found theirs empty in turn.
var layerWorks = shelf.Of[layerWork]{New: func() *layerWork { return new(layerWork) }}

// hidden is the encoder's last hidden state for embeddings x of n tokens,
// [n, hidden], over procs goroutines. It is the caller's to keep.
func (nt *net) hidden(x []float32, n, procs int) []float32 {
	lw := layerWorks.Get()
	defer layerWorks.Put(lw)
	return nt.layersIn(nil, lw, x, n, procs)
}

// layersIn is hidden worked out in lw, in o's memory where it has room.
func (nt *net) layersIn(o []float32, lw *layerWork, x []float32, n, procs int) []float32 {
	for i := range nt.layers {
		l := &nt.layers[i]
		lw.qkv = l.qkv.matmul(lw.qkv, x, n, procs)
		for t := 0; t < n; t++ {
			addTo(lw.qkv[t*3*hidden:t*3*hidden+3*hidden], l.qkvBias)
		}
		ctx := attention(lw, n, procs)
		lw.a = l.attnOut.matmul(lw.a, ctx, n, procs)
		skipNorm(lw.a, x, n, l.attnBias, l.ln1w, l.ln1b)
		lw.h = l.up.matmul(lw.h, lw.a, n, procs)
		for t := 0; t < n; t++ {
			geluRow(lw.h[t*inter:t*inter+inter], l.upBias, l.smooth)
		}
		// x is o from the second layer on, and was last read above
		o = l.down.matmul(o, lw.h, n, procs)
		skipNorm(o, lw.a, n, l.downBias, l.ln2w, l.ln2b)
		x = o
	}
	return x
}

// skipNorm is SkipLayerNormalization: out = norm(out + skip + bias).
func skipNorm(out, skip []float32, rows int, bias, w, b []float32) {
	for r := 0; r < rows; r++ {
		o := out[r*hidden : r*hidden+hidden]
		addTo(o, skip[r*hidden:r*hidden+hidden])
		addTo(o, bias)
	}
	layerNorm(out, rows, w, b)
}

// rowsOf keeps the rows of scores that attention's goroutines work in, one
// each: 16 KB for a whole window, made anew by each in each layer before.
var rowsOf = shelf.Of[[]float32]{New: func() *[]float32 { return new([]float32) }}

// attention is the self-attention of lw.qkv [n, 3*hidden] (Q, K, V side
// by side, each head's 32 columns together), every token seeing every
// other, in lw.ctx. It runs over procs goroutines.
func attention(lw *layerWork, n, procs int) []float32 {
	const d = hidden / heads
	scale := float32(1 / math.Sqrt(d))
	qkv := lw.qkv
	ctx := grown(lw.ctx, n*hidden)
	// Each head's q and v laid out [n][d], and its k transposed, [d][np]
	// with np = n rounded up to 16 (the scores of the rest aren't read),
	// so the kernels read contiguous rows.
	np := (n + 15) &^ 15
	q, kt, v := grown(lw.q, heads*n*d), grown(lw.kt, heads*d*np), grown(lw.v, heads*n*d)
	lw.ctx, lw.q, lw.kt, lw.v = ctx, q, kt, v
	for t := 0; t < n; t++ {
		row := qkv[t*3*hidden : t*3*hidden+3*hidden]
		for h := 0; h < heads; h++ {
			o := (h*n + t) * d
			copy(q[o:o+d], row[h*d:h*d+d])
			copy(v[o:o+d], row[2*hidden+h*d:2*hidden+h*d+d])
			for i, x := range row[hidden+h*d : hidden+h*d+d] {
				kt[(h*d+i)*np+t] = x
			}
		}
	}
	parallel(procs, heads*n, func(a, b int) {
		const together = 8 // rows whose softmax sums are added at once
		rows := rowsOf.Get()
		defer rowsOf.Put(rows)
		p := grown(*rows, together*np)
		*rows = p
		var sums [together]float32
		var qs, c [d]float32
		for ; a < b; a += together {
			m := min(together, b-a)
			for i := range m {
				h, t := (a+i)/n, (a+i)%n
				for i, x := range q[(h*n+t)*d : (h*n+t)*d+d] {
					qs[i] = x * scale
				}
				row := p[i*np : (i+1)*np]
				scores(&qs, kt[h*d*np:(h+1)*d*np], row)
				expSub(row[:n], maxOf(row[:n]))
			}
			sumRows(p, np, n, sums[:m])
			for i := range m {
				h, t := (a+i)/n, (a+i)%n
				ps := p[i*np:][:n]
				scaleBy(ps, 1/sums[i])
				c = [d]float32{}
				mix(&c, ps, v[h*n*d:(h+1)*n*d])
				copy(ctx[t*hidden+h*d:t*hidden+h*d+d], c[:])
			}
		}
	})
	return ctx
}
