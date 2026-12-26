package guard

import (
	"math"

	"github.com/yetone/magpie/internal/shelf"
)

// A packed matrix is laid out for a kernel that multiplies a tile of
// mulRows rows by packCols columns at once (mulFast): its columns in
// panels of packCols (the last one filled up with zeros), and a panel's
// weights four of a column's at a time, column by column, then the next
// four. The kernel reads a panel from its start to its end, and widens
// each weight once for mulRows rows, where one product after another by
// column widened it for every row: half the kernel's instructions.
const (
	packCols = 8
	mulRows  = 6
	// mulBlock is how many tiles of rows go through every panel before
	// the next ones, so that they stay in the second-level cache.
	mulBlock = 8
)

// packs says whether a matrix of columns of k weights is packed on this
// CPU.
func packs(k int) bool { return mulFast != nil && k > 0 && k%16 == 0 }

// width is m's columns as laid out: n, or up to whole panels.
func (m *qmat) width() int {
	if m.packed {
		return (m.n + packCols - 1) / packCols * packCols
	}
	return m.n
}

// place is where column c's weight of row r is in w.
func (m *qmat) place(c, r int) int {
	if m.packed {
		return c/packCols*packCols*m.k + r/4*4*packCols + c%packCols*4 + r%4
	}
	return c*m.k + r
}

// col is column c's weights, in buf where w hasn't them side by side.
func (m *qmat) col(c int, buf []int8) []int8 {
	if !m.packed {
		return m.w[c*m.k : (c+1)*m.k]
	}
	buf = buf[:0]
	for r := range m.k {
		buf = append(buf, m.w[m.place(c, r)])
	}
	return buf
}

// floats is m dequantized, by column.
func (m *qmat) floats() []float32 {
	out := make([]float32, 0, m.k*m.n)
	var buf []int8
	for c := range m.n {
		buf = m.col(c, buf)
		for _, w := range buf {
			out = append(out, float32(int32(w)-m.zp[c])*m.scale[c])
		}
	}
	return out
}

// packWork is what a packed product works in.
type packWork struct {
	a    []int16
	sums []int32
	f    []float32
	zp   []int32
}

var packWorks = shelf.Of[packWork]{New: func() *packWork { return new(packWork) }}

// grown is s with n values, its own memory where it has room for them.
func grown[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// matmulPacked is matmul for a packed m: the same integers, and the same
// float32 operations on them.
func (m *qmat) matmulPacked(out, x []float32, rows, t int) {
	xs, xz := quantOver(x)
	if mulFast == nil || xz < 0 { // no kernel, or a NaN in x: no zero point
		m.matmulByCol(out, x, rows, t)
		return
	}
	pw := packWorks.Get()
	defer packWorks.Put(pw)
	// the last tile's rows past x's keep what was in a and sums before:
	// their products are dropped below
	tiles, cols := (rows+mulRows-1)/mulRows, m.width()
	a := grown(pw.a, tiles*mulRows*m.k)
	sums := grown(pw.sums, tiles*mulRows)
	for r := range rows {
		sums[r] = quantFast(x[r*m.k:][:m.k], xs, xz, a[r*m.k:][:m.k])
	}
	f, zp := grown(pw.f, cols), grown(pw.zp, cols)
	for c := range f {
		f[c], zp[c] = 0, 0
		if c < m.n {
			f[c], zp[c] = xs*m.scale[c], m.zp[c]
		}
	}
	pw.a, pw.sums, pw.f, pw.zp = a, sums, f, zp
	parallel(t, cols/packCols, func(p0, p1 int) {
		var part [mulRows * packCols]float32
		for b := 0; b < tiles; b += mulBlock {
			for p := p0; p < p1; p++ {
				c := p * packCols
				w := m.w[c*m.k : (c+packCols)*m.k]
				for i := b; i < min(b+mulBlock, tiles); i++ {
					r := i * mulRows
					ta, ts := a[r*m.k:(r+mulRows)*m.k], sums[r:r+mulRows]
					if r+mulRows <= rows && c+packCols <= m.n {
						mulFast(ta, m.k, w, ts, zp[c:], f[c:], out[r*m.n+c:], m.n)
						continue
					}
					mulFast(ta, m.k, w, ts, zp[c:], f[c:], part[:], packCols)
					for j := r; j < min(r+mulRows, rows); j++ {
						copy(out[j*m.n+c:(j+1)*m.n], part[(j-r)*packCols:][:packCols])
					}
				}
			}
		}
	})
}

// quantOver is the scale and zero point of x over its range (0 always in
// it), as ONNX Runtime's DynamicQuantizeLinear computes them.
func quantOver(x []float32) (scale float32, zp int32) {
	lo, hi := rangeOf(x)
	scale = float32(1)
	if hi != lo {
		scale = (hi - lo) / 255
	}
	z := min(float32(255), max(float32(0), 0-lo/scale))
	return scale, int32(math.RoundToEven(float64(z)))
}
