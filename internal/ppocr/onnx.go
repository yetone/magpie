package ppocr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// An ONNX file is a protobuf message. Only what PaddleOCR's exported
// graphs use is read here, by the fields' numbers in onnx.proto: the
// graph's nodes in order, their attributes, its initializers (weights
// held in the file) and its inputs and outputs by name.

// graph is a model's graph: nodes in the order they run (ONNX keeps
// them sorted), the weights by name, and the names it takes and gives.
type graph struct {
	nodes   []*node
	inits   map[string]*Tensor
	inputs  []string
	outputs []string
}

type node struct {
	op   string
	in   []string
	out  []string
	attr map[string]attr
	// fused work set by fuse: a bias and an activation run on a Conv's
	// output, so they need no pass of their own over it
	bias []float32
	act  int
	// packed is a Conv's or a constant MatMul's weights laid out for gemm
	packed *packedA
}

type attr struct {
	i      int64
	f      float32
	s      string
	ints   []int64
	floats []float32
	t      *Tensor
}

const (
	tFloat = 1
	tInt32 = 6
	tInt64 = 7
)

// parse reads a model's graph from the bytes of its .onnx file.
func parse(b []byte) (*graph, error) {
	var gb []byte
	err := fields(b, func(num, wire int, _ uint64, data []byte) error {
		if num == 7 && wire == 2 { // ModelProto.graph
			gb = data
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if gb == nil {
		return nil, errors.New("onnx: no graph")
	}
	g := &graph{inits: map[string]*Tensor{}}
	err = fields(gb, func(num, wire int, _ uint64, data []byte) error {
		if wire != 2 {
			return nil
		}
		switch num {
		case 1: // node
			n, err := parseNode(data)
			if err != nil {
				return err
			}
			g.nodes = append(g.nodes, n)
		case 5: // initializer
			name, t, err := parseTensor(data)
			if err != nil {
				return fmt.Errorf("onnx: initializer %q: %w", name, err)
			}
			g.inits[name] = t
		case 11, 12: // input, output: ValueInfoProto.name
			var name string
			fields(data, func(n, _ int, _ uint64, d []byte) error {
				if n == 1 {
					name = string(d)
				}
				return nil
			})
			if num == 11 {
				if _, ok := g.inits[name]; !ok {
					g.inputs = append(g.inputs, name)
				}
			} else {
				g.outputs = append(g.outputs, name)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// an older exporter lists initializers among the inputs too, before
	// they are read
	ins := g.inputs[:0]
	for _, in := range g.inputs {
		if _, ok := g.inits[in]; !ok {
			ins = append(ins, in)
		}
	}
	g.inputs = ins
	if len(g.inputs) != 1 || len(g.outputs) != 1 {
		return nil, fmt.Errorf("onnx: %d inputs and %d outputs, want one each", len(g.inputs), len(g.outputs))
	}
	return g, nil
}

func parseNode(b []byte) (*node, error) {
	n := &node{attr: map[string]attr{}}
	err := fields(b, func(num, wire int, _ uint64, data []byte) error {
		switch num {
		case 1:
			n.in = append(n.in, string(data))
		case 2:
			n.out = append(n.out, string(data))
		case 4:
			n.op = string(data)
		case 5:
			name, a, err := parseAttr(data)
			if err != nil {
				return fmt.Errorf("attribute %q: %w", name, err)
			}
			n.attr[name] = a
		case 7:
			if d := string(data); d != "" && d != "ai.onnx" {
				return fmt.Errorf("onnx: op domain %q", d)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("onnx: node %s: %w", n.op, err)
	}
	return n, nil
}

func parseAttr(b []byte) (string, attr, error) {
	var name string
	var a attr
	err := fields(b, func(num, wire int, v uint64, data []byte) error {
		switch num {
		case 1:
			name = string(data)
		case 2: // f
			a.f = math.Float32frombits(uint32(v))
		case 3: // i
			a.i = int64(v)
		case 4: // s
			a.s = string(data)
		case 5: // t
			_, t, err := parseTensor(data)
			if err != nil {
				return err
			}
			a.t = t
		case 7: // floats
			if wire == 2 {
				for i := 0; i+4 <= len(data); i += 4 {
					a.floats = append(a.floats, math.Float32frombits(binary.LittleEndian.Uint32(data[i:])))
				}
			} else {
				a.floats = append(a.floats, math.Float32frombits(uint32(v)))
			}
		case 8: // ints
			if wire == 2 {
				return varints(data, func(x uint64) { a.ints = append(a.ints, int64(x)) })
			}
			a.ints = append(a.ints, int64(v))
		}
		return nil
	})
	return name, a, err
}

func parseTensor(b []byte) (string, *Tensor, error) {
	var name string
	var dims []int
	dtype := 0
	var raw []byte
	var floats []float32
	var ints []int64
	err := fields(b, func(num, wire int, v uint64, data []byte) error {
		switch num {
		case 1:
			if wire == 2 {
				return varints(data, func(x uint64) { dims = append(dims, int(x)) })
			}
			dims = append(dims, int(v))
		case 2:
			dtype = int(v)
		case 4:
			if wire == 2 {
				for i := 0; i+4 <= len(data); i += 4 {
					floats = append(floats, math.Float32frombits(binary.LittleEndian.Uint32(data[i:])))
				}
			} else {
				floats = append(floats, math.Float32frombits(uint32(v)))
			}
		case 5, 7:
			if wire == 2 {
				return varints(data, func(x uint64) { ints = append(ints, int64(x)) })
			}
			ints = append(ints, int64(v))
		case 8:
			name = string(data)
		case 9:
			raw = data
		case 13, 14:
			return errors.New("external data")
		}
		return nil
	})
	if err != nil {
		return name, nil, err
	}
	n := 1
	for _, d := range dims {
		if d < 0 || d > 1<<28 {
			return name, nil, fmt.Errorf("dimension %d", d)
		}
		n *= d
		if n > 1<<28 {
			return name, nil, errors.New("too large")
		}
	}
	t := &Tensor{Shape: dims}
	switch dtype {
	case tFloat:
		switch {
		case raw != nil:
			if len(raw) != 4*n {
				return name, nil, fmt.Errorf("%d bytes for %d floats", len(raw), n)
			}
			t.F = make([]float32, n)
			for i := range t.F {
				t.F[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
			}
		case len(floats) == n:
			t.F = floats
		default:
			return name, nil, fmt.Errorf("%d floats for %d elements", len(floats), n)
		}
	case tInt64, tInt32:
		size := 8
		if dtype == tInt32 {
			size = 4
		}
		switch {
		case raw != nil:
			if len(raw) != size*n {
				return name, nil, fmt.Errorf("%d bytes for %d ints", len(raw), n)
			}
			t.I = make([]int64, n)
			for i := range t.I {
				if size == 8 {
					t.I[i] = int64(binary.LittleEndian.Uint64(raw[8*i:]))
				} else {
					t.I[i] = int64(int32(binary.LittleEndian.Uint32(raw[4*i:])))
				}
			}
		case len(ints) == n:
			t.I = ints
		default:
			return name, nil, fmt.Errorf("%d ints for %d elements", len(ints), n)
		}
		t.Int = true
	default:
		return name, nil, fmt.Errorf("element type %d", dtype)
	}
	return name, t, nil
}

// fields calls f with each field of the protobuf message b: its number,
// wire type, and its value (a varint's or fixed's) or bytes.
func fields(b []byte, f func(num, wire int, v uint64, data []byte) error) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New("bad protobuf key")
		}
		b = b[n:]
		num, wire := int(key>>3), int(key&7)
		var v uint64
		var data []byte
		switch wire {
		case 0:
			v, n = binary.Uvarint(b)
			if n <= 0 {
				return errors.New("bad varint")
			}
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return errors.New("short fixed64")
			}
			v, b = binary.LittleEndian.Uint64(b), b[8:]
		case 5:
			if len(b) < 4 {
				return errors.New("short fixed32")
			}
			v, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return errors.New("bad length")
			}
			data, b = b[n:n+int(l)], b[n+int(l):]
		default:
			return fmt.Errorf("wire type %d", wire)
		}
		if err := f(num, wire, v, data); err != nil {
			return err
		}
	}
	return nil
}

func varints(b []byte, f func(uint64)) error {
	for len(b) > 0 {
		x, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New("bad packed varint")
		}
		f(x)
		b = b[n:]
	}
	return nil
}
