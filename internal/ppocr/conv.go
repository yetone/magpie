package ppocr

import (
	"fmt"
	"math"
)

const (
	actNone = iota
	actRelu
	actGelu
	actHardSwish
)

func activate(x []float32, act int) {
	switch act {
	case actRelu:
		for i, v := range x {
			if v < 0 {
				x[i] = 0
			}
		}
	case actGelu:
		gelu(x)
	}
}

// gelu is x·Φ(x), as the graphs' Div, Erf, Add, Mul, Mul spell it.
func gelu(x []float32) {
	for i, v := range x {
		x[i] = 0.5 * v * (1 + erf32(v*math.Sqrt2/2))
	}
}

// erf32 is erf(x) to a few float32 ulp: Eigen's rational approximation
// over [-4, 4], where float32's erf is ±1 past.
func erf32(x float32) float32 {
	x = min(max(x, -4), 4)
	x2 := x * x
	p := float32(-2.72614225801306e-10)
	p = p*x2 + 2.77068142495902e-08
	p = p*x2 - 2.10102402082508e-06
	p = p*x2 - 5.69250639462346e-05
	p = p*x2 - 7.34990630326855e-04
	p = p*x2 - 2.95459980854025e-03
	p = p*x2 - 1.60960333262415e-02
	q := float32(-1.45660718464996e-05)
	q = q*x2 - 2.13374055278905e-04
	q = q*x2 - 1.68282697438203e-03
	q = q*x2 - 7.37332916720468e-03
	q = q*x2 - 1.42647390514189e-02
	return x * p / q
}

// exp32 is e^x in float32, to about 2 ulp, over the range the graphs use.
func exp32(x float32) float32 {
	if x < -87 {
		return 0
	}
	if x > 88 {
		return float32(math.Inf(1))
	}
	k := float32(math.Floor(float64(x*1.44269504088896341 + 0.5)))
	r := x - k*0.693359375 + k*2.12194440e-4
	p := float32(1.9875691500e-4)
	p = p*r + 1.3981999507e-3
	p = p*r + 8.3334519073e-3
	p = p*r + 4.1665795894e-2
	p = p*r + 1.6666665459e-1
	p = p*r + 5.0000001201e-1
	p = p*r*r + r + 1
	return p * math.Float32frombits(uint32(int32(k)+127)<<23)
}

// convParams are a Conv's (or a pool's) geometry over one image.
type convParams struct {
	h, w, kh, kw, sh, sw, pt, pl, oh, ow int
}

// geometry reads a node's kernel, strides and padding (auto_pad too) for
// an input of h×w.
func geometry(n *node, h, w, kh, kw int) (convParams, error) {
	p := convParams{h: h, w: w, kh: kh, kw: kw, sh: 1, sw: 1}
	if s := n.attr["strides"].ints; len(s) == 2 {
		p.sh, p.sw = int(s[0]), int(s[1])
	}
	if d := n.attr["dilations"].ints; len(d) == 2 && (d[0] != 1 || d[1] != 1) {
		return p, fmt.Errorf("%s: dilations %v", n.op, d)
	}
	pb, pr := 0, 0
	switch ap := n.attr["auto_pad"].s; ap {
	case "", "NOTSET":
		if pads := n.attr["pads"].ints; len(pads) == 4 {
			p.pt, p.pl, pb, pr = int(pads[0]), int(pads[1]), int(pads[2]), int(pads[3])
		}
	case "VALID":
	case "SAME_UPPER", "SAME_LOWER":
		oh, ow := (h+p.sh-1)/p.sh, (w+p.sw-1)/p.sw
		th := max(0, (oh-1)*p.sh+kh-h)
		tw := max(0, (ow-1)*p.sw+kw-w)
		p.pt, p.pl = th/2, tw/2
		if ap == "SAME_LOWER" {
			p.pt, p.pl = th-th/2, tw-tw/2
		}
		pb, pr = th-p.pt, tw-p.pl
	default:
		return p, fmt.Errorf("%s: auto_pad %q", n.op, ap)
	}
	if n.attr["ceil_mode"].i != 0 {
		return p, fmt.Errorf("%s: ceil_mode", n.op)
	}
	p.oh = (h+p.pt+pb-kh)/p.sh + 1
	p.ow = (w+p.pl+pr-kw)/p.sw + 1
	if p.oh <= 0 || p.ow <= 0 {
		return p, fmt.Errorf("%s: %dx%d input too small", n.op, h, w)
	}
	return p, nil
}

