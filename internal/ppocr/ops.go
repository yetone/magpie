package ppocr

import (
	"fmt"
	"math"
	"slices"
)

// exec runs one node on its inputs (nil for an optional one left out).
func exec(n *node, in []*Tensor) ([]*Tensor, error) {
	arg := func(i int) *Tensor {
		if i < len(in) {
			return in[i]
		}
		return nil
	}
	need := func(k int) error {
		for i := 0; i < k; i++ {
			if arg(i) == nil {
				return fmt.Errorf("%s: input %d missing", n.op, i)
			}
		}
		return nil
	}
	if err := need(1); err != nil {
		return nil, err
	}
	x := in[0]
	one := func(t *Tensor, err error) ([]*Tensor, error) {
		if err != nil {
			return nil, err
		}
		return []*Tensor{t}, nil
	}
	switch n.op {
	case "Identity":
		return []*Tensor{x}, nil
	case "Add", "Sub", "Mul", "Div", "Pow":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(elementwise(n.op, x, in[1]))
	case "Relu", "Sigmoid", "Erf", "Sqrt", "HardSigmoid", "Gelu":
		return one(unary(n, x))
	case "Conv":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(conv(n, x, in[1], arg(2)))
	case "ConvTranspose":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(convTranspose(n, x, in[1], arg(2)))
	case "MaxPool", "AveragePool":
		return one(pool(n, x))
	case "GlobalAveragePool":
		if len(x.Shape) != 4 {
			return nil, fmt.Errorf("GlobalAveragePool: shape %v", x.Shape)
		}
		return one(reduceMean(x, 2, true))
	case "ReduceMean":
		axes := n.attr["axes"].ints
		if t := arg(1); t != nil {
			axes = t.ints()
		}
		keep := true
		if a, ok := n.attr["keepdims"]; ok {
			keep = a.i != 0
		}
		r := len(x.Shape)
		norm := make([]int, len(axes))
		for i, a := range axes {
			norm[i] = int((a + int64(r)) % int64(r))
		}
		slices.Sort(norm)
		for i, a := range norm {
			if a != r-len(norm)+i {
				return nil, fmt.Errorf("ReduceMean: axes %v of %v", axes, x.Shape)
			}
		}
		return one(reduceMean(x, r-len(norm), keep))
	case "BatchNormalization":
		if err := need(5); err != nil {
			return nil, err
		}
		return one(batchNorm(x, in[1].F, in[2].F, in[3].F, in[4].F, attrF(n, "epsilon", 1e-5)))
	case "Softmax":
		return one(softmax(n, x))
	case "MatMul":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(matmul(n, x, in[1]))
	case "Resize":
		return one(resize(n, in))
	case "Concat":
		return one(concat(in, int(n.attr["axis"].i)))
	case "Transpose":
		return one(transpose(x, n.attr["perm"].ints))
	case "Shape":
		s := &Tensor{Shape: []int{len(x.Shape)}, Int: true}
		for _, d := range x.Shape {
			s.I = append(s.I, int64(d))
		}
		return []*Tensor{s}, nil
	case "Reshape":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(reshape(x, in[1].ints(), n.attr["allowzero"].i != 0))
	case "Squeeze", "Unsqueeze":
		axes := n.attr["axes"].ints
		if t := arg(1); t != nil {
			axes = t.ints()
		}
		return one(squeeze(n.op == "Unsqueeze", x, axes))
	case "Slice":
		if err := need(3); err != nil {
			return nil, err
		}
		var axes, steps []int64
		if t := arg(3); t != nil {
			axes = t.ints()
		}
		if t := arg(4); t != nil {
			steps = t.ints()
		}
		return one(slice(x, in[1].ints(), in[2].ints(), axes, steps))
	}
	return nil, fmt.Errorf("onnx: op %s not supported", n.op)
}

func attrF(n *node, name string, def float32) float32 {
	if a, ok := n.attr[name]; ok {
		return a.f
	}
	return def
}

func broadcastShape(a, b []int) ([]int, error) {
	r := max(len(a), len(b))
	out := make([]int, r)
	for i := 0; i < r; i++ {
		da, db := 1, 1
		if j := i - (r - len(a)); j >= 0 {
			da = a[j]
		}
		if j := i - (r - len(b)); j >= 0 {
			db = b[j]
		}
		switch {
		case da == db, db == 1:
			out[i] = da
		case da == 1:
			out[i] = db
		default:
			return nil, fmt.Errorf("shapes %v and %v don't broadcast", a, b)
		}
	}
	return out, nil
}

