package guard

import "math"

// dot4fast, where the CPU has the instructions for it (kernel_*.go), sets
// out[j] to the dot product of a with b[j*len(a):(j+1)*len(a)], for
// len(a) a multiple of 32.
var dot4fast func(a, b []int8, out *[4]int32)

// dot4 is dot4fast, or the same in Go.
func dot4(a, b []int8, out *[4]int32) {
	k := len(a)
	if dot4fast != nil && k%32 == 0 && k > 0 {
		dot4fast(a, b, out)
		return
	}
	for j := range out {
		out[j] = dot(a, b[j*k:j*k+k])
	}
}

func dot(a, b []int8) int32 {
	b = b[:len(a)]
	var s0, s1, s2, s3 int32
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += int32(a[i]) * int32(b[i])
		s1 += int32(a[i+1]) * int32(b[i+1])
		s2 += int32(a[i+2]) * int32(b[i+2])
		s3 += int32(a[i+3]) * int32(b[i+3])
	}
	for ; i < len(a); i++ {
		s0 += int32(a[i]) * int32(b[i])
	}
	return s0 + s1 + s2 + s3
}

// dot32 is a·b for one attention head's rows.
func dot32(a, b *[32]float32) float32 {
	var s0, s1, s2, s3 float32
	for i := 0; i < 32; i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	return (s0 + s1) + (s2 + s3)
}

// axpy32 adds w·v to c.
func axpy32(c *[32]float32, w float32, v *[32]float32) {
	for i := range c {
		c[i] += w * v[i]
	}
}

// scoresFast and mixFast, where the CPU has the instructions for them,
// do what scores and mix do.
var (
	scoresFast func(q *[32]float32, kt []float32, out []float32)
	mixFast    func(c *[32]float32, p, v []float32)
)

// scores sets out[u] to Σ q[i]·kt[i*len(out)+u]: q against each key, with
// the keys transposed, len(out) of them (a multiple of 16).
func scores(q *[32]float32, kt []float32, out []float32) {
	if scoresFast != nil && len(out) > 0 {
		scoresFast(q, kt, out)
		return
	}
	np := len(out)
	clear(out)
	for i, w := range q {
		row := kt[i*np : i*np+np]
		for u, x := range row {
			out[u] += w * x
		}
	}
}

// mix adds Σ p[u]·v[u] to c, for v's rows of 32.
func mix(c *[32]float32, p, v []float32) {
	if mixFast != nil && len(p) > 0 {
		mixFast(c, p, v)
		return
	}
	for u, w := range p {
		axpy32(c, w, (*[32]float32)(v[u*32:]))
	}
}

// The kernels below, where the CPU has the instructions for them
// (kernel_amd64.go), do what the Go beside each call does, to the bit.
var (
	// mulFast is one tile of a packed matrix's product (pack.go):
	// mulRows rows of a (rows*[k]int16, each less its zero point) times
	// one panel w of packCols columns, less zp[c]·sums[r], times f[c], in
	// out, whose rows are n apart.
	mulFast func(a []int16, k int, w []int8, sums, zp []int32, f, out []float32, n int)
	// quantFast sets a[i] to x[i]/scale rounded to even, plus zp, held to
	// 0..255, less zp again, and gives their sum. len(x) is a multiple of 16.
	quantFast func(x []float32, scale float32, zp int32, a []int16) int32
	// rangeFast is lo and hi widened to the smallest and largest of x, a
	// multiple of 8 long; nan is whether one of x is NaN. It gives them
	// back rather than writing them where a pointer says: what a pointer
	// given to a func variable points at is made on the heap, 8 bytes for
	// each row of scores.
	rangeFast func(x []float32, lo, hi float32) (l, h float32, nan bool)
	// scaleFast multiplies p by f, and addFast adds b to p, a multiple of
	// 8 of them.
	scaleFast func(p []float32, f float32)
	addFast   func(p, b []float32)
)

// scaleBy multiplies p by f.
func scaleBy(p []float32, f float32) {
	i := 0
	if scaleFast != nil && len(p) >= 8 {
		i = len(p) &^ 7
		scaleFast(p[:i], f)
	}
	for ; i < len(p); i++ {
		p[i] *= f
	}
}

// addTo adds b to p.
func addTo(p, b []float32) {
	b = b[:len(p)]
	i := 0
	if addFast != nil && len(p) >= 8 {
		i = len(p) &^ 7
		addFast(p[:i], b[:i])
	}
	for ; i < len(p); i++ {
		p[i] += b[i]
	}
}