// span is the output columns [lo, hi) whose input column ox*sw-pl+kx is
// inside the image.
func (p convParams) span(kx int) (int, int) {
	lo := 0
	if d := p.pl - kx; d > 0 {
		lo = (d + p.sw - 1) / p.sw
	}
	hi := p.ow
	// ox*sw - pl + kx <= w-1
	if lim := p.w - 1 + p.pl - kx; lim < 0 {
		hi = 0
	} else if l := lim/p.sw + 1; l < hi {
		hi = l
	}
	return lo, max(lo, hi)
}

// conv runs a Conv node on x (N×C×H×W).
func conv(n *node, x, w *Tensor, b *Tensor) (*Tensor, error) {
	if len(x.Shape) != 4 || len(w.Shape) != 4 {
		return nil, fmt.Errorf("Conv: shapes %v and %v", x.Shape, w.Shape)
	}
	N, C, H, W := x.Shape[0], x.Shape[1], x.Shape[2], x.Shape[3]
	co, cig, kh, kw := w.Shape[0], w.Shape[1], w.Shape[2], w.Shape[3]
	g := int(n.attr["group"].i)
	if g == 0 {
		g = 1
	}
	if cig*g != C || co%g != 0 {
		return nil, fmt.Errorf("Conv: %d channels into %v in %d groups", C, w.Shape, g)
	}
	p, err := geometry(n, H, W, kh, kw)
	if err != nil {
		return nil, err
	}
	bias := n.bias
	if bias == nil && b != nil {
		bias = b.F
	}
	out := newTensor(N, co, p.oh, p.ow)
	plane, oplane := H*W, p.oh*p.ow
	if g == C && co == C {
		for i := 0; i < N; i++ {
			depthwise(x.F[i*C*plane:(i+1)*C*plane], w.F, bias, out.F[i*co*oplane:(i+1)*co*oplane], C, p, n.act)
		}
		return out, nil
	}
	if g != 1 {
		return nil, fmt.Errorf("Conv: %d groups", g)
	}
	a := n.packed
	if a == nil {
		a = packA(w.F, co, cig*kh*kw, cig*kh*kw)
	}
	for i := 0; i < N; i++ {
		xi := x.F[i*C*plane : (i+1)*C*plane]
		var pack packFunc
		if kh == 1 && kw == 1 && p.sh == 1 && p.sw == 1 && p.pt == 0 && p.pl == 0 {
			pack = packRows(xi, plane)
		} else {
			pack = im2col(xi, p)
		}
		gemm(a, oplane, pack, out.F[i*co*oplane:(i+1)*co*oplane], oplane, bias, n.act)
	}
	return out, nil
}