// elementwise is an op of a and b, broadcast numpy's way. The
// shapes are folded to runs of dimensions each input either has whole or
// is broadcast over, so the inner loop is a plain run of one of three
// kinds: both whole, a scalar of b, or a scalar of a.
func elementwise(op string, a, b *Tensor) (*Tensor, error) {
	if a.Int || b.Int {
		return nil, fmt.Errorf("%s: int tensors", op)
	}
	shape, err := broadcastShape(a.Shape, b.Shape)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	out := newTensor(shape...)
	r := len(shape)
	type run struct{ size, fa, fb int }
	var runs []run
	for i := 0; i < r; i++ {
		if shape[i] == 1 {
			continue
		}
		fa, fb := 0, 0
		if j := i - (r - len(a.Shape)); j >= 0 && a.Shape[j] == shape[i] {
			fa = 1
		}
		if j := i - (r - len(b.Shape)); j >= 0 && b.Shape[j] == shape[i] {
			fb = 1
		}
		if k := len(runs) - 1; k >= 0 && runs[k].fa == fa && runs[k].fb == fb {
			runs[k].size *= shape[i]
		} else {
			runs = append(runs, run{shape[i], fa, fb})
		}
	}
	if len(runs) == 0 {
		runs = []run{{1, 1, 1}}
	}
	// strides of each run in a, b and out
	k := len(runs)
	sa, sb, so := make([]int, k), make([]int, k), make([]int, k)
	ca, cb, co := 1, 1, 1
	for i := k - 1; i >= 0; i-- {
		so[i] = co
		co *= runs[i].size
		if runs[i].fa == 1 {
			sa[i] = ca
			ca *= runs[i].size
		}
		if runs[i].fb == 1 {
			sb[i] = cb
			cb *= runs[i].size
		}
	}
	inner := runs[k-1]
	outer := co / inner.size
	f := opFunc(op)
	parallel(outer, inner.size, func(lo, hi int) {
		idx := make([]int, k-1)
		for o := lo; o < hi; o++ {
			// o's position in the outer runs
			rem, oa, ob := o, 0, 0
			for i := k - 2; i >= 0; i-- {
				idx[i] = rem % runs[i].size
				rem /= runs[i].size
				oa += idx[i] * sa[i]
				ob += idx[i] * sb[i]
			}
			dst := out.F[o*inner.size : (o+1)*inner.size]
			switch {
			case inner.fa == 1 && inner.fb == 1:
				f.vv(dst, a.F[oa:oa+inner.size], b.F[ob:ob+inner.size])
			case inner.fa == 1:
				f.vs(dst, a.F[oa:oa+inner.size], b.F[ob])
			case inner.fb == 1:
				f.sv(dst, a.F[oa], b.F[ob:ob+inner.size])
			default:
				f.vs(dst, a.F[oa:oa+1], b.F[ob])
			}
		}
	})
	return out, nil
}

type binFunc struct {
	vv func(d, a, b []float32)
	vs func(d, a []float32, b float32)
	sv func(d []float32, a float32, b []float32)
}

