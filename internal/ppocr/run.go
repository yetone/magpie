package ppocr

import (
	"fmt"
	"math"
)

// net is a parsed graph made ready to run: Identity nodes gone, a Conv's
// bias, batch norm and activation folded into it, weights packed.
type net struct {
	g    *graph
	last map[string]int // the last node reading each value
}

func newNet(b []byte) (*net, error) {
	g, err := parse(b)
	if err != nil {
		return nil, err
	}
	return ready(g)
}

// ready makes g ready to run.
func ready(g *graph) (*net, error) {
	dropIdentity(g)
	fuse(g)
	for _, n := range g.nodes {
		if err := prepare(g, n); err != nil {
			return nil, err
		}
	}
	m := &net{g: g, last: map[string]int{}}
	for i, n := range g.nodes {
		for _, in := range n.in {
			m.last[in] = i
		}
	}
	return m, nil
}

// run runs the graph on x and gives its output.
func (m *net) run(x *Tensor) (*Tensor, error) {
	vals := map[string]*Tensor{m.g.inputs[0]: x}
	get := func(name string) *Tensor {
		if name == "" {
			return nil
		}
		if t, ok := vals[name]; ok {
			return t
		}
		return m.g.inits[name]
	}
	for i, n := range m.g.nodes {
		in := make([]*Tensor, len(n.in))
		for j, name := range n.in {
			in[j] = get(name)
			if in[j] == nil && name != "" {
				return nil, fmt.Errorf("onnx: %s reads %q before it is made", n.op, name)
			}
		}
		out, err := exec(n, in)
		if err != nil {
			return nil, err
		}
		for j, name := range n.out {
			if j < len(out) {
				vals[name] = out[j]
			}
		}
		for _, name := range n.in {
			if m.last[name] == i && name != m.g.outputs[0] {
				delete(vals, name)
			}
		}
	}
	out := vals[m.g.outputs[0]]
	if out == nil {
		return nil, fmt.Errorf("onnx: no output %q", m.g.outputs[0])
	}
	return out, nil
}

// dropIdentity takes Identity nodes out, their readers reading what they
// copied.
func dropIdentity(g *graph) {
	alias := map[string]string{}
	keep := g.nodes[:0]
	for _, n := range g.nodes {
		if n.op == "Identity" && len(n.in) == 1 && len(n.out) == 1 && n.out[0] != g.outputs[0] {
			src := n.in[0]
			if a, ok := alias[src]; ok {
				src = a
			}
			alias[n.out[0]] = src
			continue
		}
		for i, in := range n.in {
			if a, ok := alias[in]; ok {
				n.in[i] = a
			}
		}
		keep = append(keep, n)
	}
	g.nodes = keep
}

// fuse folds into each Conv the ops that only shape its output: a
// per-channel Add (its bias), a BatchNormalization, and then a Relu or a
// GELU spelled as Div, Erf, Add, Mul, Mul.
func fuse(g *graph) {
	readers := func() map[string][]*node {
		r := map[string][]*node{}
		for _, n := range g.nodes {
			for _, in := range n.in {
				r[in] = append(r[in], n)
			}
		}
		return r
	}
	dead := map[*node]bool{}
	only := func(r map[string][]*node, name string) *node {
		if name == g.outputs[0] || len(r[name]) != 1 || dead[r[name][0]] {
			return nil
		}
		return r[name][0]
	}
	constant := func(name string) *Tensor {
		t := g.inits[name]
		if t == nil || t.Int {
			return nil
		}
		return t
	}
	scalar := func(name string) (float32, bool) {
		t := constant(name)
		if t == nil || len(t.F) != 1 {
			return 0, false
		}
		return t.F[0], true
	}
	r := readers()
	for i, n := range g.nodes {
		if n.op != "Conv" || dead[n] || len(n.out) != 1 {
			continue
		}
		w := constant(n.in[1])
		if w == nil || len(w.Shape) != 4 {
			continue
		}
		co := w.Shape[0]
		if len(n.in) > 2 && n.in[2] != "" {
			b := constant(n.in[2])
			if b == nil || len(b.F) != co {
				continue
			}
			n.bias = append([]float32(nil), b.F...)
			n.in = n.in[:2]
		}
		// weights folded below are this node's own copy
		own := false
		ownW := func() {
			if !own {
				c := &Tensor{Shape: w.Shape, F: append([]float32(nil), w.F...)}
				name := fmt.Sprintf("%s#%d", n.in[1], i)
				g.inits[name] = c
				n.in[1] = name
				w, own = c, true
			}
		}
		for {
			next := only(r, n.out[0])
			if next == nil {
				break
			}
			if next.op == "Add" && len(next.in) == 2 {
				other := next.in[1]
				if other == n.out[0] {
					other = next.in[0]
				}
				b := constant(other)
				if b == nil || len(b.F) != co || !perChannel(b.Shape, co) {
					break
				}
				if n.bias == nil {
					n.bias = make([]float32, co)
				}
				for i := range n.bias {
					n.bias[i] += b.F[i]
				}
			} else if next.op == "BatchNormalization" && len(next.in) == 5 && next.in[0] == n.out[0] {
				sc, bb, mean, vr := constant(next.in[1]), constant(next.in[2]), constant(next.in[3]), constant(next.in[4])
				if sc == nil || bb == nil || mean == nil || vr == nil || len(sc.F) != co || len(bb.F) != co || len(mean.F) != co || len(vr.F) != co {
					break
				}
				ownW()
				eps := attrF(next, "epsilon", 1e-5)
				if n.bias == nil {
					n.bias = make([]float32, co)
				}
				per := len(w.F) / co
				for c := 0; c < co; c++ {
					k := sc.F[c] / float32(math.Sqrt(float64(vr.F[c]+eps)))
					for j := c * per; j < (c+1)*per; j++ {
						w.F[j] *= k
					}
					n.bias[c] = (n.bias[c]-mean.F[c])*k + bb.F[c]
				}
			} else {
				break
			}
			dead[next] = true
			n.out[0] = next.out[0]
			r = readers()
		}
		// an activation on what is now the Conv's output
		x := n.out[0]
		rs := r[x]
		if x == g.outputs[0] {
			continue
		}
		if len(rs) == 1 && rs[0].op == "Relu" && !dead[rs[0]] {
			n.act = actRelu
			dead[rs[0]] = true
			n.out[0] = rs[0].out[0]
			r = readers()
			continue
		}
		if div, mul, last := geluOf(g, r, x, scalar, dead); last != nil {
			n.act = actGelu
			dead[div], dead[mul] = true, true
			for _, d := range geluMiddle(r, div) {
				dead[d] = true
			}
			dead[last] = true
			n.out[0] = last.out[0]
			r = readers()
		}
	}
	// a GELU after any other op is one node
	for _, n := range g.nodes {
		if dead[n] || len(n.out) != 1 {
			continue
		}
		x := n.out[0]
		if div, mul, last := geluOf(g, r, x, scalar, dead); last != nil {
			for _, d := range geluMiddle(r, div) {
				dead[d] = true
			}
			dead[mul], dead[last] = true, true
			div.op, div.in, div.out = "Gelu", []string{x}, []string{last.out[0]}
			r = readers()
		}
	}
	keep := g.nodes[:0]
	for _, n := range g.nodes {
		if !dead[n] {
			keep = append(keep, n)
		}
	}
	g.nodes = keep
}

