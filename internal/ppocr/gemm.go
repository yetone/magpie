package ppocr

// gemm is C = A·B for a constant A (a layer's weights) and a B its caller
// packs as asked, written for the convolutions that are nearly all of a
// PP-OCR model's work. A is packed once, four rows at a time; B is packed
// sixteen columns at a time in blocks of kc rows, so the micro-kernel
// (kern, in assembly where the CPU has it) reads both in order.

const (
	mr = 4   // rows of C a kernel call makes
	nr = 16  // columns of C a kernel call makes
	kc = 256 // rows of B packed at a time
	nc = 128 // columns of C one worker makes at a time
)

// packedA is an m×k matrix in blocks of mr rows: block i holds, for each
// of its k columns, its mr values (zero past m).
type packedA struct {
	m, k int
	data []float32
}

// packA packs the m×k matrix at a, its rows lda apart.
func packA(a []float32, m, k, lda int) *packedA {
	p := &packedA{m: m, k: k, data: make([]float32, (m+mr-1)/mr*mr*k)}
	for i := 0; i < m; i++ {
		blk := p.data[i/mr*mr*k:]
		r := i % mr
		row := a[i*lda : i*lda+k]
		for j, v := range row {
			blk[j*mr+r] = v
		}
	}
	return p
}

// kern adds a's mr×k block times b's k×nr panel into c, its rows ldc
// apart: c[r*ldc+j] += Σ a[t*mr+r]*b[t*nr+j].
var kern = kernGo

func kernGo(a, b, c []float32, k, ldc int) {
	var acc [mr][nr]float32
	for t := 0; t < k; t++ {
		av := a[t*mr : t*mr+mr : t*mr+mr]
		bv := (*[nr]float32)(b[t*nr : t*nr+nr])
		for r := 0; r < mr; r++ {
			x := av[r]
			row := &acc[r]
			for j := 0; j < nr; j++ {
				row[j] += x * bv[j]
			}
		}
	}
	for r := 0; r < mr; r++ {
		row := c[r*ldc : r*ldc+nr]
		for j := range row {
			row[j] += acc[r][j]
		}
	}
}

// packFunc packs B's rows [k0, k0+kn) and columns [n0, n0+nn) into dst as
// panels of nr columns, each kn rows of nr values, zero past n0+nn.
type packFunc func(dst []float32, k0, kn, n0, nn int)

// packRows is a packFunc for a dense B whose rows are ldb apart.
func packRows(b []float32, ldb int) packFunc {
	return func(dst []float32, k0, kn, n0, nn int) {
		for p := 0; p < nn; p += nr {
			w := min(nr, nn-p)
			panel := dst[p*kn : p*kn+kn*nr]
			for t := 0; t < kn; t++ {
				src := b[(k0+t)*ldb+n0+p:]
				d := panel[t*nr : t*nr+nr]
				copy(d, src[:w])
				for j := w; j < nr; j++ {
					d[j] = 0
				}
			}
		}
	}
}

// gemm sets C (m×n, rows ldc apart) to bias + A·B, then applies act.
// A is m×k packed; pack gives B. bias, one value per row, may be nil.
func gemm(a *packedA, n int, pack packFunc, c []float32, ldc int, bias []float32, act int) {
	m, k := a.m, a.k
	chunks := (n + nc - 1) / nc
	parallel(chunks, m*k*nc/64+1, func(lo, hi int) {
		buf := make([]float32, kc*nc)
		var tile [mr * nr]float32
		for ch := lo; ch < hi; ch++ {
			n0 := ch * nc
			nn := min(nc, n-n0)
			for i := 0; i < m; i++ {
				row := c[i*ldc+n0 : i*ldc+n0+nn]
				v := float32(0)
				if bias != nil {
					v = bias[i]
				}
				for j := range row {
					row[j] = v
				}
			}
			for k0 := 0; k0 < k; k0 += kc {
				kn := min(kc, k-k0)
				pack(buf, k0, kn, n0, nn)
				for i := 0; i < m; i += mr {
					ap := a.data[i*k+k0*mr:]
					rows := min(mr, m-i)
					for p := 0; p < nn; p += nr {
						bp := buf[p*kn:]
						cols := min(nr, nn-p)
						if rows == mr && cols == nr {
							kern(ap, bp, c[i*ldc+n0+p:], kn, ldc)
							continue
						}
						for r := 0; r < mr; r++ {
							for j := 0; j < nr; j++ {
								if r < rows && j < cols {
									tile[r*nr+j] = c[(i+r)*ldc+n0+p+j]
								} else {
									tile[r*nr+j] = 0
								}
							}
						}
						kern(ap, bp, tile[:], kn, nr)
						for r := 0; r < rows; r++ {
							copy(c[(i+r)*ldc+n0+p:(i+r)*ldc+n0+p+cols], tile[r*nr:r*nr+cols])
						}
					}
				}
			}
			if act != actNone {
				for i := 0; i < m; i++ {
					activate(c[i*ldc+n0:i*ldc+n0+nn], act)
				}
			}
		}
	})
}