func opFunc(op string) binFunc {
	switch op {
	case "Add":
		return binFunc{
			func(d, a, b []float32) {
				for i := range d {
					d[i] = a[i] + b[i]
				}
			},
			func(d, a []float32, b float32) {
				for i := range d {
					d[i] = a[i] + b
				}
			},
			func(d []float32, a float32, b []float32) {
				for i := range d {
					d[i] = a + b[i]
				}
			}}
	case "Sub":
		return binFunc{
			func(d, a, b []float32) {
				for i := range d {
					d[i] = a[i] - b[i]
				}
			},
			func(d, a []float32, b float32) {
				for i := range d {
					d[i] = a[i] - b
				}
			},
			func(d []float32, a float32, b []float32) {
				for i := range d {
					d[i] = a - b[i]
				}
			}}
	case "Mul":
		return binFunc{
			func(d, a, b []float32) {
				for i := range d {
					d[i] = a[i] * b[i]
				}
			},
			func(d, a []float32, b float32) {
				for i := range d {
					d[i] = a[i] * b
				}
			},
			func(d []float32, a float32, b []float32) {
				for i := range d {
					d[i] = a * b[i]
				}
			}}
	case "Div":
		return binFunc{
			func(d, a, b []float32) {
				for i := range d {
					d[i] = a[i] / b[i]
				}
			},
			func(d, a []float32, b float32) {
				for i := range d {
					d[i] = a[i] / b
				}
			},
			func(d []float32, a float32, b []float32) {
				for i := range d {
					d[i] = a / b[i]
				}
			}}
	}
	pow := func(x, y float32) float32 {
		switch y {
		case 2:
			return x * x
		case 1:
			return x
		case 0.5:
			return float32(math.Sqrt(float64(x)))
		}
		return float32(math.Pow(float64(x), float64(y)))
	}
	return binFunc{
		func(d, a, b []float32) {
			for i := range d {
				d[i] = pow(a[i], b[i])
			}
		},
		func(d, a []float32, b float32) {
			for i := range d {
				d[i] = pow(a[i], b)
			}
		},
		func(d []float32, a float32, b []float32) {
			for i := range d {
				d[i] = pow(a, b[i])
			}
		}}
}

func unary(n *node, x *Tensor) (*Tensor, error) {
	if x.Int {
		return nil, fmt.Errorf("%s: int tensor", n.op)
	}
	out := &Tensor{Shape: x.Shape, F: make([]float32, len(x.F))}
	copy(out.F, x.F)
	var f func([]float32)
	switch n.op {
	case "Relu":
		f = func(s []float32) { activate(s, actRelu) }
	case "Gelu":
		f = gelu
	case "Sigmoid":
		f = func(s []float32) {
			for i, v := range s {
				s[i] = 1 / (1 + exp32(-v))
			}
		}
	case "Erf":
		f = func(s []float32) {
			for i, v := range s {
				s[i] = erf32(v)
			}
		}
	case "Sqrt":
		f = func(s []float32) {
			for i, v := range s {
				s[i] = float32(math.Sqrt(float64(v)))
			}
		}
	case "HardSigmoid":
		alpha, beta := attrF(n, "alpha", 0.2), attrF(n, "beta", 0.5)
		f = func(s []float32) {
			for i, v := range s {
				s[i] = max(0, min(1, alpha*v+beta))
			}
		}
	}
	parallel((len(out.F)+4095)/4096, 4096, func(lo, hi int) {
		f(out.F[lo*4096 : min(hi*4096, len(out.F))])
	})
	return out, nil
}

// reduceMean averages over the dimensions from axis on.
func reduceMean(x *Tensor, axis int, keep bool) (*Tensor, error) {
	inner := count(x.Shape[axis:])
	outer := count(x.Shape[:axis])
	shape := slices.Clone(x.Shape[:axis])
	if keep {
		for range x.Shape[axis:] {
			shape = append(shape, 1)
		}
	}
	out := newTensor(shape...)
	parallel(outer, inner, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			s := float64(0)
			for _, v := range x.F[o*inner : (o+1)*inner] {
				s += float64(v)
			}
			out.F[o] = float32(s / float64(inner))
		}
	})
	return out, nil
}

func batchNorm(x *Tensor, scale, bias, mean, variance []float32, eps float32) (*Tensor, error) {
	if len(x.Shape) < 2 {
		return nil, fmt.Errorf("BatchNormalization: shape %v", x.Shape)
	}
	C := x.Shape[1]
	if len(scale) != C || len(bias) != C || len(mean) != C || len(variance) != C {
		return nil, fmt.Errorf("BatchNormalization: %d channels", C)
	}
	inner := count(x.Shape[2:])
	out := newTensor(x.Shape...)
	for i := 0; i < x.Shape[0]*C; i++ {
		c := i % C
		k := scale[c] / float32(math.Sqrt(float64(variance[c]+eps)))
		b := bias[c] - mean[c]*k
		src, dst := x.F[i*inner:(i+1)*inner], out.F[i*inner:(i+1)*inner]
		for j, v := range src {
			dst[j] = v*k + b
		}
	}
	return out, nil
}