// perChannel says a constant of this shape is one value per channel of
// an N×C×H×W tensor.
func perChannel(shape []int, c int) bool {
	switch len(shape) {
	case 3:
		return shape[0] == c && shape[1] == 1 && shape[2] == 1
	case 4:
		return shape[0] == 1 && shape[1] == c && shape[2] == 1 && shape[3] == 1
	}
	return false
}

// geluOf matches x/√2 → Erf → +1 → x·_ → ·0.5 on x, whose only readers
// are its Div and its Mul, and gives the Div, that Mul and the last Mul.
func geluOf(g *graph, r map[string][]*node, x string, scalar func(string) (float32, bool), dead map[*node]bool) (div, mul, last *node) {
	rs := r[x]
	if len(rs) != 2 {
		return nil, nil, nil
	}
	for _, n := range rs {
		if dead[n] {
			return nil, nil, nil
		}
		switch {
		case n.op == "Div" && len(n.in) == 2 && n.in[0] == x:
			div = n
		case n.op == "Mul" && len(n.in) == 2:
			mul = n
		}
	}
	if div == nil || mul == nil {
		return nil, nil, nil
	}
	if s, ok := scalar(div.in[1]); !ok || math.Abs(float64(s)-math.Sqrt2) > 1e-4 {
		return nil, nil, nil
	}
	mid := geluMiddle(r, div)
	if mid == nil {
		return nil, nil, nil
	}
	add := mid[1]
	if !(mul.in[0] == x && mul.in[1] == add.out[0]) && !(mul.in[1] == x && mul.in[0] == add.out[0]) {
		return nil, nil, nil
	}
	if len(r[mul.out[0]]) != 1 || mul.out[0] == g.outputs[0] {
		return nil, nil, nil
	}
	last = r[mul.out[0]][0]
	if last.op != "Mul" || len(last.in) != 2 {
		return nil, nil, nil
	}
	other := last.in[1]
	if other == mul.out[0] {
		other = last.in[0]
	}
	if s, ok := scalar(other); !ok || s != 0.5 {
		return nil, nil, nil
	}
	return div, mul, last
}

// geluMiddle is the Erf and the Add after a GELU's Div, when each is the
// only reader of what came before.
func geluMiddle(r map[string][]*node, div *node) []*node {
	rs := r[div.out[0]]
	if len(rs) != 1 || rs[0].op != "Erf" {
		return nil
	}
	erf := rs[0]
	rs = r[erf.out[0]]
	if len(rs) != 1 || rs[0].op != "Add" {
		return nil
	}
	return []*node{erf, rs[0]}
}

// prepare packs a node's constant weights for gemm.
func prepare(g *graph, n *node) error {
	if len(n.in) < 2 {
		return nil
	}
	w := g.inits[n.in[1]]
	if w == nil || w.Int || len(w.Shape) != 4 {
		return nil
	}
	switch n.op {
	case "Conv":
		gr := n.attr["group"].i
		if gr <= 1 {
			k := w.Shape[1] * w.Shape[2] * w.Shape[3]
			n.packed = packA(w.F, w.Shape[0], k, k)
		}
	case "ConvTranspose":
		if gr := n.attr["group"].i; gr <= 1 {
			n.packed = packTransposed(w.F, w.Shape[0], w.Shape[1]*w.Shape[2]*w.Shape[3])
		}
	}
	return nil
}
