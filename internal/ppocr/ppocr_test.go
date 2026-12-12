package ppocr

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func randT(r *rand.Rand, shape ...int) *Tensor {
	t := newTensor(shape...)
	for i := range t.F {
		t.F[i] = r.Float32()*2 - 1
	}
	return t
}

func ints(v ...int64) attr { return attr{ints: v} }

// naiveConv is a Conv by its definition, one output value at a time.
func naiveConv(x, w, b *Tensor, group, stride, pad int) *Tensor {
	N, C, H, W := x.Shape[0], x.Shape[1], x.Shape[2], x.Shape[3]
	co, cig, kh, kw := w.Shape[0], w.Shape[1], w.Shape[2], w.Shape[3]
	oh, ow := (H+2*pad-kh)/stride+1, (W+2*pad-kw)/stride+1
	out := newTensor(N, co, oh, ow)
	cog := co / group
	for n := 0; n < N; n++ {
		for o := 0; o < co; o++ {
			g := o / cog
			for y := 0; y < oh; y++ {
				for xx := 0; xx < ow; xx++ {
					var s float64
					if b != nil {
						s = float64(b.F[o])
					}
					for c := 0; c < cig; c++ {
						ic := g*cig + c
						for ky := 0; ky < kh; ky++ {
							for kx := 0; kx < kw; kx++ {
								iy, ix := y*stride-pad+ky, xx*stride-pad+kx
								if iy < 0 || iy >= H || ix < 0 || ix >= W {
									continue
								}
								s += float64(x.F[((n*C+ic)*H+iy)*W+ix]) * float64(w.F[((o*cig+c)*kh+ky)*kw+kx])
							}
						}
					}
					out.F[((n*co+o)*oh+y)*ow+xx] = float32(s)
				}
			}
		}
	}
	return out
}

func near(t *testing.T, what string, got, want *Tensor, tol float64) {
	t.Helper()
	if !slices.Equal(got.Shape, want.Shape) {
		t.Fatalf("%s: shape %v, want %v", what, got.Shape, want.Shape)
	}
	for i := range want.F {
		if d := math.Abs(float64(got.F[i] - want.F[i])); d > tol*(1+math.Abs(float64(want.F[i]))) {
			t.Fatalf("%s: [%d] = %v, want %v", what, i, got.F[i], want.F[i])
		}
	}
}

// Conv, through gemm (packed or not, a 1×1 by rows, a depth past one
// block of kc) and depthwise, gives what its definition does.
func TestConvMatchesNaive(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, c := range []struct {
		name                         string
		c, co, k, stride, pad, group int
		h, w                         int
		packed                       bool
	}{
		{"3x3", 3, 8, 3, 1, 1, 1, 13, 17, false},
		{"3x3 packed", 3, 8, 3, 1, 1, 1, 13, 17, true},
		{"stride 2", 5, 7, 3, 2, 1, 1, 15, 22, true},
		{"1x1", 16, 20, 1, 1, 0, 1, 9, 31, true},
		{"deep", 40, 9, 3, 1, 1, 1, 6, 40, true},
		{"depthwise", 6, 6, 5, 2, 2, 6, 19, 14, false},
		{"depthwise 3x3", 4, 4, 3, 1, 1, 4, 7, 50, false},
	} {
		x := randT(r, 2, c.c, c.h, c.w)
		w := randT(r, c.co, c.c/c.group, c.k, c.k)
		b := randT(r, c.co)
		p := int64(c.pad)
		n := &node{op: "Conv", attr: map[string]attr{
			"strides": ints(int64(c.stride), int64(c.stride)),
			"pads":    ints(p, p, p, p),
			"group":   {i: int64(c.group)},
		}}
		if c.packed {
			k := w.Shape[1] * w.Shape[2] * w.Shape[3]
			n.packed = packA(w.F, c.co, k, k)
		}
		out, err := exec(n, []*Tensor{x, w, b})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		near(t, c.name, out[0], naiveConv(x, w, b, c.group, c.stride, c.pad), 1e-4)
	}
}