// softmax is over the dimensions from axis on, as opset 11 has it; the
// graphs here take it over their last dimension, where 13 agrees.
func softmax(n *node, x *Tensor) (*Tensor, error) {
	r := len(x.Shape)
	axis := -1
	if a, ok := n.attr["axis"]; ok {
		axis = int(a.i)
	}
	if axis < 0 {
		axis += r
	}
	if axis < 0 || axis >= r {
		return nil, fmt.Errorf("Softmax: axis %d of %v", axis, x.Shape)
	}
	inner := count(x.Shape[axis:])
	out := newTensor(x.Shape...)
	parallel(count(x.Shape[:axis]), inner, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			src, dst := x.F[o*inner:(o+1)*inner], out.F[o*inner:(o+1)*inner]
			m := float32(math.Inf(-1))
			for _, v := range src {
				m = max(m, v)
			}
			s := float32(0)
			for i, v := range src {
				e := exp32(v - m)
				dst[i] = e
				s += e
			}
			for i := range dst {
				dst[i] /= s
			}
		}
	})
	return out, nil
}

// matmul is numpy's matmul for a b of two dimensions (a layer's weights,
// packed once) or of a's own batch dimensions.
func matmul(n *node, a, b *Tensor) (*Tensor, error) {
	ra, rb := len(a.Shape), len(b.Shape)
	if ra < 2 || rb < 2 {
		return nil, fmt.Errorf("MatMul: shapes %v and %v", a.Shape, b.Shape)
	}
	m, k := a.Shape[ra-2], a.Shape[ra-1]
	kb, nn := b.Shape[rb-2], b.Shape[rb-1]
	if k != kb {
		return nil, fmt.Errorf("MatMul: shapes %v and %v", a.Shape, b.Shape)
	}
	if rb == 2 {
		// a's rows, packed here, times the weights as B
		rows := count(a.Shape[:ra-1])
		out := newTensor(append(slices.Clone(a.Shape[:ra-1]), nn)...)
		gemm(packA(a.F, rows, k, k), nn, packRows(b.F, nn), out.F, nn, nil, actNone)
		return out, nil
	}
	if !slices.Equal(a.Shape[:ra-2], b.Shape[:rb-2]) {
		return nil, fmt.Errorf("MatMul: batch shapes %v and %v", a.Shape, b.Shape)
	}
	batch := count(a.Shape[:ra-2])
	out := newTensor(append(slices.Clone(a.Shape[:ra-2]), m, nn)...)
	for i := 0; i < batch; i++ {
		gemm(packA(a.F[i*m*k:(i+1)*m*k], m, k, k), nn, packRows(b.F[i*k*nn:(i+1)*k*nn], nn), out.F[i*m*nn:(i+1)*m*nn], nn, nil, actNone)
	}
	return out, nil
}

// resize is Resize's nearest mode on the two last dimensions, by whole
// scales, with asymmetric coordinates rounded down: what Paddle exports
// for its upsampling.
func resize(n *node, in []*Tensor) (*Tensor, error) {
	x := in[0]
	if m := n.attr["mode"].s; m != "nearest" {
		return nil, fmt.Errorf("Resize: mode %q", m)
	}
	if c := n.attr["coordinate_transformation_mode"].s; c != "asymmetric" {
		return nil, fmt.Errorf("Resize: coordinates %q", c)
	}
	if nm := n.attr["nearest_mode"].s; nm != "floor" {
		return nil, fmt.Errorf("Resize: nearest_mode %q", nm)
	}
	if len(x.Shape) != 4 {
		return nil, fmt.Errorf("Resize: shape %v", x.Shape)
	}
	N, C, H, W := x.Shape[0], x.Shape[1], x.Shape[2], x.Shape[3]
	oh, ow := 0, 0
	switch {
	case len(in) > 2 && in[2] != nil && in[2].len() == 4:
		s := in[2].F
		if s[0] != 1 || s[1] != 1 {
			return nil, fmt.Errorf("Resize: scales %v", s)
		}
		oh, ow = int(math.Floor(float64(float32(H)*s[2]))), int(math.Floor(float64(float32(W)*s[3])))
	case len(in) > 3 && in[3] != nil && in[3].len() == 4:
		s := in[3].ints()
		if int(s[0]) != N || int(s[1]) != C {
			return nil, fmt.Errorf("Resize: sizes %v", s)
		}
		oh, ow = int(s[2]), int(s[3])
	default:
		return nil, fmt.Errorf("Resize: no scales or sizes")
	}
	out := newTensor(N, C, oh, ow)
	xs := make([]int, ow)
	for i := range xs {
		xs[i] = min(W-1, i*W/ow)
	}
	parallel(N*C, oh*ow, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			src := x.F[c*H*W : (c+1)*H*W]
			dst := out.F[c*oh*ow : (c+1)*oh*ow]
			for y := 0; y < oh; y++ {
				srow := src[min(H-1, y*H/oh)*W:]
				drow := dst[y*ow : (y+1)*ow]
				for i, sx := range xs {
					drow[i] = srow[sx]
				}
			}
		}
	})
	return out, nil
}