// im2col is a packFunc whose B is the image's patches: row (c, ky, kx),
// column the output pixel, zero where the patch is over the padding.
func im2col(x []float32, p convParams) packFunc {
	plane := p.h * p.w
	kk := p.kh * p.kw
	return func(dst []float32, k0, kn, n0, nn int) {
		var ys, xs [nr]int
		for pp := 0; pp < nn; pp += nr {
			panel := dst[pp*kn : pp*kn+kn*nr]
			cols := min(nr, nn-pp)
			for j := 0; j < nr; j++ {
				// a column past the end reads as padding
				ys[j], xs[j] = -1<<30, 0
				if j < cols {
					o := n0 + pp + j
					ys[j], xs[j] = o/p.ow*p.sh-p.pt, o%p.ow*p.sw-p.pl
				}
			}
			for t := 0; t < kn; t++ {
				row := k0 + t
				c, r := row/kk, row%kk
				ky, kx := r/p.kw, r%p.kw
				src := x[c*plane : (c+1)*plane]
				d := (*[nr]float32)(panel[t*nr : t*nr+nr])
				for j := 0; j < nr; j++ {
					iy, ix := ys[j]+ky, xs[j]+kx
					if uint(iy) >= uint(p.h) || uint(ix) >= uint(p.w) {
						d[j] = 0
					} else {
						d[j] = src[iy*p.w+ix]
					}
				}
			}
		}
	}
}

// depthwise is a Conv with one filter per channel.
func depthwise(x, w, bias, out []float32, C int, p convParams, act int) {
	plane, oplane, kk := p.h*p.w, p.oh*p.ow, p.kh*p.kw
	parallel(C, oplane*kk, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			src := x[c*plane : (c+1)*plane]
			dst := out[c*oplane : (c+1)*oplane]
			b := float32(0)
			if bias != nil {
				b = bias[c]
			}
			for i := range dst {
				dst[i] = b
			}
			wc := w[c*kk : (c+1)*kk]
			for oy := 0; oy < p.oh; oy++ {
				drow := dst[oy*p.ow : (oy+1)*p.ow]
				for ky := 0; ky < p.kh; ky++ {
					iy := oy*p.sh - p.pt + ky
					if iy < 0 || iy >= p.h {
						continue
					}
					srow := src[iy*p.w : (iy+1)*p.w]
					for kx := 0; kx < p.kw; kx++ {
						wv := wc[ky*p.kw+kx]
						lo, hi := p.span(kx)
						if lo >= hi {
							continue
						}
						off := -p.pl + kx
						if p.sw == 1 {
							s := srow[lo+off : hi+off]
							d := drow[lo:hi]
							for i := range d {
								d[i] += wv * s[i]
							}
						} else {
							for ox := lo; ox < hi; ox++ {
								drow[ox] += wv * srow[ox*p.sw+off]
							}
						}
					}
				}
			}
			activate(dst, act)
		}
	})
}

// convTranspose runs a ConvTranspose of group 1: columns of W'·X spread
// back over the output (col2im).
func convTranspose(n *node, x, w, b *Tensor) (*Tensor, error) {
	if len(x.Shape) != 4 || len(w.Shape) != 4 {
		return nil, fmt.Errorf("ConvTranspose: shapes %v and %v", x.Shape, w.Shape)
	}
	if g := n.attr["group"].i; g > 1 {
		return nil, fmt.Errorf("ConvTranspose: %d groups", g)
	}
	N, C, H, W := x.Shape[0], x.Shape[1], x.Shape[2], x.Shape[3]
	ci, co, kh, kw := w.Shape[0], w.Shape[1], w.Shape[2], w.Shape[3]
	if ci != C {
		return nil, fmt.Errorf("ConvTranspose: %d channels into %v", C, w.Shape)
	}
	sh, sw := 1, 1
	if s := n.attr["strides"].ints; len(s) == 2 {
		sh, sw = int(s[0]), int(s[1])
	}
	pt, pl, pb, pr := 0, 0, 0, 0
	if pads := n.attr["pads"].ints; len(pads) == 4 {
		pt, pl, pb, pr = int(pads[0]), int(pads[1]), int(pads[2]), int(pads[3])
	}
	if ap := n.attr["auto_pad"].s; ap != "" && ap != "NOTSET" {
		return nil, fmt.Errorf("ConvTranspose: auto_pad %q", ap)
	}
	if len(n.attr["output_padding"].ints) > 0 || len(n.attr["output_shape"].ints) > 0 {
		return nil, fmt.Errorf("ConvTranspose: output_padding or output_shape")
	}
	oh := (H-1)*sh + kh - pt - pb
	ow := (W-1)*sw + kw - pl - pr
	a := n.packed
	if a == nil {
		a = packTransposed(w.F, ci, co*kh*kw)
	}
	out := newTensor(N, co, oh, ow)
	plane := H * W
	cols := make([]float32, co*kh*kw*plane)
	for i := 0; i < N; i++ {
		gemm(a, plane, packRows(x.F[i*C*plane:(i+1)*C*plane], plane), cols, plane, nil, actNone)
		o := out.F[i*co*oh*ow : (i+1)*co*oh*ow]
		parallel(co, kh*kw*plane, func(lo, hi int) {
			for c := lo; c < hi; c++ {
				dst := o[c*oh*ow : (c+1)*oh*ow]
				if b != nil {
					for j := range dst {
						dst[j] = b.F[c]
					}
				}
				for ky := 0; ky < kh; ky++ {
					for kx := 0; kx < kw; kx++ {
						src := cols[((c*kh+ky)*kw+kx)*plane:]
						for y := 0; y < H; y++ {
							oy := y*sh - pt + ky
							if oy < 0 || oy >= oh {
								continue
							}
							for xx := 0; xx < W; xx++ {
								ox := xx*sw - pl + kx
								if ox >= 0 && ox < ow {
									dst[oy*ow+ox] += src[y*W+xx]
								}
							}
						}
					}
				}
			}
		})
	}
	return out, nil
}