// ConvTranspose (the detection head's upsampling) gives what its
// definition does: each input value spread over the output by the kernel.
func TestConvTransposeMatchesNaive(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, s := range []int{1, 2} {
		x := randT(r, 1, 6, 5, 7)
		w := randT(r, 6, 3, 2, 2)
		b := randT(r, 3)
		n := &node{op: "ConvTranspose", attr: map[string]attr{"strides": ints(int64(s), int64(s))}}
		out, err := exec(n, []*Tensor{x, w, b})
		if err != nil {
			t.Fatal(err)
		}
		oh, ow := 4*s+2, 6*s+2
		want := newTensor(1, 3, oh, ow)
		for o := 0; o < 3; o++ {
			for i := 0; i < oh*ow; i++ {
				want.F[o*oh*ow+i] = b.F[o]
			}
			for c := 0; c < 6; c++ {
				for y := 0; y < 5; y++ {
					for xx := 0; xx < 7; xx++ {
						for ky := 0; ky < 2; ky++ {
							for kx := 0; kx < 2; kx++ {
								want.F[(o*oh+y*s+ky)*ow+xx*s+kx] += x.F[(c*5+y)*7+xx] * w.F[((c*3+o)*2+ky)*2+kx]
							}
						}
					}
				}
			}
		}
		near(t, "stride", out[0], want, 1e-4)
	}
}

// erf32 is math.Erf to float32's precision.
func TestErf32(t *testing.T) {
	for x := -6.0; x <= 6; x += 0.001 {
		if d := math.Abs(float64(erf32(float32(x))) - math.Erf(x)); d > 5e-7 {
			t.Fatalf("erf32(%v) is %v off", x, d)
		}
	}
}

// pb writes the protobuf fields an ONNX file is made of.
type pb []byte

func (b pb) tag(num, wire int) pb { return binary.AppendUvarint(b, uint64(num<<3|wire)) }
func (b pb) varint(num int, v int64) pb {
	return binary.AppendUvarint(b.tag(num, 0), uint64(v))
}
func (b pb) bytes(num int, v []byte) pb {
	b = binary.AppendUvarint(b.tag(num, 2), uint64(len(v)))
	return append(b, v...)
}
func (b pb) str(num int, s string) pb { return b.bytes(num, []byte(s)) }

func pbTensor(name string, t *Tensor) []byte {
	var b pb
	for _, d := range t.Shape {
		b = b.varint(1, int64(d))
	}
	b = b.varint(2, tFloat).str(8, name)
	raw := make([]byte, 4*len(t.F))
	for i, v := range t.F {
		binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(v))
	}
	return b.bytes(9, raw)
}

func pbNode(op string, in, out []string, attrs ...[]byte) []byte {
	var b pb
	for _, s := range in {
		b = b.str(1, s)
	}
	for _, s := range out {
		b = b.str(2, s)
	}
	b = b.str(4, op)
	for _, a := range attrs {
		b = b.bytes(5, a)
	}
	return b
}

func pbInts(name string, v ...int64) []byte {
	b := pb(nil).str(1, name)
	for _, x := range v {
		b = b.varint(8, x)
	}
	return b.varint(20, 7)
}

func scalarT(v float32) *Tensor { return &Tensor{Shape: []int{}, F: []float32{v}} }