func concat(in []*Tensor, axis int) (*Tensor, error) {
	r := len(in[0].Shape)
	if axis < 0 {
		axis += r
	}
	if axis < 0 || axis >= r {
		return nil, fmt.Errorf("Concat: axis %d", axis)
	}
	shape := slices.Clone(in[0].Shape)
	shape[axis] = 0
	isInt := in[0].Int
	for _, t := range in {
		if t == nil || len(t.Shape) != r || t.Int != isInt {
			return nil, fmt.Errorf("Concat: inputs differ")
		}
		for i := range shape {
			if i != axis && t.Shape[i] != shape[i] {
				return nil, fmt.Errorf("Concat: shapes %v and %v", in[0].Shape, t.Shape)
			}
		}
		shape[axis] += t.Shape[axis]
	}
	outer := count(shape[:axis])
	inner := count(shape[axis+1:])
	out := &Tensor{Shape: shape, Int: isInt}
	if isInt {
		out.I = make([]int64, 0, count(shape))
	} else {
		out.F = make([]float32, 0, count(shape))
	}
	for o := 0; o < outer; o++ {
		for _, t := range in {
			w := t.Shape[axis] * inner
			if isInt {
				out.I = append(out.I, t.I[o*w:(o+1)*w]...)
			} else {
				out.F = append(out.F, t.F[o*w:(o+1)*w]...)
			}
		}
	}
	return out, nil
}

func transpose(x *Tensor, perm []int64) (*Tensor, error) {
	r := len(x.Shape)
	if len(perm) == 0 {
		for i := r - 1; i >= 0; i-- {
			perm = append(perm, int64(i))
		}
	}
	if len(perm) != r {
		return nil, fmt.Errorf("Transpose: perm %v of %v", perm, x.Shape)
	}
	shape := make([]int, r)
	stride := make([]int, r) // x's stride of each output dimension
	xs := make([]int, r)
	s := 1
	for i := r - 1; i >= 0; i-- {
		xs[i] = s
		s *= x.Shape[i]
	}
	for i, p := range perm {
		if p < 0 || int(p) >= r {
			return nil, fmt.Errorf("Transpose: perm %v", perm)
		}
		shape[i] = x.Shape[p]
		stride[i] = xs[p]
	}
	out := &Tensor{Shape: shape, Int: x.Int}
	total := count(shape)
	if x.Int {
		out.I = make([]int64, total)
	} else {
		out.F = make([]float32, total)
	}
	idx := make([]int, r)
	off := 0
	for o := 0; o < total; o++ {
		if x.Int {
			out.I[o] = x.I[off]
		} else {
			out.F[o] = x.F[off]
		}
		for i := r - 1; i >= 0; i-- {
			idx[i]++
			off += stride[i]
			if idx[i] < shape[i] {
				break
			}
			off -= stride[i] * shape[i]
			idx[i] = 0
		}
	}
	return out, nil
}