// pool runs MaxPool or AveragePool.
func pool(n *node, x *Tensor) (*Tensor, error) {
	if len(x.Shape) != 4 {
		return nil, fmt.Errorf("%s: shape %v", n.op, x.Shape)
	}
	ks := n.attr["kernel_shape"].ints
	if len(ks) != 2 {
		return nil, fmt.Errorf("%s: kernel %v", n.op, ks)
	}
	N, C, H, W := x.Shape[0], x.Shape[1], x.Shape[2], x.Shape[3]
	p, err := geometry(n, H, W, int(ks[0]), int(ks[1]))
	if err != nil {
		return nil, err
	}
	isMax := n.op == "MaxPool"
	withPad := n.attr["count_include_pad"].i != 0
	out := newTensor(N, C, p.oh, p.ow)
	plane, oplane := H*W, p.oh*p.ow
	parallel(N*C, oplane*p.kh*p.kw, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			src := x.F[c*plane : (c+1)*plane]
			dst := out.F[c*oplane : (c+1)*oplane]
			for oy := 0; oy < p.oh; oy++ {
				for ox := 0; ox < p.ow; ox++ {
					acc := float32(0)
					if isMax {
						acc = float32(math.Inf(-1))
					}
					cnt := 0
					for ky := 0; ky < p.kh; ky++ {
						iy := oy*p.sh - p.pt + ky
						if iy < 0 || iy >= H {
							continue
						}
						for kx := 0; kx < p.kw; kx++ {
							ix := ox*p.sw - p.pl + kx
							if ix < 0 || ix >= W {
								continue
							}
							v := src[iy*W+ix]
							if isMax {
								acc = max(acc, v)
							} else {
								acc += v
							}
							cnt++
						}
					}
					if !isMax {
						if withPad {
							cnt = p.kh * p.kw
						}
						if cnt > 0 {
							acc /= float32(cnt)
						}
					}
					dst[oy*p.ow+ox] = acc
				}
			}
		}
	})
	return out, nil
}

// packTransposed packs the transpose of the rows×cols matrix w.
func packTransposed(w []float32, rows, cols int) *packedA {
	t := make([]float32, rows*cols)
	for i := 0; i < rows; i++ {
		for r := 0; r < cols; r++ {
			t[r*rows+i] = w[i*cols+r]
		}
	}
	return packA(t, cols, rows, rows)
}