// sumRows sets out[i] to the sum of p's row i, n values from i*step on,
// each row's added in order as one loop over it would. The rows are added
// side by side: one alone waits for each addition before the next, which
// was as long as the softmax's exponentials take.
func sumRows(p []float32, step, n int, out []float32) {
	i := 0
	for ; i+8 <= len(out); i += 8 {
		row := func(j int) []float32 { return p[(i+j)*step:][:n] }
		p0, p1, p2, p3, p4, p5, p6, p7 := row(0), row(1), row(2), row(3), row(4), row(5), row(6), row(7)
		p1, p2, p3 = p1[:len(p0)], p2[:len(p0)], p3[:len(p0)]
		p4, p5, p6, p7 = p4[:len(p0)], p5[:len(p0)], p6[:len(p0)], p7[:len(p0)]
		var s0, s1, s2, s3, s4, s5, s6, s7 float32
		for u := range p0 {
			s0 += p0[u]
			s1 += p1[u]
			s2 += p2[u]
			s3 += p3[u]
			s4 += p4[u]
			s5 += p5[u]
			s6 += p6[u]
			s7 += p7[u]
		}
		out[i], out[i+1], out[i+2], out[i+3] = s0, s1, s2, s3
		out[i+4], out[i+5], out[i+6], out[i+7] = s4, s5, s6, s7
	}
	for ; i < len(out); i++ {
		var s float32
		for _, v := range p[i*step:][:n] {
			s += v
		}
		out[i] = s
	}
}

// maxOf is the largest of p (-Inf for none), and rangeOf the smallest
// and largest of x and 0: what min and max over them give, but compared
// in a plain loop. The builtins' order of NaN and of -0 against +0 took
// a third of the model's time outside its matrix products. A NaN gives
// NaN as they do; where they would give -0 these may give +0, which
// neither caller tells apart (s-mx and 0-lo/scale come out the same).
func maxOf(p []float32) float32 {
	mx := float32(math.Inf(-1))
	if n := len(p) &^ 7; rangeFast != nil && n > 0 {
		_, h, nan := rangeFast(p[:n], mx, mx)
		if nan {
			return float32(math.NaN())
		}
		mx, p = h, p[n:]
	}
	for _, s := range p {
		if s > mx {
			mx = s
		} else if s != s {
			return s
		}
	}
	return mx
}

func rangeOf(x []float32) (lo, hi float32) {
	if n := len(x) &^ 7; rangeFast != nil && n > 0 {
		l, h, isNaN := rangeFast(x[:n], 0, 0)
		if isNaN {
			nan := float32(math.NaN())
			return nan, nan
		}
		lo, hi, x = l, h, x[n:]
	}
	for _, v := range x {
		if v < lo {
			lo = v
		} else if v > hi {
			hi = v
		} else if v != v {
			return v, v
		}
	}
	return lo, hi
}

// expf is e^x in float32, to about an ulp (Cephes' expf), for the
// softmax's x ≤ 0 and the GELU's erf.
func expf(x float32) float32 {
	if x < -87.3 {
		return 0
	}
	if x > 88.7 {
		return float32(math.Inf(1))
	}
	n := float32(math.Floor(float64(x*1.44269504088896341 + 0.5)))
	x -= n * 0.693359375
	x -= n * -2.12194440e-4
	z := x * x
	y := ((((1.9875691500e-4*x+1.3981999507e-3)*x+8.3334519073e-3)*x+4.1665795894e-2)*x+1.6666665459e-1)*x + 5.0000001201e-1
	y = y*z + x + 1
	return math.Float32frombits(math.Float32bits(y) + uint32(int32(n))<<23)
}

// expSubFast and geluFast, where the CPU has the instructions for them,
// do what expSub and geluRow do for the first len&^7 of their values, the
// same float32 operations in the same order, so the same bits.
var (
	expSubFast func(p []float32, mx float32)
	geluFast   func(row, bias, smooth []float32)
)

// expSub sets p[u] to expf(p[u]-mx): a softmax row's exponentials.
func expSub(p []float32, mx float32) {
	i := 0
	if expSubFast != nil && len(p) >= 8 {
		i = len(p) &^ 7
		expSubFast(p[:i], mx)
	}
	for ; i < len(p); i++ {
		p[i] = expf(p[i] - mx)
	}
}

// geluRow sets row[i] to gelu(row[i]+bias[i])·smooth[i]: the feed
// forward's activation.
func geluRow(row, bias, smooth []float32) {
	bias, smooth = bias[:len(row)], smooth[:len(row)]
	i := 0
	if geluFast != nil && len(row) >= 8 {
		i = len(row) &^ 7
		geluFast(row[:i], bias[:i], smooth[:i])
	}
	for ; i < len(row); i++ {
		row[i] = gelu(row[i]+bias[i]) * smooth[i]
	}
}

// gelu is x·Φ(x), with erf from Abramowitz and Stegun 7.1.26 (absolute
// error under 1.5e-7, below float32's own at the values it meets).
func gelu(x float32) float32 {
	z := x * 0.70710678118654752
	a := z
	if a < 0 {
		a = -a
	}
	t := 1 / (1 + 0.3275911*a)
	e := 1 - (((((1.061405429*t-1.453152027)*t)+1.421413741)*t-0.284496736)*t+0.254829592)*t*expf(-a*a)
	if z < 0 {
		e = -e
	}
	return 0.5 * x * (1 + e)
}