func reshape(x *Tensor, spec []int64, allowZero bool) (*Tensor, error) {
	shape := make([]int, len(spec))
	infer := -1
	known := 1
	for i, d := range spec {
		switch {
		case d == 0 && !allowZero:
			if i >= len(x.Shape) {
				return nil, fmt.Errorf("Reshape: %v of %v", spec, x.Shape)
			}
			shape[i] = x.Shape[i]
		case d == -1:
			if infer >= 0 {
				return nil, fmt.Errorf("Reshape: %v", spec)
			}
			infer = i
			continue
		case d < 0:
			return nil, fmt.Errorf("Reshape: %v", spec)
		default:
			shape[i] = int(d)
		}
		known *= shape[i]
	}
	total := x.len()
	if infer >= 0 {
		if known == 0 || total%known != 0 {
			return nil, fmt.Errorf("Reshape: %v of %v", spec, x.Shape)
		}
		shape[infer] = total / known
	}
	if count(shape) != total {
		return nil, fmt.Errorf("Reshape: %v of %v", spec, x.Shape)
	}
	return &Tensor{Shape: shape, F: x.F, I: x.I, Int: x.Int}, nil
}

func squeeze(un bool, x *Tensor, axes []int64) (*Tensor, error) {
	var shape []int
	if un {
		r := len(x.Shape) + len(axes)
		at := map[int]bool{}
		for _, a := range axes {
			a := int(a)
			if a < 0 {
				a += r
			}
			at[a] = true
		}
		j := 0
		for i := 0; i < r; i++ {
			if at[i] {
				shape = append(shape, 1)
			} else if j < len(x.Shape) {
				shape = append(shape, x.Shape[j])
				j++
			}
		}
		if len(shape) != r {
			return nil, fmt.Errorf("Unsqueeze: axes %v of %v", axes, x.Shape)
		}
	} else {
		r := len(x.Shape)
		drop := map[int]bool{}
		for _, a := range axes {
			a := int(a)
			if a < 0 {
				a += r
			}
			if a < 0 || a >= r || x.Shape[a] != 1 {
				return nil, fmt.Errorf("Squeeze: axes %v of %v", axes, x.Shape)
			}
			drop[a] = true
		}
		for i, d := range x.Shape {
			if (len(axes) == 0 && d == 1) || drop[i] {
				continue
			}
			shape = append(shape, d)
		}
	}
	if shape == nil {
		shape = []int{}
	}
	return &Tensor{Shape: shape, F: x.F, I: x.I, Int: x.Int}, nil
}

func slice(x *Tensor, starts, ends, axes, steps []int64) (*Tensor, error) {
	r := len(x.Shape)
	if len(ends) != len(starts) || (axes != nil && len(axes) != len(starts)) || (steps != nil && len(steps) != len(starts)) {
		return nil, fmt.Errorf("Slice: %v %v %v %v", starts, ends, axes, steps)
	}
	lo := make([]int, r)
	step := make([]int, r)
	shape := slices.Clone(x.Shape)
	for i := range step {
		step[i] = 1
	}
	for i := range starts {
		a := i
		if axes != nil {
			a = int(axes[i])
			if a < 0 {
				a += r
			}
		}
		if a < 0 || a >= r {
			return nil, fmt.Errorf("Slice: axis %d of %v", a, x.Shape)
		}
		st := int64(1)
		if steps != nil {
			st = steps[i]
		}
		if st <= 0 {
			return nil, fmt.Errorf("Slice: step %d", st)
		}
		d := int64(x.Shape[a])
		clamp := func(v int64) int64 {
			if v < 0 {
				v += d
			}
			return max(0, min(d, v))
		}
		s, e := clamp(starts[i]), clamp(ends[i])
		lo[a], step[a] = int(s), int(st)
		shape[a] = 0
		if e > s {
			shape[a] = int((e - s + st - 1) / st)
		}
	}
	xs := make([]int, r)
	s := 1
	for i := r - 1; i >= 0; i-- {
		xs[i] = s
		s *= x.Shape[i]
	}
	total := count(shape)
	out := &Tensor{Shape: shape, Int: x.Int}
	if x.Int {
		out.I = make([]int64, total)
	} else {
		out.F = make([]float32, total)
	}
	idx := make([]int, r)
	for o := 0; o < total; o++ {
		off := 0
		for i := 0; i < r; i++ {
			off += (lo[i] + idx[i]*step[i]) * xs[i]
		}
		if x.Int {
			out.I[o] = x.I[off]
		} else {
			out.F[o] = x.F[off]
		}
		for i := r - 1; i >= 0; i-- {
			idx[i]++
			if idx[i] < shape[i] {
				break
			}
			idx[i] = 0
		}
	}
	return out, nil
}