// A model as an ONNX file: Conv (with its bias) → BatchNormalization →
// Relu → Identity → Conv → GELU spelled as Div, Erf, Add, Mul, Mul →
// a per-channel Add. Run ready (the Identity dropped, each Conv's bias,
// batch norm and activation folded into it) it gives what running each
// node as written does.
func TestFusedModelMatchesItsNodes(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	inits := map[string]*Tensor{
		"w1": randT(r, 8, 3, 3, 3), "b1": randT(r, 8),
		"scale": randT(r, 8), "shift": randT(r, 8), "mean": randT(r, 8), "var": newTensor(8),
		"w2":  randT(r, 6, 8, 1, 1),
		"rt2": scalarT(float32(math.Sqrt2)), "one": scalarT(1), "half": scalarT(0.5),
		"bias": randT(r, 1, 6, 1, 1),
	}
	for i := range inits["var"].F {
		inits["var"].F[i] = 0.5 + r.Float32()
	}
	nodes := [][]byte{
		pbNode("Conv", []string{"x", "w1", "b1"}, []string{"c1"}, pbInts("pads", 1, 1, 1, 1), pbInts("strides", 1, 1)),
		pbNode("BatchNormalization", []string{"c1", "scale", "shift", "mean", "var"}, []string{"n1"}),
		pbNode("Relu", []string{"n1"}, []string{"r1"}),
		pbNode("Identity", []string{"r1"}, []string{"i1"}),
		pbNode("Conv", []string{"i1", "w2"}, []string{"c2"}),
		pbNode("Div", []string{"c2", "rt2"}, []string{"d"}),
		pbNode("Erf", []string{"d"}, []string{"e"}),
		pbNode("Add", []string{"e", "one"}, []string{"a"}),
		pbNode("Mul", []string{"c2", "a"}, []string{"m"}),
		pbNode("Mul", []string{"m", "half"}, []string{"g"}),
		pbNode("Add", []string{"g", "bias"}, []string{"y"}),
	}
	var g pb
	for _, n := range nodes {
		g = g.bytes(1, n)
	}
	for _, name := range []string{"w1", "b1", "scale", "shift", "mean", "var", "w2", "rt2", "one", "half", "bias"} {
		g = g.bytes(5, pbTensor(name, inits[name]))
	}
	g = g.bytes(11, pb(nil).str(1, "x")).bytes(12, pb(nil).str(1, "y"))
	model := pb(nil).varint(1, 8).bytes(7, g)

	m, err := newNet(model)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, n := range m.g.nodes {
		ops = append(ops, n.op)
	}
	if !slices.Equal(ops, []string{"Conv", "Conv", "Add"}) {
		t.Errorf("ready, the graph is %v", ops)
	}
	x := randT(r, 1, 3, 11, 9)
	got, err := m.run(x)
	if err != nil {
		t.Fatal(err)
	}
	// as written: each node on its own
	plain, err := parse(model)
	if err != nil {
		t.Fatal(err)
	}
	vals := map[string]*Tensor{"x": x}
	for name, v := range plain.inits {
		vals[name] = v
	}
	for _, n := range plain.nodes {
		var in []*Tensor
		for _, s := range n.in {
			in = append(in, vals[s])
		}
		out, err := exec(n, in)
		if err != nil {
			t.Fatal(err)
		}
		vals[n.out[0]] = out[0]
	}
	near(t, "fused", got, vals["y"], 1e-4)
	// the batch norm is folded into the Conv's own copy of its weights,
	// so another node reading them reads them as the file has them
	if !slices.Equal(m.g.inits["w1"].F, inits["w1"].F) {
		t.Error("folding the batch norm changed the file's weights")
	}
}

// dictOf reads the recognition model's characters from its own
// inference.yml (kept in testdata): CTC's blank first, a space last, and
// a quoted entry unquoted.
func TestDictOf(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "inference.yml"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := dictOf(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 18710 || d[0] != "" || d[len(d)-1] != " " {
		t.Fatalf("%d classes, first %q, last %q", len(d), d[0], d[len(d)-1])
	}
	for _, s := range []string{"a", "Z", "0", "@", "-", "中", "あ", "'"} {
		if !slices.Contains(d, s) {
			t.Errorf("no %q", s)
		}
	}
	for _, s := range d[1 : len(d)-1] {
		if s == "" || strings.HasPrefix(s, "'") && len(s) > 1 {
			t.Fatalf("a class read as %q", s)
		}
	}
	if d, err := dictOf([]byte("PostProcess:\n  character_dict:\n  - a\n  - ''''\n  - ':'\n  name: CTCLabelDecode\n")); err != nil || !slices.Equal(d, []string{"", "a", "'", ":", " "}) {
		t.Errorf("dictOf = %q, %v", d, err)
	}
	if _, err := dictOf([]byte("Global:\n  model_name: x\n")); err == nil {
		t.Error("a yml with no characters read")
	}
}

// regions are the 4-connected runs over thresh: two apart stay two, a
// diagonal touch doesn't join them, and a run's sum is its pixels'.
func TestRegions(t *testing.T) {
	const w, h = 8, 5
	p := make([]float32, w*h)
	set := func(v float32, xy ...[2]int) {
		for _, q := range xy {
			p[q[1]*w+q[0]] = v
		}
	}
	set(0.9, [2]int{0, 0}, [2]int{1, 0}, [2]int{1, 1})
	set(0.5, [2]int{2, 2})               // diagonal to (1,1): a region of its own
	set(0.6, [2]int{7, 3}, [2]int{7, 4}) // at the right edge: not joined to the next row's start
	set(0.6, [2]int{0, 4})
	set(0.1, [2]int{4, 4}) // under thresh
	got := regions(p, w, h)
	if len(got) != 4 {
		t.Fatalf("%d regions: %+v", len(got), got)
	}
	if a := got[0]; a.x0 != 0 || a.y0 != 0 || a.x1 != 1 || a.y1 != 1 || a.n != 3 || math.Abs(a.sum-2.7) > 1e-6 {
		t.Errorf("first region %+v", a)
	}
}
